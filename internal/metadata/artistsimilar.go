package metadata

// ArtistSimilar fetches "related artists" from the keyless Deezer API and
// caches, per library artist, the related ones that EXIST in the local
// library (name match, case-insensitive) — dead links to unknown artists are
// useless. Fetches run on demand (an artist page opened with a stale cache)
// in a background goroutine, single-flight per artist; two HTTP requests per
// artist (search + related) with the same pacing/quota rules as portraits.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const similarRelatedLimit = 30 // Deezer related artists to consider per fetch

type ArtistSimilar struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	client *http.Client

	mu       sync.Mutex
	inFlight map[string]bool // artist id → fetch running
	// sem caps fetches running at once across ALL artists: single-flight per
	// artist alone let a page-flipping user fan out one Deezer pair per artist.
	sem chan struct{}
}

const similarFetchConcurrency = 2

func NewArtistSimilar(pool *pgxpool.Pool, log *slog.Logger) *ArtistSimilar {
	return &ArtistSimilar{
		pool:     pool,
		log:      log,
		client:   &http.Client{Timeout: 10 * time.Second},
		inFlight: map[string]bool{},
		sem:      make(chan struct{}, similarFetchConcurrency),
	}
}

// FetchAsync refreshes the similar-artists cache for one artist in the
// background. Repeat calls while a fetch is running are no-ops.
func (a *ArtistSimilar) FetchAsync(artistID, name string) {
	a.mu.Lock()
	if a.inFlight[artistID] {
		a.mu.Unlock()
		return
	}
	a.inFlight[artistID] = true
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			delete(a.inFlight, artistID)
			a.mu.Unlock()
		}()
		select {
		case a.sem <- struct{}{}:
			defer func() { <-a.sem }()
		default:
			return // enough fetches in flight — this artist retries on its next page view
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := a.fetchOne(ctx, artistID, name); err != nil {
			a.log.Debug("similar artists fetch failed", "artist", name, "error", err)
		}
	}()
}

type deezerIDArtist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (a *ArtistSimilar) fetchOne(ctx context.Context, artistID, name string) error {
	deezerID, err := a.lookupID(ctx, name)
	if err != nil {
		return err // quota/transport: no stamp — retried on a later page view
	}
	if deezerID == 0 {
		// Source doesn't know this artist — stamp so we don't re-ask on every view.
		_, _ = a.pool.Exec(ctx, `UPDATE artists SET similar_fetched_at = now() WHERE id = $1`, artistID)
		return nil
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(artistImagePause): // same pacing as the portraits fetcher
	}

	names, err := a.related(ctx, deezerID)
	if err != nil {
		return err
	}

	// Keep only related artists that exist in OUR library, preserving Deezer's
	// relevance order.
	lower := make([]string, 0, len(names))
	for _, n := range names {
		lower = append(lower, strings.ToLower(strings.TrimSpace(n)))
	}
	rows, err := a.pool.Query(ctx,
		`SELECT id, lower(name) FROM artists WHERE lower(name) = ANY($1) AND id <> $2`, lower, artistID)
	if err != nil {
		return err
	}
	byName := map[string]string{}
	for rows.Next() {
		var id, ln string
		if rows.Scan(&id, &ln) == nil {
			byName[ln] = id
		}
	}
	rows.Close()

	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `DELETE FROM artist_similar WHERE artist_id = $1`, artistID); err != nil {
		return err
	}
	rank := 0
	seen := map[string]bool{}
	for _, ln := range lower {
		id, ok := byName[ln]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		rank++
		if _, err := tx.Exec(ctx,
			`INSERT INTO artist_similar (artist_id, similar_id, rank) VALUES ($1, $2, $3)`,
			artistID, id, rank); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE artists SET similar_fetched_at = now() WHERE id = $1`, artistID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	a.log.Info("similar artists cached", "artist", name, "matched", rank, "related", len(names))
	return nil
}

// lookupID resolves a confidently matched Deezer artist id (0 = not found).
// Matching mirrors the portraits fetcher: exact case-insensitive name, or a
// sole prefix-compatible result.
func (a *ArtistSimilar) lookupID(ctx context.Context, name string) (int64, error) {
	var body struct {
		Data  []deezerIDArtist `json:"data"`
		Error *deezerError     `json:"error"`
	}
	if err := a.getJSON(ctx, deezerSearchURL+"?limit=5&q="+url.QueryEscape(name), &body.Data, &body.Error); err != nil {
		return 0, err
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, d := range body.Data {
		if strings.ToLower(strings.TrimSpace(d.Name)) == want {
			return d.ID, nil
		}
	}
	if len(body.Data) == 1 {
		got := strings.ToLower(strings.TrimSpace(body.Data[0].Name))
		if strings.HasPrefix(got, want) || strings.HasPrefix(want, got) {
			return body.Data[0].ID, nil
		}
	}
	return 0, nil
}

func (a *ArtistSimilar) related(ctx context.Context, deezerID int64) ([]string, error) {
	var data []deezerIDArtist
	var derr *deezerError
	u := fmt.Sprintf("https://api.deezer.com/artist/%d/related?limit=%d", deezerID, similarRelatedLimit)
	if err := a.getJSON(ctx, u, &data, &derr); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(data))
	for _, d := range data {
		names = append(names, d.Name)
	}
	return names, nil
}

type deezerError struct {
	Type string `json:"type"`
	Code int    `json:"code"`
}

// getJSON fetches a Deezer endpoint into data/errOut with the shared quota
// conventions (HTTP 429 or code 4 inside a 200 body).
func (a *ArtistSimilar) getJSON(ctx context.Context, u string, data interface{}, errOut **deezerError) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return errQuota
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("deezer status %d", resp.StatusCode)
	}
	var body struct {
		Data  json.RawMessage `json:"data"`
		Error *deezerError    `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return err
	}
	if body.Error != nil {
		if body.Error.Code == 4 || body.Error.Type == "QuotaException" {
			return errQuota
		}
		return fmt.Errorf("deezer error %d (%s)", body.Error.Code, body.Error.Type)
	}
	if len(body.Data) > 0 {
		return json.Unmarshal(body.Data, data)
	}
	return nil
}
