package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Section is an admin-defined content category for the music or video area.
type Section struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	DisplayType string `json:"display_type"`
	ContentType string `json:"content_type"`
	AutoAdvance bool   `json:"auto_advance"`
	Shuffle     bool   `json:"shuffle"`
	IsBuiltin   bool   `json:"is_builtin"`
	Position    int    `json:"position"`
	ItemCount   int    `json:"item_count"`
}

// ── Public reads ───────────────────────────────────────────────────

// listSections returns the sections for one domain (music|video) with a live
// item count, ordered for display.
func (s *Store) listSections(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	if domain != "music" && domain != "video" {
		domain = "video"
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT se.id, se.name, se.domain, se.display_type, se.content_type,
		       se.auto_advance, se.shuffle, se.is_builtin, se.position,
		       CASE
		            WHEN se.content_type = 'series' AND se.is_builtin
		                 THEN (SELECT count(*) FROM series sr WHERE sr.section_id = se.id OR sr.section_id IS NULL)
		            WHEN se.content_type = 'series'
		                 THEN (SELECT count(*) FROM series sr WHERE sr.section_id = se.id)
		            WHEN se.domain = 'music' AND se.content_type <> 'clips'
		                 THEN (SELECT count(*) FROM tracks t WHERE t.section_id = se.id AND t.deleted_at IS NULL)
		            ELSE (SELECT count(*) FROM movies m WHERE m.section_id = se.id AND m.deleted_at IS NULL)
		       END AS item_count
		FROM sections se
		WHERE se.domain = $1
		ORDER BY se.position, se.name`, domain)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Section{}
	for rows.Next() {
		var se Section
		if err := rows.Scan(&se.ID, &se.Name, &se.Domain, &se.DisplayType, &se.ContentType,
			&se.AutoAdvance, &se.Shuffle, &se.IsBuiltin, &se.Position, &se.ItemCount); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, se)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// getSection returns one section plus its items. Built-in "Series" sections
// return the series list; all others return their assigned movies/clips.
func (s *Store) getSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var se Section
	err := s.pool.QueryRow(ctx, `SELECT id, name, domain, display_type, content_type, auto_advance, shuffle, is_builtin, position
		FROM sections WHERE id = $1`, id).
		Scan(&se.ID, &se.Name, &se.Domain, &se.DisplayType, &se.ContentType, &se.AutoAdvance, &se.Shuffle, &se.IsBuiltin, &se.Position)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "section not found")
		return
	}

	if se.ContentType == "series" {
		// The built-in Series section also shows untagged series (legacy / auto
		// detected); custom series sections show only series tagged to them.
		where := "WHERE section_id = $1"
		if se.IsBuiltin {
			where = "WHERE section_id = $1 OR section_id IS NULL"
		}
		rows, err := s.pool.Query(ctx,
			`SELECT id, title, description, poster_path, created_at FROM series `+where+` ORDER BY title`, id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		defer rows.Close()
		out := []Series{}
		for rows.Next() {
			var se2 Series
			if err := rows.Scan(&se2.ID, &se2.Title, &se2.Description, &se2.PosterPath, &se2.CreatedAt); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			out = append(out, se2)
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"section": se, "kind": "series", "items": out})
		return
	}

	// Music sections (other than video clips) hold audio tracks.
	if se.Domain == "music" && se.ContentType != "clips" {
		rows, err := s.pool.Query(ctx, trackSelect+`
			WHERE t.section_id = $1 AND t.deleted_at IS NULL
			ORDER BY al.title NULLS LAST, t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title`, id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		defer rows.Close()
		tracks, err := scanTracks(rows)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"section": se, "kind": "tracks", "items": tracks})
		return
	}

	rows, err := s.pool.Query(ctx, `SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
		FROM movies WHERE section_id = $1 AND deleted_at IS NULL ORDER BY title`, id)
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
	writeJSON(w, http.StatusOK, map[string]interface{}{"section": se, "kind": "movies", "items": movies})
}

// ── Admin: section CRUD ────────────────────────────────────────────

type sectionInput struct {
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	DisplayType string `json:"display_type"`
	ContentType string `json:"content_type"`
	AutoAdvance bool   `json:"auto_advance"`
	Shuffle     bool   `json:"shuffle"`
	Position    int    `json:"position"`
}

var validDisplay = map[string]bool{"grid": true, "list": true, "tiles": true, "table_preview": true}
var validContent = map[string]bool{"generic": true, "series": true, "clips": true}

func (in *sectionInput) normalize() {
	in.Name = strings.TrimSpace(in.Name)
	if in.Domain != "music" {
		in.Domain = "video"
	}
	if !validDisplay[in.DisplayType] {
		in.DisplayType = "grid"
	}
	if !validContent[in.ContentType] {
		in.ContentType = "generic"
	}
}

func (s *Store) adminCreateSection(w http.ResponseWriter, r *http.Request) {
	var in sectionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	in.normalize()
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name required")
		return
	}
	// Series-type sections are only meaningful for video.
	if in.ContentType == "series" {
		in.Domain = "video"
	}
	var id string
	err := s.pool.QueryRow(r.Context(), `
		INSERT INTO sections (name, domain, display_type, content_type, auto_advance, shuffle, position)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		in.Name, in.Domain, in.DisplayType, in.ContentType, in.AutoAdvance, in.Shuffle, in.Position).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Store) adminUpdateSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in sectionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	in.normalize()
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name required")
		return
	}
	// Built-in sections may be renamed/restyled but keep their content type.
	ct, err := s.pool.Exec(r.Context(), `
		UPDATE sections SET name=$1, display_type=$2,
			content_type = CASE WHEN is_builtin THEN content_type ELSE $3 END,
			auto_advance=$4, shuffle=$5, position=$6
		WHERE id=$7`,
		in.Name, in.DisplayType, in.ContentType, in.AutoAdvance, in.Shuffle, in.Position, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "section not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Store) adminDeleteSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var builtin bool
	if err := s.pool.QueryRow(r.Context(), `SELECT is_builtin FROM sections WHERE id=$1`, id).Scan(&builtin); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "section not found")
		return
	}
	if builtin {
		writeErr(w, http.StatusBadRequest, "builtin", "встроенный раздел нельзя удалить")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM sections WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Movies referencing it were cleared by ON DELETE SET NULL; nothing else to do.
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Admin: directory → section assignment ──────────────────────────

// adminGetSectionDir returns the section a directory is assigned to (if any).
func (s *Store) adminGetSectionDir(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	var sectionID *string
	_ = s.pool.QueryRow(r.Context(), `SELECT section_id FROM section_dirs WHERE path=$1`, path).Scan(&sectionID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": path, "section_id": sectionID})
}

// adminSetSectionDir assigns (or clears, when section_id is empty) the section
// for a directory, then recomputes every movie's cached section.
func (s *Store) adminSetSectionDir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		SectionID string `json:"section_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "path required")
		return
	}
	ctx := r.Context()
	if req.SectionID == "" {
		if _, err := s.pool.Exec(ctx, `DELETE FROM section_dirs WHERE path=$1`, req.Path); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	} else {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO section_dirs (path, section_id) VALUES ($1,$2)
			ON CONFLICT (path) DO UPDATE SET section_id = EXCLUDED.section_id`, req.Path, req.SectionID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	// Re-parse only the rows under this folder, in place (no rescan/ffprobe): a
	// video move recomputes containers/ordinals, audio gets retagged. Runs in the
	// background with progress on the scan status. Falls back to the table-wide
	// recompute if no reindexer is wired.
	if s.reindexer != nil {
		s.reindexer.ReassignPathAsync(ctx, req.Path)
	} else if err := s.applySectionDirs(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// applySectionDirs recomputes section_id for movies and tracks from the
// directory assignments, matching each row to its nearest assigned ancestor
// directory (longest path). This re-tags already-scanned files in place, so a
// directory can be moved into a section without a rescan.
func (s *Store) applySectionDirs(ctx context.Context) error {
	for _, tbl := range []string{"movies", "tracks"} {
		if _, err := s.pool.Exec(ctx, `
			UPDATE `+tbl+` x SET section_id = (
				SELECT sd.section_id FROM section_dirs sd
				WHERE x.path LIKE sd.path || '/%'
				ORDER BY length(sd.path) DESC
				LIMIT 1
			)`); err != nil {
			return err
		}
	}
	// Series resolve their section from their episodes' paths (series-type
	// sections only).
	if _, err := s.pool.Exec(ctx, `
		UPDATE series s SET section_id = (
			SELECT sd.section_id
			FROM episodes e
			JOIN seasons se ON se.id = e.season_id
			JOIN section_dirs sd ON e.path LIKE sd.path || '/%'
			JOIN sections sec ON sec.id = sd.section_id AND sec.content_type = 'series'
			WHERE se.series_id = s.id
			ORDER BY length(sd.path) DESC
			LIMIT 1
		)`); err != nil {
		return err
	}
	return nil
}

// adminListSectionDirs lists all directory assignments (for the admin UI).
func (s *Store) adminListSectionDirs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT path, section_id FROM section_dirs ORDER BY path`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type dir struct {
		Path      string `json:"path"`
		SectionID string `json:"section_id"`
	}
	out := []dir{}
	for rows.Next() {
		var d dir
		if err := rows.Scan(&d.Path, &d.SectionID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}
