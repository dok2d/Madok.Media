package catalog

// Manual movie franchises over the unified video model (video_item). A video
// section shows each franchise as ONE folder card and hides its members from
// the flat item list. Grouping is a purely manual admin action — no
// auto-detection by title.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// sectionFranchiseNodes returns franchise folder cards for franchises whose
// members live in this section (cover = earliest member; posters are keyed by
// item id in the cover store).
func (s *Store) sectionFranchiseNodes(ctx context.Context, sectionID string) ([]MediaNode, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.title, count(*),
			(SELECT vi2.id FROM video_item vi2
			 WHERE vi2.franchise_id = f.id AND vi2.deleted_at IS NULL
			 ORDER BY vi2.year NULLS LAST, vi2.created_at LIMIT 1)
		FROM franchises f
		JOIN video_item vi ON vi.franchise_id = f.id AND vi.deleted_at IS NULL AND vi.section_id = $1
		GROUP BY f.id, f.title
		ORDER BY f.title`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaNode{}
	for rows.Next() {
		var id, title, cover string
		var count int
		if err := rows.Scan(&id, &title, &count, &cover); err != nil {
			return nil, err
		}
		out = append(out, MediaNode{Kind: "group", ID: id, Title: title, Cover: cover,
			Count: count, Target: "franchise"})
	}
	return out, rows.Err()
}

// looseUnfranchisedItems mirrors videoItems(section, nil) minus franchise
// members — they are folded behind their franchise card.
func (s *Store) looseUnfranchisedItems(ctx context.Context, sectionID string) ([]VideoItem, error) {
	return s.videoItemRowsErr(ctx, `
		SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		FROM video_item
		WHERE section_id = $1 AND container_id IS NULL AND deleted_at IS NULL AND franchise_id IS NULL
		ORDER BY ordinal, title`, sectionID)
}

// getFranchise returns one franchise with its member items, oldest first.
func (s *Store) getFranchise(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var title string
	if err := s.pool.QueryRow(ctx, `SELECT title FROM franchises WHERE id=$1`, id).Scan(&title); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "franchise not found")
		return
	}
	items, err := s.videoItemRowsErr(ctx, `
		SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		FROM video_item WHERE franchise_id = $1 AND deleted_at IS NULL
		ORDER BY year NULLS LAST, title`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "title": title, "data": items})
}

// adminCreateFranchise creates (or reuses, case-insensitively, by title) a
// franchise and assigns the listed video items to it.
func (s *Store) adminCreateFranchise(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string   `json:"title"`
		ItemIDs []string `json:"item_ids"`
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
	if len(req.ItemIDs) > 0 {
		if _, err := s.pool.Exec(ctx,
			`UPDATE video_item SET franchise_id = $1, updated_at = now() WHERE id = ANY($2::uuid[])`,
			id, req.ItemIDs); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "title": req.Title})
}

// adminUnassignFranchise detaches items from whatever franchise they are in;
// franchises left empty are removed.
func (s *Store) adminUnassignFranchise(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemIDs []string `json:"item_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.ItemIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid_request", "item_ids required")
		return
	}
	ctx := r.Context()
	if _, err := s.pool.Exec(ctx,
		`UPDATE video_item SET franchise_id = NULL, updated_at = now() WHERE id = ANY($1::uuid[])`,
		req.ItemIDs); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	_, _ = s.pool.Exec(ctx, `
		DELETE FROM franchises f
		WHERE NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.franchise_id = f.id AND vi.deleted_at IS NULL)`)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// adminDeleteFranchise dissolves a franchise: members return to the flat list
// (video_item.franchise_id has ON DELETE SET NULL).
func (s *Store) adminDeleteFranchise(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM franchises WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
