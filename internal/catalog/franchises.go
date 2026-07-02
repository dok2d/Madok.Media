package catalog

// Manual movie franchises. The Movies grid shows each franchise as ONE card
// (folder-style) and hides its members from the flat list; a search query
// flattens everything back so grouped movies stay findable. Grouping is a
// purely manual admin action — no auto-detection by title.

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type Franchise struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Count   int     `json:"count"`
	CoverID *string `json:"cover_id,omitempty"` // newest member with a poster
}

// listFranchises returns all franchises with member counts and a cover.
func (s *Store) listFranchises(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT f.id, f.title,
			(SELECT count(*) FROM movies m WHERE m.franchise_id = f.id AND m.deleted_at IS NULL),
			(SELECT m.id FROM movies m
			 WHERE m.franchise_id = f.id AND m.deleted_at IS NULL AND m.poster_path IS NOT NULL
			 ORDER BY m.year NULLS LAST, m.created_at LIMIT 1)
		FROM franchises f
		ORDER BY f.title`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Franchise{}
	for rows.Next() {
		var f Franchise
		if err := rows.Scan(&f.ID, &f.Title, &f.Count, &f.CoverID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if f.Count > 0 {
			out = append(out, f)
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// getFranchise returns one franchise with its movies, oldest release first.
func (s *Store) getFranchise(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var title string
	if err := s.pool.QueryRow(ctx, `SELECT title FROM franchises WHERE id=$1`, id).Scan(&title); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "franchise not found")
		return
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
		FROM movies WHERE franchise_id = $1 AND deleted_at IS NULL
		ORDER BY year NULLS LAST, title`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	movies, err := scanMovies(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "title": title, "data": movies})
}

// adminCreateFranchise creates (or reuses, case-insensitively, by title) a
// franchise and assigns the listed movies to it.
func (s *Store) adminCreateFranchise(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title    string   `json:"title"`
		MovieIDs []string `json:"movie_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "title required")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	ctx := r.Context()
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO franchises (title) VALUES ($1)
		ON CONFLICT (lower(title)) DO UPDATE SET title = franchises.title
		RETURNING id`, req.Title).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if len(req.MovieIDs) > 0 {
		if _, err := s.pool.Exec(ctx,
			`UPDATE movies SET franchise_id = $1, updated_at = now() WHERE id = ANY($2::uuid[])`,
			id, req.MovieIDs); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "title": req.Title})
}

// adminUnassignFranchise detaches movies from whatever franchise they are in;
// franchises left empty are removed.
func (s *Store) adminUnassignFranchise(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MovieIDs []string `json:"movie_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.MovieIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid_request", "movie_ids required")
		return
	}
	ctx := r.Context()
	if _, err := s.pool.Exec(ctx,
		`UPDATE movies SET franchise_id = NULL, updated_at = now() WHERE id = ANY($1::uuid[])`,
		req.MovieIDs); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	_, _ = s.pool.Exec(ctx, `
		DELETE FROM franchises f
		WHERE NOT EXISTS (SELECT 1 FROM movies m WHERE m.franchise_id = f.id AND m.deleted_at IS NULL)`)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// adminDeleteFranchise dissolves a franchise: members return to the flat list.
func (s *Store) adminDeleteFranchise(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM franchises WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// movies.franchise_id has ON DELETE SET NULL — members are freed by the FK.
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
