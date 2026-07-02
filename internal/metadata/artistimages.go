package metadata

// ArtistImages fetches artist portraits from the Deezer public search API
// (keyless, https://api.deezer.com) and stores them in the shared CoverStore
// keyed by the ARTIST id — so /api/v1/covers/{artist_id}?size=… serves them
// with the same resize/cache pipeline as album covers.
//
// Matching is conservative: an image is taken only when Deezer's artist name
// equals ours case-insensitively (or is the sole, prefix-matching result) —
// a wrong portrait is worse than none. Artists the source doesn't know are
// stamped image_fetched_at and retried after two weeks.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	artistImageBatch = 400 // artists per run (6h loop)
	// Deezer allows 50 requests per rolling 5 s per IP; 250 ms keeps us at ≤20/5s
	// even with the portrait download in between — far from the ban threshold.
	artistImagePause   = 250 * time.Millisecond
	artistImageRetry   = "14 days" // re-ask for not-found artists after this
	deezerSearchURL    = "https://api.deezer.com/search/artist"
	artistImageMaxSize = 8 << 20 // refuse absurd downloads
	quotaBackoff       = 10 * time.Second
)

// errQuota marks a rate-limit response — the whole run backs off / aborts
// instead of burning through the batch and getting the IP banned.
var errQuota = fmt.Errorf("deezer quota exceeded")

type ArtistImages struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	covers  *CoverStore
	client  *http.Client
	running atomic.Bool // single-flight: admin button + 6h loop must not overlap
}

