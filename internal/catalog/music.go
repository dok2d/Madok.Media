package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Catalog isolation: the music catalog (Artists/Albums/Genres/Tracks, the music
// home, playlist-of-day, generated playlists, search) only includes tracks NOT
// assigned to a custom music section (section_id IS NULL). Custom sections
// (audiobooks/podcasts/clips) are excluded from the catalog and shown only in
// their own section.
const catalogAlbumFilter = ` AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.section_id IS NULL AND t.deleted_at IS NULL)`

// Two independent, index-friendly EXISTS OR'd at the top level (idx_tracks_artist
// and idx_track_artists_artist), instead of the old single EXISTS whose inner
// (t.artist_id=… OR EXISTS …) disjunction blocked index use and forced a
// correlated per-artist scan of tracks — the root cause of the slow Artists page.
// Covers both the direct primary link and multi-artist credits.
const catalogArtistFilter = ` AND (EXISTS (SELECT 1 FROM tracks t WHERE t.artist_id = artists.id AND t.section_id IS NULL AND t.deleted_at IS NULL) OR EXISTS (SELECT 1 FROM track_artists ta JOIN tracks t ON t.id = ta.track_id WHERE ta.artist_id = artists.id AND t.section_id IS NULL AND t.deleted_at IS NULL))`

var artistSort = map[string]string{"name": "sort_name", "recently_added": "created_at", "": "sort_name"}
var albumSort = map[string]string{"title": "title", "year": "year", "recently_added": "created_at", "": "title"}
var trackSort = map[string]string{"title": "t.title", "recently_added": "t.created_at", "bpm": "t.bpm", "danceability": "t.danceability", "": "t.title"}

// ── Artists ────────────────────────────────────────────────────────

func (s *Store) listArtists(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, artistSort, "name")
	ctx := r.Context()

	where, args := "WHERE true", []interface{}{}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}
	// Alphabet strip: single letter, or '#' for names starting with anything else.
	if v := r.URL.Query().Get("letter"); v != "" && len([]rune(v)) == 1 {
		if v == "#" {
			where += ` AND upper(left(coalesce(nullif(sort_name,''), name), 1)) !~ '[A-ZА-ЯЁ]'`
		} else {
			args = append(args, strings.ToUpper(v))
			where += fmt.Sprintf(` AND upper(left(coalesce(nullif(sort_name,''), name), 1)) = $%d`, len(args))
		}
	}
	where += catalogArtistFilter

	total, err := s.countTotal(r, "SELECT count(*) FROM artists "+where, args...)
	// Личная популярность: прослушивания ЭТОГО пользователя. Аргумент
	// добавляется после countTotal — счётчику он не нужен.
	popJoin := ""
	if r.URL.Query().Get("sort") == "popular" {
		args = append(args, userID(r))
		popJoin = fmt.Sprintf(` LEFT JOIN (
			SELECT t.artist_id AS aid, count(*) AS plays
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $%d GROUP BY t.artist_id) pc ON pc.aid = artists.id`, len(args))
		p.sortBy = "COALESCE(pc.plays, 0) DESC, sort_name"
		p.order = "ASC"
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	args = append(args, p.limit, p.offset)
	// Card extras per row: album/track counts and the newest album for artwork.
	// Counts cover BOTH the primary link (tracks.artist_id / albums.artist_id)
	// and multi-artist credits (track_artists / album_artists) — co-credited
	// artists used to show "0 треков" here while their page listed plenty.
	// UNION dedups; each arm is an index probe, keeping the page fast.
	q := fmt.Sprintf(`SELECT id, name, sort_name, bio, created_at, has_image,
			(SELECT count(*) FROM (
				SELECT al.id FROM albums al WHERE al.artist_id = artists.id
				UNION
				SELECT aa.album_id FROM album_artists aa WHERE aa.artist_id = artists.id
			) ua),
			(SELECT count(*) FROM (
				SELECT t.id FROM tracks t
				WHERE t.artist_id = artists.id AND t.deleted_at IS NULL AND t.section_id IS NULL
				UNION
				SELECT t.id FROM track_artists ta JOIN tracks t ON t.id = ta.track_id
				WHERE ta.artist_id = artists.id AND t.deleted_at IS NULL AND t.section_id IS NULL
			) ut),
			COALESCE(
				(SELECT al.id FROM albums al WHERE al.artist_id = artists.id ORDER BY al.year DESC NULLS LAST, al.created_at DESC LIMIT 1),
				(SELECT aa.album_id FROM album_artists aa JOIN albums al ON al.id = aa.album_id
				 WHERE aa.artist_id = artists.id ORDER BY al.year DESC NULLS LAST, al.created_at DESC LIMIT 1),
				(SELECT t.album_id FROM track_artists ta JOIN tracks t ON t.id = ta.track_id
				 WHERE ta.artist_id = artists.id AND t.album_id IS NOT NULL AND t.deleted_at IS NULL AND t.section_id IS NULL LIMIT 1)
			)
		FROM artists%s %s
		ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d`, popJoin, where, p.sortBy, p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()

	out := []Artist{}
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt, &a.HasImage,
			&a.AlbumCount, &a.TrackCount, &a.CoverAlbumID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

// trackLyrics returns the embedded lyrics of one track (extracted from tags at
// scan time; empty string when the file has none).
func (s *Store) trackLyrics(w http.ResponseWriter, r *http.Request) {
	var lyrics *string
	err := s.pool.QueryRow(r.Context(),
		`SELECT lyrics FROM tracks WHERE id = $1 AND deleted_at IS NULL`,
		chi.URLParam(r, "id")).Scan(&lyrics)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	out := ""
	if lyrics != nil {
		out = *lyrics
	}
	writeJSON(w, http.StatusOK, map[string]string{"lyrics": out})
}

type simArtist struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	HasImage     bool    `json:"has_image"`
	CoverAlbumID *string `json:"cover_album_id,omitempty"`
}

const simArtistCols = `ar.id, ar.name, ar.has_image,
	COALESCE(
		(SELECT al.id FROM albums al WHERE al.artist_id = ar.id ORDER BY al.year DESC NULLS LAST LIMIT 1),
		(SELECT aa.album_id FROM album_artists aa WHERE aa.artist_id = ar.id LIMIT 1),
		(SELECT t2.album_id FROM tracks t2
		 WHERE t2.artist_id = ar.id AND t2.album_id IS NOT NULL AND t2.deleted_at IS NULL LIMIT 1)
	)`

// similarArtists: the artist_similar cache (Deezer related-artists, matched
// against the local library) ranked first, topped up to 12 with the genre
// heuristic. A stale/empty cache triggers a background refresh (single-flight;
// visible on the NEXT page view) — the response itself never waits on the
// external API.
func (s *Store) similarArtists(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	out := []simArtist{}
	seen := map[string]bool{id: true}

	rows, err := s.pool.Query(ctx, `
		SELECT `+simArtistCols+`
		FROM artist_similar sim JOIN artists ar ON ar.id = sim.similar_id
		WHERE sim.artist_id = $1
		ORDER BY sim.rank LIMIT 12`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	for rows.Next() {
		var a simArtist
		if err := rows.Scan(&a.ID, &a.Name, &a.HasImage, &a.CoverAlbumID); err != nil {
			rows.Close()
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		seen[a.ID] = true
		out = append(out, a)
	}
	rows.Close()

	// Top up with the genre heuristic (also the cold-start answer).
	if len(out) < 12 {
		grows, err := s.pool.Query(ctx, `
			WITH my_genres AS (
				SELECT DISTINCT genre_id FROM tracks
				WHERE artist_id = $1 AND genre_id IS NOT NULL AND deleted_at IS NULL
			)
			SELECT `+simArtistCols+`, count(*) AS score
			FROM tracks t
			JOIN artists ar ON ar.id = t.artist_id
			WHERE t.genre_id IN (SELECT genre_id FROM my_genres)
			  AND t.artist_id <> $1 AND t.deleted_at IS NULL AND t.section_id IS NULL
			GROUP BY ar.id, ar.name, ar.has_image
			ORDER BY score DESC
			LIMIT 12`, id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		for grows.Next() && len(out) < 12 {
			var a simArtist
			var score int
			if err := grows.Scan(&a.ID, &a.Name, &a.HasImage, &a.CoverAlbumID, &score); err != nil {
				grows.Close()
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			out = append(out, a)
		}
		grows.Close()
	}

	// Lazy refresh: only artists whose pages are actually opened hit Deezer,
	// at most once per 30 days.
	if s.similar != nil {
		var name string
		var fetchedAt *time.Time
		if s.pool.QueryRow(ctx, `SELECT name, similar_fetched_at FROM artists WHERE id=$1`, id).
			Scan(&name, &fetchedAt) == nil {
			if fetchedAt == nil || time.Since(*fetchedAt) > 30*24*time.Hour {
				s.similar.FetchAsync(id, name)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

const artistTracksPage = 100

func (s *Store) getArtist(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var a Artist
	err := s.pool.QueryRow(ctx, `SELECT id, name, sort_name, bio, created_at, has_image FROM artists WHERE id=$1`, id).
		Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt, &a.HasImage)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "artist not found")
		return
	}
	albums, _ := s.albumsByArtist(ctx, id)
	// The artist page carries only a PREVIEW of the track list (top by plays);
	// the full list lives on /music/artists/{id}/tracks with endless scroll —
	// a prolific artist can hold thousands of tracks, and shipping them all
	// froze artist→artist navigation.
	tracks, total, _ := s.tracksByArtist(ctx, id, userID(r), 15, 0)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"artist": a, "albums": albums, "tracks": tracks, "tracks_total": total,
	})
}

// artistTracks serves further pages of the artist's track list.
func (s *Store) artistTracks(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit := atoiOr(r.URL.Query().Get("limit"), artistTracksPage)
	if limit < 1 || limit > 500 {
		limit = artistTracksPage
	}
	offset := atoiOr(r.URL.Query().Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	tracks, total, err := s.tracksByArtist(r.Context(), id, userID(r), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var name string
	_ = s.pool.QueryRow(r.Context(), `SELECT name FROM artists WHERE id=$1`, id).Scan(&name)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": tracks, "total": total, "artist_name": name})
}

// artistAlbums serves the standalone "all albums of an artist" page.
func (s *Store) artistAlbums(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	albums, err := s.albumsByArtist(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var name string
	_ = s.pool.QueryRow(r.Context(), `SELECT name FROM artists WHERE id=$1`, id).Scan(&name)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": albums, "artist_name": name})
}

// tracksByArtist returns one page of tracks where the artist is any of the
// credited artists, plus the total. Order: most-played first (play counts
// across ALL users — server-wide popularity); never-played tracks follow,
// newest albums first, keeping the in-album disc/track order. The play-count
// aggregate is scoped to THIS artist's tracks — aggregating the whole
// listening_events table per page load was the slow part.
func (s *Store) tracksByArtist(ctx context.Context, artistID, uid string, limit, offset int) ([]Track, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tracks t
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND t.id IN (SELECT track_id FROM track_artists WHERE artist_id = $1)
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)`,
		artistID, uid).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, trackSelect+`
		LEFT JOIN (
			SELECT le.track_id, count(*) AS plays FROM listening_events le
			WHERE le.track_id IN (SELECT track_id FROM track_artists WHERE artist_id = $1)
			GROUP BY le.track_id
		) pc ON pc.track_id = t.id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND t.id IN (SELECT track_id FROM track_artists WHERE artist_id = $1)
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY COALESCE(pc.plays, 0) DESC,
			al.year DESC NULLS LAST, al.created_at DESC NULLS LAST, al.title NULLS LAST,
			t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title
		LIMIT $3 OFFSET $4`, artistID, uid, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	s.markFavorites(ctx, uid, tracks)
	return tracks, total, err
}

func (s *Store) albumsByArtist(ctx context.Context, artistID string) ([]Album, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]') FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
		WHERE al.id IN (SELECT album_id FROM album_artists WHERE artist_id = $1)`+catalogAlbumFilter+`
		ORDER BY al.year NULLS LAST, al.title`, artistID)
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
		// Genre lives on TRACKS (the scanner never sets albums.genre_id), and the
		// facet list is built from tracks too — matching al.genre_id alone made
		// every genre filter return an empty page.
		args = append(args, v)
		where += fmt.Sprintf(` AND (al.genre_id = $%d OR EXISTS (
			SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.genre_id = $%d AND t.deleted_at IS NULL))`,
			len(args), len(args))
	}
	yf, yt := q.Get("year_from"), q.Get("year_to")
	if yf != "" || yt != "" {
		// Same story for years: fall back to the album's tracks when the album
		// row itself has no year. Both bounds apply to the same track.
		albumCond, trackCond := "true", "t.deleted_at IS NULL"
		if yf != "" {
			args = append(args, atoiOr(yf, 0))
			albumCond += fmt.Sprintf(" AND al.year >= $%d", len(args))
			trackCond += fmt.Sprintf(" AND t.year >= $%d", len(args))
		}
		if yt != "" {
			args = append(args, atoiOr(yt, 0))
			albumCond += fmt.Sprintf(" AND al.year <= $%d", len(args))
			trackCond += fmt.Sprintf(" AND t.year <= $%d", len(args))
		}
		where += fmt.Sprintf(` AND ((al.year IS NOT NULL AND %s) OR EXISTS (
			SELECT 1 FROM tracks t WHERE t.album_id = al.id AND %s))`, albumCond, trackCond)
	}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND al.search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}
	if v := q.Get("letter"); v != "" && len([]rune(v)) == 1 {
		if v == "#" {
			where += ` AND upper(left(al.title, 1)) !~ '[A-ZА-ЯЁ]'`
		} else {
			args = append(args, strings.ToUpper(v))
			where += fmt.Sprintf(` AND upper(left(al.title, 1)) = $%d`, len(args))
		}
	}
	where += catalogAlbumFilter

	total, err := s.countTotal(r, "SELECT count(*) FROM albums al "+where, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	popJoin, orderExpr := "", fmt.Sprintf("al.%s %s", strings.TrimPrefix(p.sortBy, "al."), p.order)
	if q.Get("sort") == "popular" {
		args = append(args, userID(r))
		popJoin = fmt.Sprintf(` LEFT JOIN (
			SELECT t.album_id AS alid, count(*) AS plays
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $%d GROUP BY t.album_id) pc ON pc.alid = al.id`, len(args))
		orderExpr = "COALESCE(pc.plays, 0) DESC, al.title ASC"
	}
	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf(`
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]') FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id%s
		%s ORDER BY %s NULLS LAST LIMIT $%d OFFSET $%d`,
		popJoin, where, orderExpr, len(args)-1, len(args))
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
	var artistsJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]') FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id WHERE al.id=$1`, id).
		Scan(&a.ID, &a.Title, &a.ArtistID, &a.ArtistName, &a.Year, &a.GenreID, &a.CoverPath, &a.Description, &a.CreatedAt, &artistsJSON)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "album not found")
		return
	}
	_ = json.Unmarshal(artistsJSON, &a.Artists)
	tracks, _ := s.tracksByAlbum(ctx, id, userID(r))
	genres, _ := s.albumGenres(ctx, id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"album": a, "tracks": tracks, "genres": genres})
}

