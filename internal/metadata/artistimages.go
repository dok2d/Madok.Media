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
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	artistImageBatch   = 400                    // artists per run (6h loop)
	artistImagePause   = 150 * time.Millisecond // Deezer allows 50 req / 5 s per IP
	artistImageRetry   = "14 days"              // re-ask for not-found artists after this
	deezerSearchURL    = "https://api.deezer.com/search/artist"
	artistImageMaxSize = 8 << 20 // refuse absurd downloads
)

type ArtistImages struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	covers *CoverStore
	client *http.Client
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
// artists first (their cards are the ones users actually see).
func (a *ArtistImages) RunOnce(ctx context.Context) error {
	rows, err := a.pool.Query(ctx, `
		SELECT ar.id, ar.name
		FROM artists ar
		WHERE ar.has_image = false
		  AND (ar.image_fetched_at IS NULL OR ar.image_fetched_at < now() - interval '`+artistImageRetry+`')
		  AND ar.name <> '(Unknown Artist)'
		  AND EXISTS (SELECT 1 FROM tracks t WHERE t.artist_id = ar.id AND t.deleted_at IS NULL)
		ORDER BY ar.image_fetched_at ASC NULLS FIRST,
			(SELECT count(*) FROM tracks t WHERE t.artist_id = ar.id AND t.deleted_at IS NULL) DESC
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

	fetched := 0
	for _, r := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ok, err := a.fetchOne(ctx, r.id, r.name)
		if err != nil {
			a.log.Debug("artist image fetch failed", "artist", r.name, "error", err)
		}
		// Stamp the attempt either way so unknown artists rotate out of the batch.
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
		a.log.Info("artist images pass finished", "attempted", len(batch), "fetched", fetched)
	}
	return nil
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
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("deezer status %d", resp.StatusCode)
	}
	var body struct {
		Data []deezerArtist `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", err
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
