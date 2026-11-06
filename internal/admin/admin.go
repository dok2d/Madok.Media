// Package admin implements stage 15 admin-only endpoints: dashboard aggregates,
// failed-file management, and unidentified-track tag editing (with tag-write).
package admin

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync/atomic"

	"github.com/dok/madok-media/internal/metadata"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool        *pgxpool.Pool
	log         *slog.Logger
	backupDir   string // tag-write backups
	dbBackupDir string // pg_dump sidecar output, for the backups UI
	databaseURL string // for on-demand pg_dump (manual backups)
	coversDir   string // кэш обложек — включается в ручной бэкап-архив
	disks       []DiskPath
	backingUp   atomic.Bool // single-flight for manual pg_dump
	// lastBackupErr keeps the last manual-dump failure so the UI can show it
	// (previously the error died in server logs and the button "just did
	// nothing").
	lastBackupErr atomicString
}

// atomicString is a tiny typed wrapper over atomic.Value for status strings.
type atomicString struct{ v atomic.Value }

func (a *atomicString) Store(s string) { a.v.Store(s) }
func (a *atomicString) Load() string {
	if s, ok := a.v.Load().(string); ok {
		return s
	}
	return ""
}

// DiskPath is a labeled mount whose free space the backups page displays.
type DiskPath struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger, backupDir, dbBackupDir, databaseURL, coversDir string, disks []DiskPath) *Store {
	return &Store{pool: pool, log: log, backupDir: backupDir, dbBackupDir: dbBackupDir,
		databaseURL: databaseURL, coversDir: coversDir, disks: disks}
}

type Dashboard struct {
	Users            int64 `json:"users"`
	ActiveWeek       int64 `json:"active_users_week"`
	Tracks           int64 `json:"tracks"`
	Videos           int64 `json:"videos"`       // unified model: video_item rows
	VideoGroups      int64 `json:"video_groups"` // video_container: series/seasons/channels
	FailedFiles      int64 `json:"failed_files"`
	PendingScrobbles int64 `json:"pending_scrobbles"`
	Unidentified     int64 `json:"unidentified"`
}