// albumGenres returns the distinct genres of an album: its own genre plus the
// genres of its tracks (mixed-genre albums list them all).
func (s *Store) albumGenres(ctx context.Context, albumID string) ([]Genre, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT g.id, g.name FROM (
			SELECT t.genre_id AS gid FROM tracks t
			WHERE t.album_id = $1 AND t.deleted_at IS NULL AND t.genre_id IS NOT NULL
			UNION
			SELECT al.genre_id FROM albums al WHERE al.id = $1 AND al.genre_id IS NOT NULL
		) u JOIN genres g ON g.id = u.gid
		ORDER BY g.name`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Genre{}
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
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
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	s.markFavorites(ctx, uid, tracks)
	return tracks, nil
}

// ── Tracks ─────────────────────────────────────────────────────────

// trackArtistsAgg / albumArtistsAgg build the ordered multi-artist JSON arrays.
const trackArtistsAgg = `(SELECT COALESCE(json_agg(json_build_object('id', ar2.id, 'name', ar2.name) ORDER BY ta.position), '[]')
	FROM track_artists ta JOIN artists ar2 ON ar2.id = ta.artist_id WHERE ta.track_id = t.id)`
const albumArtistsAgg = `(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]')
	FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)`

const trackSelect = `
	SELECT t.id, COALESCE(o.title, t.title), t.artist_id, COALESCE(o.artist, ar.name),
		t.album_id, COALESCE(o.album, al.title),
		COALESCE(o.track_no, t.track_no), COALESCE(o.disc_no, t.disc_no), COALESCE(o.year, t.year),
		t.genre_id, t.duration_seconds, t.bitrate, t.format, t.bpm,
		COALESCE(t.replaygain_track, t.replay_gain), t.replaygain_album,
		t.danceability, t.music_key, t.music_scale, t.ml_tags,
		(t.lyrics IS NOT NULL AND t.lyrics <> ''), t.created_at,
		` + trackArtistsAgg + `
	FROM tracks t
	LEFT JOIN artists ar ON ar.id = t.artist_id
	LEFT JOIN albums al ON al.id = t.album_id
	LEFT JOIN track_overrides o ON o.track_id = t.id`

func (s *Store) listTracks(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, trackSort, "title")
	ctx := r.Context()
	q := r.URL.Query()

	where := "WHERE t.deleted_at IS NULL AND t.section_id IS NULL"
	args := []interface{}{}
	// Батч по id (до 200): клиент освежает мету оффлайн-кэша одним запросом.
	if v := q.Get("ids"); v != "" {
		ids := strings.Split(v, ",")
		if len(ids) > 200 {
			ids = ids[:200]
		}
		args = append(args, ids)
		where += fmt.Sprintf(" AND t.id = ANY($%d::uuid[])", len(args))
	}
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
	if v := q.Get("letter"); v != "" && len([]rune(v)) == 1 {
		if v == "#" {
			where += ` AND upper(left(t.title, 1)) !~ '[A-ZА-ЯЁ]'`
		} else {
			args = append(args, strings.ToUpper(v))
			where += fmt.Sprintf(` AND upper(left(t.title, 1)) = $%d`, len(args))
		}
	}
	if q.Get("include_disliked") != "true" {
		args = append(args, userID(r))
		where += fmt.Sprintf(" AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $%d)", len(args))
	}

	// Paging within unchanged filters reuses the client's known total: the
	// count(*) with the dislikes anti-join is the most expensive part of this
	// endpoint on big libraries, and it doesn't change between pages.
	total, err := s.countTotal(r, "SELECT count(*) FROM tracks t "+where, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	popJoin := ""
	if q.Get("sort") == "popular" {
		args = append(args, userID(r))
		popJoin = fmt.Sprintf(` LEFT JOIN (
			SELECT le.track_id AS tid, count(*) AS plays
			FROM listening_events le WHERE le.user_id = $%d GROUP BY le.track_id) pc ON pc.tid = t.id`, len(args))
		p.sortBy = "COALESCE(pc.plays, 0) DESC, t.title"
		p.order = "ASC"
	}
	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf("%s%s %s ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d",
		trackSelect, popJoin, where, p.sortBy, p.order, len(args)-1, len(args))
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
	s.markFavorites(ctx, userID(r), out)
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rows, err := s.pool.Query(r.Context(), trackSelect+` WHERE t.id = $1 AND t.deleted_at IS NULL`, id)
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
	s.markFavorites(r.Context(), userID(r), tracks)
	writeJSON(w, http.StatusOK, tracks[0])
}

// ── Genres ─────────────────────────────────────────────────────────

func (s *Store) listGenres(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT id, name FROM genres g
		WHERE EXISTS (SELECT 1 FROM tracks t WHERE t.genre_id = g.id AND t.section_id IS NULL AND t.deleted_at IS NULL)
		ORDER BY name`)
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

