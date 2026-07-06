package catalog

// Manual movie franchises over the unified video model (video_item). A video
// section shows each franchise as ONE folder card and hides its members from
// the flat item list. Grouping is a purely manual admin action — no
// auto-detection by title.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// sectionFranchiseNodes returns franchise folder cards for franchises whose
// members live in this section (cover = earliest member; posters are keyed by
// item id in the cover store).
func (s *Store) sectionFranchiseNodes(ctx context.Context, sectionID string) ([]MediaNode, error) {
	// Cover: the uploaded franchise poster wins; else the earliest member's.
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.title, count(*),
			CASE WHEN f.has_poster THEN f.id::text ELSE
				(SELECT vi2.id::text FROM video_item vi2
				 WHERE vi2.franchise_id = f.id AND vi2.deleted_at IS NULL
				 ORDER BY vi2.year NULLS LAST, vi2.created_at LIMIT 1)
			END
		FROM franchises f
		JOIN video_item vi ON vi.franchise_id = f.id AND vi.deleted_at IS NULL AND vi.section_id = $1
		GROUP BY f.id, f.title, f.has_poster
		ORDER BY f.title`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaNode{}
	for rows.Next() {
		var id, title string
		var cover *string
		var count int
		if err := rows.Scan(&id, &title, &count, &cover); err != nil {
			return nil, err
		}
		n := MediaNode{Kind: "group", ID: id, Title: title, Count: count, Target: "franchise"}
		if cover != nil {
			n.Cover = *cover
		}
		out = append(out, n)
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
	var hasPoster bool
	if err := s.pool.QueryRow(ctx, `SELECT title, has_poster FROM franchises WHERE id=$1`, id).Scan(&title, &hasPoster); err != nil {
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
	// The members' section: the franchise page links «Добавить фильмы…» into
	// that section's grouping mode with the franchise name prefilled.
	var sectionID *string
	_ = s.pool.QueryRow(ctx, `SELECT section_id FROM video_item
		WHERE franchise_id = $1 AND deleted_at IS NULL LIMIT 1`, id).Scan(&sectionID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id": id, "title": title, "has_poster": hasPoster, "data": items, "section_id": sectionID,
	})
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

// adminSetFranchisePoster stores an uploaded poster keyed by the franchise id
// (same pattern as series covers), so /api/v1/covers/{franchiseID} serves it.
func (s *Store) adminSetFranchisePoster(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.covers == nil {
		writeErr(w, http.StatusServiceUnavailable, "covers_disabled", "cover storage unavailable")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "expected multipart upload")
		return
	}
	file, _, err := r.FormFile("cover")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "missing 'cover' file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "io_error", err.Error())
		return
	}
	if err := s.covers.Generate(id, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	ct, err := s.pool.Exec(r.Context(), `UPDATE franchises SET has_poster=true WHERE id=$1`, id)
	if err != nil || ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "franchise not found")
		return
	}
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