func (s *Store) dashboard(ctx context.Context) (*Dashboard, error) {
	var d Dashboard
	// Video lives in the unified video_item/video_container tables now; the legacy
	// movies/series/episodes tables were drained (migration 000031) and would read 0.
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(DISTINCT user_id) FROM sessions WHERE last_seen_at > now() - interval '7 days'),
			(SELECT count(*) FROM tracks WHERE deleted_at IS NULL),
			(SELECT count(*) FROM video_item WHERE deleted_at IS NULL),
			(SELECT count(*) FROM video_container),
			(SELECT count(*) FROM failed_files WHERE ignored = false),
			(SELECT count(*) FROM lastfm_pending_scrobbles WHERE failed = false),
			(SELECT count(*) FROM tracks t WHERE t.deleted_at IS NULL AND (t.artist_id IS NULL OR t.album_id IS NULL
			   OR EXISTS (SELECT 1 FROM artists ua WHERE ua.id = t.artist_id AND ua.name = '(Unknown Artist)')
			   OR EXISTS (SELECT 1 FROM albums ub WHERE ub.id = t.album_id AND ub.title = '(Unknown Album)')))
	`).Scan(&d.Users, &d.ActiveWeek, &d.Tracks, &d.Videos, &d.VideoGroups, &d.FailedFiles, &d.PendingScrobbles, &d.Unidentified)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

type FailedFile struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	Error     string `json:"error"`
	Attempts  int    `json:"attempts"`
	Ignored   bool   `json:"ignored"`
}

func (s *Store) listFailed(ctx context.Context, includeIgnored bool) ([]FailedFile, error) {
	q := `SELECT id, path, media_type, error, attempts, ignored FROM failed_files`
	if !includeIgnored {
		q += ` WHERE ignored = false`
	}
	q += ` ORDER BY attempted_at DESC LIMIT 500`
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FailedFile{}
	for rows.Next() {
		var f FailedFile
		if err := rows.Scan(&f.ID, &f.Path, &f.MediaType, &f.Error, &f.Attempts, &f.Ignored); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) retryFailed(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE failed_files SET attempts=0, ignored=false WHERE id=$1`, id)
	return err
}
func (s *Store) ignoreFailed(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE failed_files SET ignored=true WHERE id=$1`, id)
	return err
}

type UnidentifiedTrack struct {
	ID      string  `json:"id"`
	Path    string  `json:"path"`
	Title   string  `json:"title"`
	Artist  *string `json:"artist"`
	Album   *string `json:"album"`
	Genre   *string `json:"genre"`
	Year    *int    `json:"year"`
	AlbumID *string `json:"album_id"`
}

func (s *Store) listUnidentified(ctx context.Context, limit, offset int, q string) ([]UnidentifiedTrack, int64, error) {
	// "Unidentified" = genuinely incomplete metadata (no artist/album or the
	// Unknown placeholders) — NOT is_identified, which merely tracks whether the
	// MusicBrainz enrichment confirmed a track and is false for perfectly tagged
	// libraries too.
	where := `WHERE t.deleted_at IS NULL
		AND (t.artist_id IS NULL OR t.album_id IS NULL
		   OR EXISTS (SELECT 1 FROM artists ua WHERE ua.id = t.artist_id AND ua.name = '(Unknown Artist)')
		   OR EXISTS (SELECT 1 FROM albums ub WHERE ub.id = t.album_id AND ub.title = '(Unknown Album)'))
		AND ($1 = '' OR t.path ILIKE '%' || $1 || '%' OR t.title ILIKE '%' || $1 || '%')`
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tracks t `+where, q).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.path, t.title, ar.name, al.title, g.name, t.year, t.album_id
		FROM tracks t
		LEFT JOIN artists ar ON ar.id=t.artist_id
		LEFT JOIN albums al ON al.id=t.album_id
		LEFT JOIN genres g ON g.id=t.genre_id
		`+where+`
		ORDER BY t.path LIMIT $2 OFFSET $3`, q, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []UnidentifiedTrack{}
	for rows.Next() {
		var u UnidentifiedTrack
		if err := rows.Scan(&u.ID, &u.Path, &u.Title, &u.Artist, &u.Album, &u.Genre, &u.Year, &u.AlbumID); err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// TrackEdit holds the editable fields for a manual tag fix.
type TrackEdit struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Genre  string `json:"genre"`
	Year   int    `json:"year"`
}

// patchTrack updates the DB and writes the conservative tags back into the file.
func (s *Store) patchTrack(ctx context.Context, id string, e TrackEdit) error {
	var path string
	if err := s.pool.QueryRow(ctx, `SELECT path FROM tracks WHERE id=$1`, id).Scan(&path); err != nil {
		return err
	}

	var artistID, albumID, genreID *string
	var err error
	if e.Artist != "" {
		// The unique index is on lower(name) (migration 000018) — a plain (name)
		// conflict target has no matching constraint and always errors.
		artistID, err = s.upsertSimple(ctx, `INSERT INTO artists (name, sort_name) VALUES ($1, lower($1)) ON CONFLICT (lower(name)) DO UPDATE SET name=EXCLUDED.name RETURNING id`, e.Artist)
		if err != nil {
			return fmt.Errorf("upsert artist: %w", err)
		}
	}
	if e.Album != "" {
		albumID, err = s.upsertAlbum(ctx, e.Album, artistID)
		if err != nil {
			return fmt.Errorf("upsert album: %w", err)
		}
	}
	if e.Genre != "" {
		genreID, err = s.upsertSimple(ctx, `INSERT INTO genres (name) VALUES ($1) ON CONFLICT (lower(name)) DO UPDATE SET name=genres.name RETURNING id`, e.Genre)
		if err != nil {
			return fmt.Errorf("upsert genre: %w", err)
		}
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE tracks SET
			title = COALESCE(NULLIF($2,''), title),
			artist_id = COALESCE($3, artist_id),
			album_id = COALESCE($4, album_id),
			genre_id = COALESCE($5, genre_id),
			year = COALESCE(NULLIF($6,0), year),
			is_identified = true, updated_at = now()
		WHERE id = $1`, id, e.Title, artistID, albumID, genreID, e.Year)
	if err != nil {
		return err
	}
	// Artist pages list tracks through track_artists (migration 000022): a
	// corrected primary artist must be mirrored there or the track vanishes
	// from the artist's page while still being counted.
	if artistID != nil {
		_, _ = s.pool.Exec(ctx, `DELETE FROM track_artists WHERE track_id=$1`, id)
		_, _ = s.pool.Exec(ctx,
			`INSERT INTO track_artists (track_id, artist_id, position) VALUES ($1,$2,0) ON CONFLICT DO NOTHING`,
			id, *artistID)
	}

	// Conservative tag-write to the file (best-effort; unsupported formats ignored).
	if metadata.SupportsTagWrite(filepath.FromSlash(path)) {
		if werr := metadata.WriteTags(filepath.FromSlash(path), metadata.Tags{
			Title: e.Title, Artist: e.Artist, Album: e.Album, Genre: e.Genre, Year: e.Year,
		}, s.backupDir); werr != nil {
			s.log.Warn("tag-write during admin edit failed", "track", id, "error", werr)
		}
	}
	return nil
}

func (s *Store) upsertSimple(ctx context.Context, query, name string) (*string, error) {
	var id string
	if err := s.pool.QueryRow(ctx, query, name).Scan(&id); err != nil {
		return nil, err
	}
	return &id, nil
}

func (s *Store) upsertAlbum(ctx context.Context, title string, artistID *string) (*string, error) {
	var id string
	if err := s.pool.QueryRow(ctx,
		`INSERT INTO albums (title, artist_id) VALUES ($1,$2) ON CONFLICT (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)) DO UPDATE SET title=albums.title RETURNING id`,
		title, artistID).Scan(&id); err != nil {
		return nil, err
	}
	return &id, nil
}
