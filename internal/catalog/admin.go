package catalog

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// AdminRoutes registers admin-only catalog editing/deletion endpoints. The caller
// wraps them with RequireAuth + RequireAdmin.
func (s *Store) AdminRoutes(r chi.Router) {
	r.Put("/api/v1/admin/tracks/{id}", s.adminEditTrack)
	r.Delete("/api/v1/admin/tracks/{id}", s.adminDeleteTrack)
	r.Put("/api/v1/admin/albums/{id}", s.adminEditAlbum)
	r.Delete("/api/v1/admin/albums/{id}", s.adminDeleteAlbum)
	r.Put("/api/v1/admin/movies/{id}", s.adminEditMovie)
	r.Delete("/api/v1/admin/movies/{id}", s.adminDeleteMovie)
	r.Put("/api/v1/admin/episodes/{id}", s.adminEditEpisode)
	r.Delete("/api/v1/admin/episodes/{id}", s.adminDeleteEpisode)
}

// strPtr treats "" as "clear this override" (NULL).
func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func intPtr(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// ── Tracks ─────────────────────────────────────────────────────────
// Artist/album/genre edits RE-LINK the track to the existing-or-new entity
// (case-insensitive match) so corrections merge instead of leaving the track on
// a duplicate. Title/year/track_no/disc_no stay as DB overrides (the file is
// never modified).

func (s *Store) adminEditTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title   string `json:"title"`
		Artist  string `json:"artist"`
		Album   string `json:"album"`
		Genre   string `json:"genre"`
		Year    int    `json:"year"`
		TrackNo int    `json:"track_no"`
		DiscNo  int    `json:"disc_no"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	ctx := r.Context()

	var artistID, albumID, genreID *string
	if req.Artist != "" {
		var aid string
		if err := s.pool.QueryRow(ctx,
			`INSERT INTO artists (name, sort_name) VALUES ($1, lower($1))
			 ON CONFLICT (lower(name)) DO UPDATE SET name=EXCLUDED.name RETURNING id`, req.Artist).Scan(&aid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		artistID = &aid
	}
	if req.Album != "" {
		var alid string
		if err := s.pool.QueryRow(ctx,
			`INSERT INTO albums (title, artist_id) VALUES ($1,$2)
			 ON CONFLICT (artist_id, title) DO UPDATE SET title=EXCLUDED.title RETURNING id`,
			req.Album, artistID).Scan(&alid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		albumID = &alid
	}
	if req.Genre != "" {
		var gid string
		if err := s.pool.QueryRow(ctx,
			`INSERT INTO genres (name) VALUES ($1)
			 ON CONFLICT (name) DO UPDATE SET name=EXCLUDED.name RETURNING id`, req.Genre).Scan(&gid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		genreID = &gid
	}

	// Re-link the track to the resolved entities (COALESCE leaves blanks as-is).
	if _, err := s.pool.Exec(ctx, `
		UPDATE tracks SET artist_id=COALESCE($2,artist_id), album_id=COALESCE($3,album_id),
			genre_id=COALESCE($4,genre_id), updated_at=now() WHERE id=$1`,
		id, artistID, albumID, genreID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	// Track-specific display fields stay as overrides; clear the entity overrides
	// (their value now lives on the track's links).
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO track_overrides (track_id, title, artist, album, genre, year, track_no, disc_no, updated_at)
		VALUES ($1,$2,NULL,NULL,NULL,$3,$4,$5, now())
		ON CONFLICT (track_id) DO UPDATE SET
			title=EXCLUDED.title, artist=NULL, album=NULL, genre=NULL,
			year=EXCLUDED.year, track_no=EXCLUDED.track_no, disc_no=EXCLUDED.disc_no, updated_at=now()`,
		id, strPtr(req.Title), intPtr(req.Year), intPtr(req.TrackNo), intPtr(req.DiscNo)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM tracks WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE tracks SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Albums: real DB entities, edited directly ──

func (s *Store) adminEditAlbum(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Year        int    `json:"year"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE albums SET title=COALESCE(NULLIF($2,''), title), year=$3, description=NULLIF($4,''), updated_at=now()
		WHERE id=$1`, id, req.Title, intPtr(req.Year), req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	hard := r.URL.Query().Get("hard") == "true"
	if hard {
		if _, err := s.pool.Exec(ctx, `DELETE FROM tracks WHERE album_id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM albums WHERE id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	} else {
		// Soft delete: hide the album's tracks from the catalog.
		if _, err := s.pool.Exec(ctx,
			`UPDATE tracks SET deleted_at=now(), updated_at=now() WHERE album_id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Movies / music videos ──

func (s *Store) adminEditMovie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Year        int    `json:"year"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE movies SET title=COALESCE(NULLIF($2,''), title), year=$3, description=NULLIF($4,''), updated_at=now()
		WHERE id=$1`, id, req.Title, intPtr(req.Year), req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteMovie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM movies WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE movies SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Episodes ──

func (s *Store) adminEditEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE episodes SET title=COALESCE(NULLIF($2,''), title), description=NULLIF($3,''), updated_at=now()
		WHERE id=$1`, id, req.Title, req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM episodes WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE episodes SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
