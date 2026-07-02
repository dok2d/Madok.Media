package catalog

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

var movieSort = map[string]string{"title": "title", "year": "year", "recently_added": "created_at", "": "title"}
var seriesSort = map[string]string{"title": "title", "recently_added": "created_at", "": "title"}

func (s *Store) listMovies(w http.ResponseWriter, r *http.Request) {
	s.listMoviesFiltered(w, r, false) // Video section: real movies only
}

// listMusicVideos serves video files found under the audio root (Music section).
func (s *Store) listMusicVideos(w http.ResponseWriter, r *http.Request) {
	s.listMoviesFiltered(w, r, true)
}

// WebChannel is a "web" video channel (a folder under video_root/youtube/).
type WebChannel struct {
	Channel string `json:"channel"`
	Count   int    `json:"count"`
}

// listWebChannels returns the channels of web videos with their video counts.
func (s *Store) listWebChannels(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT web_channel, count(*) FROM movies
		WHERE is_web AND deleted_at IS NULL AND web_channel IS NOT NULL
		GROUP BY web_channel ORDER BY web_channel`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []WebChannel{}
	for rows.Next() {
		var c WebChannel
		if err := rows.Scan(&c.Channel, &c.Count); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// listWebVideos returns the videos of a web channel (paginated).
func (s *Store) listWebVideos(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, movieSort, "title")
	ctx := r.Context()
	channel := r.URL.Query().Get("channel")
	if channel == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "channel required")
		return
	}
	total, err := s.countTotal(r,
		`SELECT count(*) FROM movies WHERE is_web AND deleted_at IS NULL AND web_channel=$1`, channel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
		FROM movies WHERE is_web AND deleted_at IS NULL AND web_channel=$1
		ORDER BY title LIMIT $2 OFFSET $3`, channel, p.limit, p.offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanMovies(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) listMoviesFiltered(w http.ResponseWriter, r *http.Request, musicVideo bool) {
	p := parseList(r, movieSort, "title")
	ctx := r.Context()
	q := r.URL.Query()

	where := "WHERE deleted_at IS NULL AND is_web = false"
	if musicVideo {
		where += " AND is_music_video = true"
	} else {
		where += " AND is_music_video = false"
	}
	// Franchise members are folded behind their franchise card in the flat
	// grid; a search query flattens everything back so they stay findable.
	if !musicVideo && strings.TrimSpace(q.Get("q")) == "" && q.Get("include_franchised") != "true" {
		where += " AND franchise_id IS NULL"
	}
	args := []interface{}{}
	if v := q.Get("genre_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND genre_id = $%d", len(args))
	}
	if v := q.Get("year_from"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND year >= $%d", len(args))
	}
	if v := q.Get("year_to"); v != "" {
		args = append(args, atoiOr(v, 0))
		where += fmt.Sprintf(" AND year <= $%d", len(args))
	}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}

	total, err := s.countTotal(r, "SELECT count(*) FROM movies "+where, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf(`SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
		FROM movies %s ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d`, where, p.sortBy, p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanMovies(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getMovie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rows, err := s.pool.Query(r.Context(), `SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at FROM movies WHERE id=$1 AND deleted_at IS NULL`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanMovies(rows)
	if err != nil || len(out) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "movie not found")
		return
	}
	tracks, _ := s.audioTracks(r.Context(), "movie", id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"movie": out[0], "audio_tracks": tracks})
}

// VideoAudioTrack is an embedded audio stream offered for selection.
type VideoAudioTrack struct {
	Index     int    `json:"index"`
	Language  string `json:"language"`
	Codec     string `json:"codec"`
	IsDefault bool   `json:"is_default"`
}

func (s *Store) audioTracks(ctx context.Context, mtype, id string) ([]VideoAudioTrack, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT index, COALESCE(language,''), COALESCE(codec,''), is_default FROM video_tracks
		 WHERE media_type=$1 AND media_id=$2 AND kind='audio' ORDER BY index`, mtype, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoAudioTrack{}
	for rows.Next() {
		var t VideoAudioTrack
		if err := rows.Scan(&t.Index, &t.Language, &t.Codec, &t.IsDefault); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) listSeries(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, seriesSort, "title")
	ctx := r.Context()
	where, args := "WHERE true", []interface{}{}
	if p.q != "" {
		args = append(args, p.q)
		where += fmt.Sprintf(" AND search_tsv @@ plainto_tsquery('russian', $%d)", len(args))
	}
	total, err := s.countTotal(r, "SELECT count(*) FROM series "+where, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	args = append(args, p.limit, p.offset)
	sql := fmt.Sprintf(`SELECT id, title, description, poster_path, created_at FROM series %s
		ORDER BY %s %s NULLS LAST LIMIT $%d OFFSET $%d`, where, p.sortBy, p.order, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		var se Series
		if err := rows.Scan(&se.ID, &se.Title, &se.Description, &se.PosterPath, &se.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, se)
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

func (s *Store) getSeries(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var se Series
	err := s.pool.QueryRow(ctx, `SELECT id, title, description, poster_path, created_at FROM series WHERE id=$1`, id).
		Scan(&se.ID, &se.Title, &se.Description, &se.PosterPath, &se.CreatedAt)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT id, series_id, number FROM seasons WHERE series_id=$1 ORDER BY number`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	seasons := []Season{}
	for rows.Next() {
		var sn Season
		if err := rows.Scan(&sn.ID, &sn.SeriesID, &sn.Number); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		seasons = append(seasons, sn)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"series": se, "seasons": seasons})
}

