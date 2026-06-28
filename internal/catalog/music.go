package catalog

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

var artistSort = map[string]string{"name": "sort_name", "recently_added": "created_at", "": "sort_name"}
var albumSort = map[string]string{"title": "title", "year": "year", "recently_added": "created_at", "": "title"}
var trackSort = map[string]string{"title": "t.title", "recently_added": "t.created_at", "bpm": "t.bpm", "": "t.title"}

// ── Artists ────────────────────────────────────────────────────────

func (s *Store) listArtists(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, artistSort, "name")
	ctx := r.Context()

	where, args := "WHERE true", []interface{}{}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}

	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM artists "+where, args...).Scan(&total); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	args = append(args, p.limit, p.offset)
	q := fmt.Sprintf(`SELECT id, name, sort_name, bio, created_at FROM artists %s
		ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d`, where, p.sortBy, p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()

	out := []Artist{}
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getArtist(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var a Artist
	err := s.pool.QueryRow(ctx, `SELECT id, name, sort_name, bio, created_at FROM artists WHERE id=$1`, id).
		Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "artist not found")
		return
	}
	albums, _ := s.albumsByArtist(ctx, id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"artist": a, "albums": albums})
}

func (s *Store) albumsByArtist(ctx context.Context, artistID string) ([]Album, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
		WHERE al.artist_id = $1 ORDER BY al.year NULLS LAST, al.title`, artistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAlbums(rows)
}

// ── Albums ─────────────────────────────────────────────────────────

func (s *Store) listAlbums(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, albumSort, "title")
	ctx := r.Context()
	q := r.URL.Query()

	where, args := "WHERE true", []interface{}{}
	if v := q.Get("artist_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND al.artist_id = $%d", len(args))
	}
	if v := q.Get("genre_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND al.genre_id = $%d", len(args))
	}
	if v := q.Get("year_from"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND al.year >= $%d", len(args))
	}
	if v := q.Get("year_to"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND al.year <= $%d", len(args))
	}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND al.search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}

	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM albums al "+where, args...).Scan(&total); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf(`
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
		%s ORDER BY al.%s %s NULLS LAST LIMIT $%d OFFSET $%d`,
		where, strings.TrimPrefix(p.sortBy, "al."), p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanAlbums(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getAlbum(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var a Album
	err := s.pool.QueryRow(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id WHERE al.id=$1`, id).
		Scan(&a.ID, &a.Title, &a.ArtistID, &a.ArtistName, &a.Year, &a.GenreID, &a.CoverPath, &a.Description, &a.CreatedAt)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "album not found")
		return
	}
	tracks, _ := s.tracksByAlbum(ctx, id, userID(r))
	writeJSON(w, http.StatusOK, map[string]interface{}{"album": a, "tracks": tracks})
}

func (s *Store) tracksByAlbum(ctx context.Context, albumID, uid string) ([]Track, error) {
	rows, err := s.pool.Query(ctx, trackSelect+`
		WHERE t.deleted_at IS NULL AND t.album_id = $1
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title`, albumID, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTracks(rows)
}

// ── Tracks ─────────────────────────────────────────────────────────

const trackSelect = `
	SELECT t.id, COALESCE(o.title, t.title), t.artist_id, COALESCE(o.artist, ar.name),
		t.album_id, COALESCE(o.album, al.title),
		COALESCE(o.track_no, t.track_no), COALESCE(o.disc_no, t.disc_no), COALESCE(o.year, t.year),
		t.genre_id, t.duration_seconds, t.bitrate, t.format, t.bpm, t.replaygain_track, t.replaygain_album, t.created_at
	FROM tracks t
	LEFT JOIN artists ar ON ar.id = t.artist_id
	LEFT JOIN albums al ON al.id = t.album_id
	LEFT JOIN track_overrides o ON o.track_id = t.id`

func (s *Store) listTracks(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, trackSort, "title")
	ctx := r.Context()
	q := r.URL.Query()

	where := "WHERE t.deleted_at IS NULL"
	args := []interface{}{}
	if v := q.Get("artist_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND t.artist_id = $%d", len(args))
	}
	if v := q.Get("album_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND t.album_id = $%d", len(args))
	}
	if v := q.Get("genre_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND t.genre_id = $%d", len(args))
	}
	if v := q.Get("bpm_from"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND t.bpm >= $%d", len(args))
	}
	if v := q.Get("bpm_to"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND t.bpm <= $%d", len(args))
	}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND t.search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}
	if q.Get("include_disliked") != "true" {
		args = append(args, userID(r))
		where += fmt.Sprintf(" AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $%d)", len(args))
	}

	var total int64
	countSQL := "SELECT count(*) FROM tracks t " + where
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf("%s %s ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d",
		trackSelect, where, p.sortBy, p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanTracks(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rows, err := s.pool.Query(r.Context(), trackSelect+` WHERE t.id = $1`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil || len(tracks) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	writeJSON(w, http.StatusOK, tracks[0])
}

// ── Genres ─────────────────────────────────────────────────────────

func (s *Store) listGenres(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT id, name FROM genres ORDER BY name`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Genre{}
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, g)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) getGenre(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var g Genre
	if err := s.pool.QueryRow(ctx, `SELECT id, name FROM genres WHERE id=$1`, id).Scan(&g.ID, &g.Name); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "genre not found")
		return
	}

	albRows, err := s.pool.Query(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
		WHERE al.genre_id = $1 ORDER BY ar.name NULLS LAST, al.year NULLS LAST, al.title`, id)
	var albums []Album
	if err == nil {
		albums, _ = scanAlbums(albRows)
		albRows.Close()
	}

	trkRows, err := s.pool.Query(ctx, trackSelect+`
		WHERE t.deleted_at IS NULL AND t.genre_id = $1
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY ar.name NULLS LAST, al.title NULLS LAST, t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title`,
		id, userID(r))
	var tracks []Track
	if err == nil {
		tracks, _ = scanTracks(trkRows)
		trkRows.Close()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"genre": g, "albums": albums, "tracks": tracks})
}

// ── Scan helpers ───────────────────────────────────────────────────

func scanAlbums(rows interface {
	Next() bool
	Scan(...interface{}) error
}) ([]Album, error) {
	out := []Album{}
	for rows.Next() {
		var a Album
		if err := rows.Scan(&a.ID, &a.Title, &a.ArtistID, &a.ArtistName, &a.Year, &a.GenreID, &a.CoverPath, &a.Description, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func scanTracks(rows interface {
	Next() bool
	Scan(...interface{}) error
}) ([]Track, error) {
	out := []Track{}
	for rows.Next() {
		var t Track
		if err := rows.Scan(&t.ID, &t.Title, &t.ArtistID, &t.ArtistName, &t.AlbumID, &t.AlbumTitle,
			&t.TrackNo, &t.DiscNo, &t.Year, &t.GenreID, &t.DurationSeconds, &t.Bitrate, &t.Format, &t.BPM,
			&t.ReplayGainTrack, &t.ReplayGainAlbum, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
