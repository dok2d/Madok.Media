// Package playlists implements stage 11: user playlists CRUD, track membership
// and ordering, sharing, custom covers, and txt/m3u import/export.
package playlists

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/dok/madok-media/internal/metadata"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	covers *metadata.CoverStore
	rgain  *metadata.RGainAnalyzer // optional; set via SetRGain
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger, covers *metadata.CoverStore) *Store {
	return &Store{pool: pool, log: log, covers: covers}
}

// SetRGain подключает ленивый анализ громкости: открытие плейлиста ставит
// треки без ReplayGain в очередь ffmpeg-анализа (ebur128).
func (s *Store) SetRGain(r *metadata.RGainAnalyzer) { s.rgain = r }

// enqueueMissingGain — треки открытого плейлиста без gain уходят в фоновую
// очередь; значения появятся в базе к следующему открытию.
func (s *Store) enqueueMissingGain(tracks []PlaylistTrack) {
	if s.rgain == nil {
		return
	}
	var ids []string
	for _, t := range tracks {
		if t.ReplayGainTrack == nil && t.ReplayGainAlbum == nil {
			ids = append(ids, t.ID)
		}
	}
	s.rgain.EnqueueIDs(ids)
}

type Playlist struct {
	ID         string  `json:"id"`
	OwnerID    string  `json:"owner_id"`
	Name       string  `json:"name"`
	CoverPath  *string `json:"cover_path,omitempty"`
	Position   int     `json:"position"`
	IsSmart    bool    `json:"is_smart"`
	Shared     bool    `json:"shared"` // true when listed via a share, not ownership
	TrackCount int     `json:"track_count"`
	// HasTrack is filled only when the list is requested with ?has_track=<id>
	// (the "add to playlist" picker marks playlists already containing it).
	HasTrack *bool `json:"has_track,omitempty"`
	// Liked: треки лайкнутого плейлиста участвуют во вкусовых подсчётах.
	Liked bool `json:"liked"`
}

// ── Access control ─────────────────────────────────────────────────

func (s *Store) isOwner(ctx context.Context, plID, uid string) (bool, error) {
	var owner string
	err := s.pool.QueryRow(ctx, `SELECT owner_id FROM playlists WHERE id=$1`, plID).Scan(&owner)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return owner == uid, nil
}

func (s *Store) canView(ctx context.Context, plID, uid string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM playlists p
		LEFT JOIN playlist_shares sh ON sh.playlist_id = p.id AND sh.shared_with_user_id = $2
		WHERE p.id = $1 AND (p.owner_id = $2 OR sh.shared_with_user_id IS NOT NULL)`, plID, uid).Scan(&n)
	return n > 0, err
}

// ── Queries ────────────────────────────────────────────────────────

// list returns the user's own playlists plus playlists shared with them.
// A non-empty hasTrack id additionally reports, per playlist, whether that
// track is already in it (one indexed EXISTS per row).
func (s *Store) list(ctx context.Context, uid, hasTrack string) ([]Playlist, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.owner_id, p.name, p.cover_path, p.position, p.is_smart,
			(p.owner_id <> $1) AS shared,
			(SELECT count(*) FROM playlist_tracks pt WHERE pt.playlist_id = p.id) AS cnt,
			CASE WHEN $2 = '' THEN NULL
			     ELSE EXISTS (SELECT 1 FROM playlist_tracks pt2 WHERE pt2.playlist_id = p.id AND pt2.track_id = $2::uuid)
			END AS has_track,
			EXISTS (SELECT 1 FROM playlist_likes plk WHERE plk.playlist_id = p.id AND plk.user_id = $1) AS liked
		FROM playlists p
		LEFT JOIN playlist_shares sh ON sh.playlist_id = p.id AND sh.shared_with_user_id = $1
		WHERE p.owner_id = $1 OR sh.shared_with_user_id IS NOT NULL
		ORDER BY shared, p.position, p.name`, uid, hasTrack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Playlist{}
	for rows.Next() {
		var p Playlist
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.Name, &p.CoverPath, &p.Position, &p.IsSmart, &p.Shared, &p.TrackCount, &p.HasTrack, &p.Liked); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) get(ctx context.Context, plID string) (*Playlist, error) {
	var p Playlist
	err := s.pool.QueryRow(ctx, `
		SELECT id, owner_id, name, cover_path, position, is_smart,
			(SELECT count(*) FROM playlist_tracks pt WHERE pt.playlist_id = id)
		FROM playlists WHERE id=$1`, plID).
		Scan(&p.ID, &p.OwnerID, &p.Name, &p.CoverPath, &p.Position, &p.IsSmart, &p.TrackCount)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) create(ctx context.Context, uid, name string, initial []string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id string
	if err := tx.QueryRow(ctx,
		`INSERT INTO playlists (owner_id, name, is_smart) VALUES ($1,$2,false) RETURNING id`, uid, name).Scan(&id); err != nil {
		return "", err
	}
	for i, trackID := range dedupe(initial) {
		// Conflict target is the PK only: an untargeted DO NOTHING also swallowed
		// UNIQUE(playlist_id, position) violations, silently dropping tracks.
		if _, err := tx.Exec(ctx,
			`INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1,$2,$3)
			 ON CONFLICT (playlist_id, track_id) DO NOTHING`, id, trackID, i); err != nil {
			return "", err
		}
	}
	return id, tx.Commit(ctx)
}