func (s *Store) getSeason(w http.ResponseWriter, r *http.Request) {
	seriesID := chi.URLParam(r, "id")
	number := atoiOr(chi.URLParam(r, "number"), -1)
	ctx := r.Context()
	uid := userID(r)

	var seasonID string
	err := s.pool.QueryRow(ctx, `SELECT id FROM seasons WHERE series_id=$1 AND number=$2`, seriesID, number).Scan(&seasonID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "season not found")
		return
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.season_id, e.number, e.title, e.duration_seconds, e.description, e.thumbnail_path,
			(we.episode_id IS NOT NULL) AS watched, COALESCE(we.position_seconds, 0)
		FROM episodes e
		LEFT JOIN watched_episodes we ON we.episode_id = e.id AND we.user_id = $2
		WHERE e.season_id = $1 AND e.deleted_at IS NULL ORDER BY e.number`, seasonID, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	eps, err := scanEpisodes(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"season_number": number, "episodes": eps})
}

func (s *Store) getEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT e.id, e.season_id, e.number, e.title, e.duration_seconds, e.description, e.thumbnail_path,
			(we.episode_id IS NOT NULL) AS watched, COALESCE(we.position_seconds, 0)
		FROM episodes e
		LEFT JOIN watched_episodes we ON we.episode_id = e.id AND we.user_id = $2
		WHERE e.id = $1 AND e.deleted_at IS NULL`, id, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	eps, err := scanEpisodes(rows)
	if err != nil || len(eps) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "episode not found")
		return
	}
	tracks, _ := s.audioTracks(r.Context(), "episode", id)
	nextID := s.adjacentEpisode(r.Context(), id, true)
	prevID := s.adjacentEpisode(r.Context(), id, false)

	// Series/season context for the episode breadcrumb.
	var seasonNum int
	var seriesID, seriesTitle string
	_ = s.pool.QueryRow(r.Context(),
		`SELECT se.number, sr.id, sr.title FROM seasons se JOIN series sr ON sr.id = se.series_id WHERE se.id = $1`,
		eps[0].SeasonID).Scan(&seasonNum, &seriesID, &seriesTitle)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"episode": eps[0], "audio_tracks": tracks, "next_id": nextID, "prev_id": prevID,
		"season_number": seasonNum, "series_id": seriesID, "series_title": seriesTitle,
	})
}

// adjacentEpisode returns the id of the next (or previous) episode in the series,
// ordered across seasons; "" when there is none.
func (s *Store) adjacentEpisode(ctx context.Context, id string, next bool) string {
	cmp, order := ">", "ASC"
	if !next {
		cmp, order = "<", "DESC"
	}
	q := fmt.Sprintf(`
		WITH cur AS (
			SELECT se.series_id, se.number AS snum, e.number AS enum
			FROM episodes e JOIN seasons se ON se.id = e.season_id WHERE e.id = $1
		)
		SELECT e2.id FROM episodes e2
		JOIN seasons s2 ON s2.id = e2.season_id, cur
		WHERE s2.series_id = cur.series_id AND e2.deleted_at IS NULL
		  AND (s2.number, e2.number) %s (cur.snum, cur.enum)
		ORDER BY s2.number %s, e2.number %s LIMIT 1`, cmp, order, order)
	var out string
	_ = s.pool.QueryRow(ctx, q, id).Scan(&out)
	return out
}

func scanMovies(rows interface {
	Next() bool
	Scan(...interface{}) error
}) ([]Movie, error) {
	out := []Movie{}
	for rows.Next() {
		var m Movie
		if err := rows.Scan(&m.ID, &m.Title, &m.Year, &m.GenreID, &m.DurationSeconds, &m.Description, &m.PosterPath, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func scanEpisodes(rows interface {
	Next() bool
	Scan(...interface{}) error
}) ([]Episode, error) {
	out := []Episode{}
	for rows.Next() {
		var e Episode
		if err := rows.Scan(&e.ID, &e.SeasonID, &e.Number, &e.Title, &e.DurationSeconds, &e.Description, &e.ThumbnailPath, &e.Watched, &e.PositionSeconds); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}