func NewArtistImages(pool *pgxpool.Pool, log *slog.Logger, covers *CoverStore) *ArtistImages {
	return &ArtistImages{
		pool:   pool,
		log:    log,
		covers: covers,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

type deezerArtist struct {
	Name       string `json:"name"`
	PictureXL  string `json:"picture_xl"`
	PictureBig string `json:"picture_big"`
}

// RunOnce processes one batch of artists without an image, most-listened-to
// artists first (their cards are the ones users actually see). Concurrent calls
// (admin button while the periodic loop runs) collapse into one — doubling the
// request rate is exactly how an IP gets rate-banned.
func (a *ArtistImages) RunOnce(ctx context.Context) error {
	if !a.running.CompareAndSwap(false, true) {
		a.log.Debug("artist images run already in progress; skipping")
		return nil
	}
	defer a.running.Store(false)
	// Both artist links count: the primary tracks.artist_id AND track_artists
	// credits — co-credited artists (feat./соисполнители) never got a portrait
	// because the old filter only saw the primary link.
	rows, err := a.pool.Query(ctx, `
		SELECT ar.id, ar.name
		FROM artists ar
		WHERE ar.has_image = false
		  AND (ar.image_fetched_at IS NULL OR ar.image_fetched_at < now() - interval '`+artistImageRetry+`')
		  AND ar.name <> '(Unknown Artist)'
		  AND (EXISTS (SELECT 1 FROM tracks t WHERE t.artist_id = ar.id AND t.deleted_at IS NULL)
		    OR EXISTS (SELECT 1 FROM track_artists ta JOIN tracks t ON t.id = ta.track_id
		               WHERE ta.artist_id = ar.id AND t.deleted_at IS NULL))
		ORDER BY ar.image_fetched_at ASC NULLS FIRST,
			(SELECT count(*) FROM tracks t WHERE t.artist_id = ar.id AND t.deleted_at IS NULL)
			+ (SELECT count(*) FROM track_artists ta JOIN tracks t ON t.id = ta.track_id
			   WHERE ta.artist_id = ar.id AND t.deleted_at IS NULL) DESC
		LIMIT $1`, artistImageBatch)
	if err != nil {
		return fmt.Errorf("query artists without image: %w", err)
	}
	type row struct{ id, name string }
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	fetched, attempted := 0, 0
	quotaHits := 0
	for _, r := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ok, err := a.fetchOne(ctx, r.id, r.name)
		switch {
		case errors.Is(err, errQuota):
			// Rate limited: back off once, then abort the run entirely — the
			// remaining artists keep image_fetched_at NULL and go first next pass.
			quotaHits++
			a.log.Warn("deezer quota hit; backing off", "hits", quotaHits)
			if quotaHits >= 2 {
				a.log.Warn("deezer quota hit twice; aborting this pass",
					"attempted", attempted, "fetched", fetched)
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(quotaBackoff):
			}
			continue // do NOT stamp: this artist gets retried next pass
		case err != nil && isTransportError(err):
			// Network trouble is about us, not this artist — leave it unstamped
			// and stop hammering an unreachable API.
			a.log.Warn("deezer unreachable; aborting this pass", "error", err)
			return nil
		case err != nil:
			a.log.Debug("artist image fetch failed", "artist", r.name, "error", err)
		}
		attempted++
		// Stamp the attempt (found or definitively not found) so unknown artists
		// rotate out of the batch until the retry window elapses.
		if _, uerr := a.pool.Exec(ctx,
			`UPDATE artists SET has_image = $2, image_fetched_at = now() WHERE id = $1`,
			r.id, ok); uerr != nil {
			a.log.Warn("artist image mark failed", "artist", r.name, "error", uerr)
		}
		if ok {
			fetched++
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(artistImagePause):
		}
	}
	if len(batch) > 0 {
		a.log.Info("artist images pass finished", "attempted", attempted, "fetched", fetched)
	}
	return nil
}

// isTransportError reports connection-level failures (DNS, refused, timeout).
func isTransportError(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var uerr *url.Error
	return errors.As(err, &uerr)
}

func (a *ArtistImages) fetchOne(ctx context.Context, id, name string) (bool, error) {
	pic, err := a.lookupPicture(ctx, name)
	if err != nil || pic == "" {
		return false, err
	}
	img, err := a.download(ctx, pic)
	if err != nil {
		return false, err
	}
	if err := a.covers.Generate(id, img); err != nil {
		return false, fmt.Errorf("generate variants: %w", err)
	}
	return true, nil
}

// lookupPicture returns the portrait URL for a confidently matched artist.
func (a *ArtistImages) lookupPicture(ctx context.Context, name string) (string, error) {
	u := deezerSearchURL + "?limit=5&q=" + url.QueryEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", errQuota
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("deezer status %d", resp.StatusCode)
	}
	// Deezer reports quota errors as HTTP 200 with an error object
	// ({"error":{"type":"Exception","code":4,...}}); code 4 = quota exceeded.
	var body struct {
		Data  []deezerArtist `json:"data"`
		Error *struct {
			Type string `json:"type"`
			Code int    `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", err
	}
	if body.Error != nil {
		if body.Error.Code == 4 || body.Error.Type == "QuotaException" {
			return "", errQuota
		}
		return "", fmt.Errorf("deezer error %d (%s)", body.Error.Code, body.Error.Type)
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, d := range body.Data {
		if strings.ToLower(strings.TrimSpace(d.Name)) == want {
			return pickPicture(d), nil
		}
	}
	// A single result that extends our name (e.g. missing diacritics) is still safe.
	if len(body.Data) == 1 {
		got := strings.ToLower(strings.TrimSpace(body.Data[0].Name))
		if strings.HasPrefix(got, want) || strings.HasPrefix(want, got) {
			return pickPicture(body.Data[0]), nil
		}
	}
	return "", nil
}

func pickPicture(d deezerArtist) string {
	if d.PictureXL != "" {
		return d.PictureXL
	}
	return d.PictureBig
}

func (a *ArtistImages) download(ctx context.Context, picURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, picURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, artistImageMaxSize))
	if err != nil {
		return nil, err
	}
	if len(data) < 1024 {
		return nil, fmt.Errorf("image too small (%d bytes) — likely a placeholder", len(data))
	}
	return data, nil
}