// dedupe keeps the first occurrence of each id, preserving order.
func dedupe(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (s *Store) addTracks(ctx context.Context, plID string, trackIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// Serialize concurrent adds on the playlist row: two writers reading the same
	// max(position)+1 collided on UNIQUE(playlist_id, position), and the old
	// untargeted ON CONFLICT DO NOTHING swallowed that violation — the second
	// device's track vanished while the API answered "added".
	if _, err := tx.Exec(ctx, `SELECT 1 FROM playlists WHERE id=$1 FOR UPDATE`, plID); err != nil {
		return err
	}
	var pos int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(position)+1, 0) FROM playlist_tracks WHERE playlist_id=$1`, plID).Scan(&pos); err != nil {
		return err
	}
	for _, t := range dedupe(trackIDs) {
		if _, err := tx.Exec(ctx,
			`INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1,$2,$3)
			 ON CONFLICT (playlist_id, track_id) DO NOTHING`,
			plID, t, pos); err != nil {
			return err
		}
		pos++
	}
	return tx.Commit(ctx)
}

func (s *Store) removeTrack(ctx context.Context, plID, trackID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM playlist_tracks WHERE playlist_id=$1 AND track_id=$2`, plID, trackID)
	return err
}

// reorder rewrites positions to match the given track order (in a transaction,
// deleting then reinserting to respect the (playlist_id, position) unique index).
// The client's list is treated as an ORDERING of current members, not as the
// new member set: ids it doesn't know about (e.g. soft-deleted tracks hidden
// from the UI) keep their membership at the end instead of being purged, and
// unknown/duplicate ids are ignored rather than inserted or erroring.
func (s *Store) reorder(ctx context.Context, plID string, trackIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Замок на строку плейлиста — как в addTracks: иначе конкурентный
	// addTracks между нашим SELECT и полным DELETE+reINSERT приводил к тихой
	// потере только что добавленного трека (его нет в снапшоте → не попадёт
	// в final, но DELETE его сносит).
	if _, err := tx.Exec(ctx, `SELECT id FROM playlists WHERE id=$1 FOR UPDATE`, plID); err != nil {
		return err
	}

	rows, err := tx.Query(ctx,
		`SELECT track_id FROM playlist_tracks WHERE playlist_id=$1 ORDER BY position`, plID)
	if err != nil {
		return err
	}
	var existing []string
	member := map[string]bool{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		existing = append(existing, t)
		member[t] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	final := make([]string, 0, len(existing))
	seen := map[string]bool{}
	for _, t := range trackIDs {
		if member[t] && !seen[t] {
			seen[t] = true
			final = append(final, t)
		}
	}
	for _, t := range existing { // rows the client didn't mention keep their order
		if !seen[t] {
			seen[t] = true
			final = append(final, t)
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM playlist_tracks WHERE playlist_id=$1`, plID); err != nil {
		return err
	}
	for i, t := range final {
		if _, err := tx.Exec(ctx,
			`INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1,$2,$3)`, plID, t, i); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) rename(ctx context.Context, plID, name string) error {
	_, err := s.pool.Exec(ctx, `UPDATE playlists SET name=$2, updated_at=now() WHERE id=$1`, plID, name)
	return err
}

func (s *Store) del(ctx context.Context, plID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM playlists WHERE id=$1`, plID)
	return err
}

func (s *Store) share(ctx context.Context, plID string, userIDs []string) error {
	for _, u := range userIDs {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO playlist_shares (playlist_id, shared_with_user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
			plID, u); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) unshare(ctx context.Context, plID, userID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM playlist_shares WHERE playlist_id=$1 AND shared_with_user_id=$2`, plID, userID)
	return err
}

// ── Import parsing (pure) ──────────────────────────────────────────

type ImportLine struct {
	Raw    string
	Artist string
	Title  string
	Path   string
}

// ParseImport extracts structured candidates from txt/m3u content.
func ParseImport(content, format string) []ImportLine {
	var out []ImportLine
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		if format == "m3u" {
			if strings.HasPrefix(line, "#") {
				continue // directives/comments
			}
			out = append(out, ImportLine{Raw: line, Path: line})
			continue
		}
		// txt
		if strings.Contains(line, "/") && !strings.Contains(line, " - ") {
			out = append(out, ImportLine{Raw: line, Path: line})
			continue
		}
		parts := strings.Split(line, " - ")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		switch len(parts) {
		case 2:
			out = append(out, ImportLine{Raw: line, Artist: parts[0], Title: parts[1]})
		case 3:
			out = append(out, ImportLine{Raw: line, Artist: parts[0], Title: parts[2]})
		default:
			out = append(out, ImportLine{Raw: line})
		}
	}
	return out
}

// matchLine resolves an ImportLine to a track id, or "" if not found.
func (s *Store) matchLine(ctx context.Context, l ImportLine) string {
	var id string
	if l.Path != "" {
		if err := s.pool.QueryRow(ctx, `SELECT id FROM tracks WHERE path=$1 AND deleted_at IS NULL LIMIT 1`, l.Path).Scan(&id); err == nil {
			return id
		}
	}
	if l.Artist != "" && l.Title != "" {
		if err := s.pool.QueryRow(ctx, `
			SELECT t.id FROM tracks t JOIN artists a ON a.id = t.artist_id
			WHERE lower(a.name)=lower($1) AND lower(t.title)=lower($2) AND t.deleted_at IS NULL LIMIT 1`,
			l.Artist, l.Title).Scan(&id); err == nil {
			return id
		}
	}
	return ""
}

// PlaylistTrack mirrors the catalog Track shape the frontend already consumes.
type PlaylistTrack struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	ArtistID        *string  `json:"artist_id,omitempty"`
	ArtistName      *string  `json:"artist_name,omitempty"`
	AlbumID         *string  `json:"album_id,omitempty"`
	AlbumTitle      *string  `json:"album_title,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	// ReplayGain для нормализации громкости в плеере (тег, иначе Essentia).
	ReplayGainTrack *float64 `json:"replaygain_track,omitempty"`
	ReplayGainAlbum *float64 `json:"replaygain_album,omitempty"`
	Favorite        bool     `json:"favorite"`
}

// markFavorites помечает залайканные текущим пользователем треки одним
// запросом (плейлист-треки идут в тот же TrackList, что и каталог).
func (s *Store) markFavorites(ctx context.Context, uid string, tracks []PlaylistTrack) {
	if uid == "" || len(tracks) == 0 {
		return
	}
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	rows, err := s.pool.Query(ctx,
		`SELECT track_id FROM favorites WHERE user_id = $1 AND track_id = ANY($2::uuid[])`, uid, ids)
	if err != nil {
		return
	}
	defer rows.Close()
	fav := make(map[string]bool)
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			fav[id] = true
		}
	}
	for i := range tracks {
		if fav[tracks[i].ID] {
			tracks[i].Favorite = true
		}
	}
}

