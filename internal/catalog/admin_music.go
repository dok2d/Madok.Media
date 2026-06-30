package catalog

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// adminEditArtist updates an artist's name / sort name / bio.
func (s *Store) adminEditArtist(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Name     string `json:"name"`
		SortName string `json:"sort_name"`
		Bio      string `json:"bio"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE artists SET name=COALESCE(NULLIF($2,''), name), sort_name=NULLIF($3,''),
			bio=NULLIF($4,''), updated_at=now() WHERE id=$1`,
		id, req.Name, req.SortName, req.Bio)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// adminDeleteArtist removes an artist, detaching it from tracks/albums first
// (track_artists/album_artists cascade away).
func (s *Store) adminDeleteArtist(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	_, _ = s.pool.Exec(ctx, `UPDATE tracks SET artist_id=NULL WHERE artist_id=$1`, id)
	_, _ = s.pool.Exec(ctx, `UPDATE albums SET artist_id=NULL WHERE artist_id=$1`, id)
	if _, err := s.pool.Exec(ctx, `DELETE FROM artists WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// adminEditGenre renames a genre.
func (s *Store) adminEditGenre(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if _, err := s.pool.Exec(r.Context(),
		`UPDATE genres SET name=COALESCE(NULLIF($2,''), name) WHERE id=$1`, id, req.Name); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// adminDeleteGenre removes a genre, detaching it from tracks/albums/movies.
func (s *Store) adminDeleteGenre(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	for _, t := range []string{"tracks", "albums", "movies"} {
		_, _ = s.pool.Exec(ctx, `UPDATE `+t+` SET genre_id=NULL WHERE genre_id=$1`, id)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM genres WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