// catalogFacets returns only the filter values that actually exist in the music
// catalog (genres with tracks, years present, whether any track has a BPM), so
// the UI never offers a filter that would return nothing.
func (s *Store) catalogFacets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := struct {
		Genres          []Genre `json:"genres"`
		Years           []int   `json:"years"`
		HasBPM          bool    `json:"has_bpm"`
		HasDanceability bool    `json:"has_danceability"`
	}{Genres: []Genre{}, Years: []int{}}

	if rows, err := s.pool.Query(ctx, `SELECT id, name FROM genres g
		WHERE EXISTS (SELECT 1 FROM tracks t WHERE t.genre_id = g.id AND t.section_id IS NULL AND t.deleted_at IS NULL)
		ORDER BY name`); err == nil {
		for rows.Next() {
			var g Genre
			if rows.Scan(&g.ID, &g.Name) == nil {
				out.Genres = append(out.Genres, g)
			}
		}
		rows.Close()
	}
	if rows, err := s.pool.Query(ctx, `SELECT DISTINCT year FROM tracks
		WHERE year IS NOT NULL AND section_id IS NULL AND deleted_at IS NULL ORDER BY year DESC`); err == nil {
		for rows.Next() {
			var y int
			if rows.Scan(&y) == nil {
				out.Years = append(out.Years, y)
			}
		}
		rows.Close()
	}
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tracks
		WHERE bpm IS NOT NULL AND section_id IS NULL AND deleted_at IS NULL)`).Scan(&out.HasBPM)
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tracks
		WHERE danceability IS NOT NULL AND section_id IS NULL AND deleted_at IS NULL)`).Scan(&out.HasDanceability)

	writeJSON(w, http.StatusOK, out)
}