func (s *Store) tracks(ctx context.Context, plID string) ([]PlaylistTrack, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.title, t.artist_id, ar.name, t.album_id, al.title, t.duration_seconds,
			COALESCE(t.replaygain_track, t.replay_gain), t.replaygain_album
		FROM playlist_tracks pt
		JOIN tracks t ON t.id = pt.track_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		LEFT JOIN albums al ON al.id = t.album_id
		WHERE pt.playlist_id = $1 AND t.deleted_at IS NULL
		ORDER BY pt.position`, plID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaylistTrack{}
	for rows.Next() {
		var t PlaylistTrack
		if err := rows.Scan(&t.ID, &t.Title, &t.ArtistID, &t.ArtistName, &t.AlbumID, &t.AlbumTitle, &t.DurationSeconds,
			&t.ReplayGainTrack, &t.ReplayGainAlbum); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) setCover(ctx context.Context, plID, coverPath string) error {
	_, err := s.pool.Exec(ctx, `UPDATE playlists SET cover_path=$2, updated_at=now() WHERE id=$1`, plID, coverPath)
	return err
}

func (s *Store) setPlaylistOrder(ctx context.Context, uid string, ids []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE playlists SET position=$3 WHERE id=$1 AND owner_id=$2`, id, uid, i); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) exportText(ctx context.Context, plID string) (string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(a.name,''), t.title FROM playlist_tracks pt
		JOIN tracks t ON t.id = pt.track_id
		LEFT JOIN artists a ON a.id = t.artist_id
		WHERE pt.playlist_id=$1 AND t.deleted_at IS NULL ORDER BY pt.position`, plID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var artist, title string
		if err := rows.Scan(&artist, &title); err != nil {
			return "", err
		}
		if artist != "" {
			fmt.Fprintf(&b, "%s - %s\n", artist, title)
		} else {
			fmt.Fprintf(&b, "%s\n", title)
		}
	}
	return b.String(), rows.Err()
}
