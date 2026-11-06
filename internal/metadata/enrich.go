package metadata

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/dok/madok-media/internal/metadata/external"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Enricher fills missing genre/description/cover data from external APIs and
// writes conservative fields back into the source files.
type Enricher struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	mb        *external.MusicBrainz
	tmdb      *external.TMDB
	covers    *CoverStore
	backupDir string
	tagWrite  bool // write the matched genre into files (opt-in, needs backupDir)
	batch     int
	httpc     *http.Client
}

// SetTagWrite enables writing the MusicBrainz genre back into library files.
// Even when enabled nothing is written unless a backup directory is set.
func (e *Enricher) SetTagWrite(enabled bool) { e.tagWrite = enabled }

func NewEnricher(pool *pgxpool.Pool, log *slog.Logger, covers *CoverStore, tmdbKey, backupDir string) *Enricher {
	cache := external.NewCache(pool)
	return &Enricher{
		pool:      pool,
		log:       log,
		mb:        external.NewMusicBrainz(cache, log),
		tmdb:      external.NewTMDB(cache, tmdbKey, log),
		covers:    covers,
		backupDir: backupDir,
		batch:     50,
		httpc:     &http.Client{Timeout: 20 * time.Second},
	}
}

// RunOnce enriches a batch of unidentified tracks and movies.
func (e *Enricher) RunOnce(ctx context.Context) error {
	if err := e.enrichTracks(ctx); err != nil {
		e.log.Warn("track enrichment failed", "error", err)
	}
	if err := e.enrichMovies(ctx); err != nil {
		e.log.Warn("movie enrichment failed", "error", err)
	}
	return nil
}

func (e *Enricher) enrichTracks(ctx context.Context) error {
	// Least-recently-attempted first: tracks MusicBrainz doesn't know stay
	// unidentified, and without an order they pinned the batch forever while the
	// rest of the library never got a turn.
	rows, err := e.pool.Query(ctx, `
		SELECT t.id, t.path, t.title, COALESCE(a.name, ''), t.album_id
		FROM tracks t LEFT JOIN artists a ON a.id = t.artist_id
		WHERE t.is_identified = false AND t.deleted_at IS NULL
		ORDER BY t.enrich_attempted_at ASC NULLS FIRST
		LIMIT $1`, e.batch)
	if err != nil {
		return fmt.Errorf("query unidentified tracks: %w", err)
	}
	type row struct {
		id, path, title, artist string
		albumID                 *string
	}
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.path, &r.title, &r.artist, &r.albumID); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, r)
	}
	rows.Close()

	// Stamp the attempt up front so failures/not-found rotate out of the batch.
	if len(batch) > 0 {
		ids := make([]string, len(batch))
		for i, r := range batch {
			ids[i] = r.id
		}
		if _, err := e.pool.Exec(ctx, `UPDATE tracks SET enrich_attempted_at = now() WHERE id = ANY($1)`, ids); err != nil {
			e.log.Warn("stamp enrich attempts", "error", err)
		}
	}

	for _, r := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := e.mb.Lookup(ctx, r.artist, r.title)
		if err != nil {
			e.log.Debug("musicbrainz lookup failed", "track", r.id, "error", err)
			continue
		}
		if !res.Found {
			continue
		}

		if res.Genre != "" {
			if gid, err := e.upsertGenre(ctx, res.Genre); err == nil && gid != nil {
				_, _ = e.pool.Exec(ctx, `UPDATE tracks SET genre_id = $1, updated_at = now() WHERE id = $2`, *gid, r.id)
			}
			// Conservative write-back: genre only, opt-in (TAGWRITE_AUTO_GENRE) and
			// never without a backup of the original — the lookup is a fuzzy
			// limit=1 guess that must not silently rewrite a user's files.
			if e.tagWrite && e.backupDir != "" && SupportsTagWrite(r.path) {
				if err := WriteTags(r.path, Tags{Genre: res.Genre}, e.backupDir); err != nil {
					e.log.Debug("tag-write genre failed", "track", r.id, "error", err)
				}
			}
		}

		// Cover via the Cover Art Archive when we have a release id — but never
		// overwrite an existing cover (embedded art or an admin-set one): the MB
		// match is a fuzzy limit=1 guess and could be the wrong release.
		if relID := res.ExternalIDs["musicbrainz_release"]; relID != "" && r.albumID != nil && !e.covers.Has(*r.albumID, 512) {
			url := fmt.Sprintf("https://coverartarchive.org/release/%s/front-500", relID)
			if data, err := e.download(ctx, url); err == nil {
				if err := e.covers.Generate(*r.albumID, data); err == nil {
					_, _ = e.pool.Exec(ctx, `UPDATE albums SET cover_path = $1, updated_at = now() WHERE id = $2 AND cover_path IS NULL`, *r.albumID, *r.albumID)
				}
			}
		}

		_, _ = e.pool.Exec(ctx, `UPDATE tracks SET is_identified = true, updated_at = now() WHERE id = $1`, r.id)
	}
	return nil
}