func (s *Store) getGenre(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var g Genre
	if err := s.pool.QueryRow(ctx, `SELECT id, name FROM genres WHERE id=$1`, id).Scan(&g.ID, &g.Name); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "genre not found")
		return
	}

	// Both lists are CAPPED: a big genre («Рок») holds hundreds of albums and
	// thousands of tracks, and the old single response shipped it all. Albums
	// preview links to the filtered Albums page; tracks page in via
	// /genres/{id}/tracks (endless scroll on the client).
	var albumsTotal int
	_ = s.pool.QueryRow(ctx,
		`SELECT count(*) FROM albums al WHERE al.genre_id = $1`+catalogAlbumFilter, id).Scan(&albumsTotal)
	// Albums preview ranked by server-wide popularity (plays of the album's
	// tracks across ALL users) — alphabetic order made the genre title page
	// look like «дискография группы на букву A».
	albRows, err := s.pool.Query(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]') FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
		LEFT JOIN (
			SELECT t.album_id, count(*) AS plays
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE t.genre_id = $1 AND t.album_id IS NOT NULL
			GROUP BY t.album_id
		) pc ON pc.album_id = al.id
		WHERE al.genre_id = $1`+catalogAlbumFilter+`
		ORDER BY COALESCE(pc.plays, 0) DESC, al.year DESC NULLS LAST, al.title LIMIT 24`, id)
	var albums []Album
	if err == nil {
		albums, _ = scanAlbums(albRows)
		albRows.Close()
	}

	tracks, tracksTotal, _ := s.tracksByGenre(ctx, id, userID(r), 100, 0)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"genre": g, "albums": albums, "albums_total": albumsTotal,
		"tracks": tracks, "tracks_total": tracksTotal,
	})
}

// genreTracks serves further pages of a genre's track list (endless scroll).
func (s *Store) genreTracks(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit := atoiOr(r.URL.Query().Get("limit"), 100)
	if limit < 1 || limit > 500 {
		limit = 100
	}
	offset := atoiOr(r.URL.Query().Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	tracks, total, err := s.tracksByGenre(r.Context(), id, userID(r), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": tracks, "total": total})
}

func (s *Store) tracksByGenre(ctx context.Context, genreID, uid string, limit, offset int) ([]Track, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tracks t
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL AND t.genre_id = $1
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)`,
		genreID, uid).Scan(&total); err != nil {
		return nil, 0, err
	}
	// Most-played first (all users), never-played tail keeps a stable
	// album-oriented order.
	rows, err := s.pool.Query(ctx, trackSelect+`
		LEFT JOIN (
			SELECT le.track_id, count(*) AS plays FROM listening_events le
			JOIN tracks tt ON tt.id = le.track_id AND tt.genre_id = $1
			GROUP BY le.track_id
		) pc ON pc.track_id = t.id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL AND t.genre_id = $1
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY COALESCE(pc.plays, 0) DESC,
			ar.name NULLS LAST, al.title NULLS LAST, t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title
		LIMIT $3 OFFSET $4`, genreID, uid, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	s.markFavorites(ctx, uid, tracks)
	return tracks, total, err
}