func (e *Enricher) enrichMovies(ctx context.Context) error {
	if !e.tmdb.Enabled() {
		return nil
	}
	// The live video catalog is video_item (movies/episodes are legacy/drained
	// since migration 000031); enrich only items in movie-type sections, least-
	// recently-attempted first (the old code queried the empty `movies` table and
	// even stamped attempts into `tracks` — a copy-paste no-op).
	rows, err := e.pool.Query(ctx, `
		SELECT vi.id, vi.title, COALESCE(vi.year, 0)
		FROM video_item vi
		JOIN sections s ON s.id = vi.section_id AND s.parser = 'movie'
		WHERE (vi.description IS NULL OR vi.poster_path IS NULL) AND vi.deleted_at IS NULL
		ORDER BY vi.enrich_attempted_at ASC NULLS FIRST
		LIMIT $1`, e.batch)
	if err != nil {
		return fmt.Errorf("query video_item: %w", err)
	}
	type row struct {
		id, title string
		year      int
	}
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.title, &r.year); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Stamp attempts up front so TMDB-unknown items rotate out of the batch.
	if len(batch) > 0 {
		ids := make([]string, len(batch))
		for i, r := range batch {
			ids[i] = r.id
		}
		if _, err := e.pool.Exec(ctx, `UPDATE video_item SET enrich_attempted_at = now() WHERE id = ANY($1)`, ids); err != nil {
			e.log.Warn("stamp enrich attempts", "error", err)
		}
	}

	for _, r := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := e.tmdb.LookupMovie(ctx, r.title, r.year)
		if err != nil || !res.Found {
			continue
		}
		if res.Description != "" {
			_, _ = e.pool.Exec(ctx, `UPDATE video_item SET description = $1, updated_at = now() WHERE id = $2 AND description IS NULL`, res.Description, r.id)
		}
		if res.CoverURL != "" && !e.covers.Has(r.id, 512) {
			if data, err := e.download(ctx, res.CoverURL); err == nil {
				if err := e.covers.Generate(r.id, data); err == nil {
					_, _ = e.pool.Exec(ctx, `UPDATE video_item SET poster_path = $1, updated_at = now() WHERE id = $2 AND poster_path IS NULL`, r.id, r.id)
				}
			}
		}
	}
	return nil
}

func (e *Enricher) upsertGenre(ctx context.Context, name string) (*string, error) {
	if name == "" {
		return nil, nil
	}
	var id string
	err := e.pool.QueryRow(ctx,
		`INSERT INTO genres (name) VALUES ($1) ON CONFLICT (lower(name)) DO UPDATE SET name = genres.name RETURNING id`,
		name).Scan(&id)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (e *Enricher) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: http %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20)) // cap 20 MB
}