// ── Scan helpers ───────────────────────────────────────────────────

func scanAlbums(rows interface {
	Next() bool
	Scan(...interface{}) error
	Err() error
}) ([]Album, error) {
	out := []Album{}
	for rows.Next() {
		var a Album
		var artistsJSON []byte
		if err := rows.Scan(&a.ID, &a.Title, &a.ArtistID, &a.ArtistName, &a.Year, &a.GenreID, &a.CoverPath, &a.Description, &a.CreatedAt, &artistsJSON); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(artistsJSON, &a.Artists)
		out = append(out, a)
	}
	// A connection drop mid-iteration must not serve a truncated list as 200 OK.
	return out, rows.Err()
}

// markFavorites помечает Favorite=true у треков, лайкнутых пользователем,
// одним запросом. Дешевле и безопаснее, чем подзапрос в каждом trackSelect
// (нумерация параметров у вызовов разная).
func (s *Store) markFavorites(ctx context.Context, uid string, tracks []Track) {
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

func scanTracks(rows interface {
	Next() bool
	Scan(...interface{}) error
	Err() error
}) ([]Track, error) {
	out := []Track{}
	for rows.Next() {
		var t Track
		var artistsJSON, mlTagsJSON []byte
		if err := rows.Scan(&t.ID, &t.Title, &t.ArtistID, &t.ArtistName, &t.AlbumID, &t.AlbumTitle,
			&t.TrackNo, &t.DiscNo, &t.Year, &t.GenreID, &t.DurationSeconds, &t.Bitrate, &t.Format, &t.BPM,
			&t.ReplayGainTrack, &t.ReplayGainAlbum, &t.Danceability, &t.MusicKey, &t.MusicScale, &mlTagsJSON,
			&t.HasLyrics, &t.CreatedAt, &artistsJSON); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(artistsJSON, &t.Artists)
		if len(mlTagsJSON) > 0 {
			_ = json.Unmarshal(mlTagsJSON, &t.MLTags)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
