package playlists

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dok/madok-media/internal/auth"
	"github.com/dok/madok-media/internal/download"
	"github.com/dok/madok-media/internal/playlists/smart"
	"github.com/go-chi/chi/v5"
)

func uid(r *http.Request) string {
	id, _ := auth.UserFromContext(r.Context())
	return id
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code, "message": msg}})
}

// Routes registers playlist endpoints (mounted behind RequireAuth).
func (s *Store) Routes(r chi.Router) {
	r.Get("/api/v1/playlists", s.handleList)
	r.Post("/api/v1/playlists", s.handleCreate)
	r.Post("/api/v1/playlists/import", s.handleImport)
	r.Post("/api/v1/playlists/preview", s.handlePreviewRules)
	r.Post("/api/v1/playlists/{id}/preview", s.handlePreview)
	r.Post("/api/v1/playlists/{id}/freeze", s.handleFreeze)
	r.Get("/api/v1/playlists/{id}", s.handleGet)
	r.Patch("/api/v1/playlists/{id}", s.handlePatch)
	r.Delete("/api/v1/playlists/{id}", s.handleDelete)
	r.Post("/api/v1/playlists/{id}/tracks", s.handleAddTracks)
	r.Delete("/api/v1/playlists/{id}/tracks/{track_id}", s.handleRemoveTrack)
	r.Put("/api/v1/playlists/{id}/tracks/order", s.handleReorder)
	r.Post("/api/v1/playlists/{id}/cover", s.handleCover)
	r.Post("/api/v1/playlists/{id}/like", s.handleLike)
	r.Delete("/api/v1/playlists/{id}/like", s.handleUnlike)
	r.Post("/api/v1/playlists/{id}/share", s.handleShare)
	r.Delete("/api/v1/playlists/{id}/share/{user_id}", s.handleUnshare)
	r.Get("/api/v1/playlists/{id}/export", s.handleExport)
	r.Post("/api/v1/playlists/{id}/copy", s.handleCopy)
	r.Get("/api/v1/playlists/{id}/download", s.handleDownload)
	r.Patch("/api/v1/users/me/playlist-order", s.handlePlaylistOrder)
}

func (s *Store) requireOwner(w http.ResponseWriter, r *http.Request, plID string) bool {
	owner, err := s.isOwner(r.Context(), plID, uid(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return false
	}
	if !owner {
		writeErr(w, http.StatusForbidden, "forbidden", "only the owner can modify this playlist")
		return false
	}
	return true
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (s *Store) handleList(w http.ResponseWriter, r *http.Request) {
	// ?has_track=<uuid> → mark playlists already containing the track (picker).
	hasTrack := r.URL.Query().Get("has_track")
	if !uuidRe.MatchString(hasTrack) {
		hasTrack = ""
	}
	out, err := s.list(r.Context(), uid(r), hasTrack)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string          `json:"name"`
		InitialTracks []string        `json:"initial_tracks"`
		IsSmart       bool            `json:"is_smart"`
		Rules         json.RawMessage `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	var id string
	var err error
	if req.IsSmart {
		if len(req.Rules) == 0 {
			writeErr(w, http.StatusBadRequest, "invalid_request", "smart playlist requires rules")
			return
		}
		id, err = s.createSmart(r.Context(), uid(r), req.Name, req.Rules)
	} else {
		id, err = s.create(r.Context(), uid(r), req.Name, req.InitialTracks)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (s *Store) handlePreviewRules(w http.ResponseWriter, r *http.Request) {
	var rs smart.RuleSet
	if err := json.NewDecoder(r.Body).Decode(&rs); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed rules")
		return
	}
	limit := 20
	rs.Limit = &limit
	tracks, err := s.evaluate(r.Context(), rs, uid(r))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_rules", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"tracks": tracks})
}

func (s *Store) handlePreview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if ok, _ := s.canView(r.Context(), id, uid(r)); !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	rs, err := s.smartRules(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not a smart playlist")
		return
	}
	tracks, err := s.evaluate(r.Context(), rs, uid(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "eval_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"tracks": tracks})
}

func (s *Store) handleFreeze(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	if err := s.freeze(r.Context(), id, uid(r)); err != nil {
		writeErr(w, http.StatusInternalServerError, "freeze_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "frozen"})
}

func (s *Store) handleGet(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ok, err := s.canView(r.Context(), id, uid(r))
	if err != nil || !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	pl, err := s.get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	var tracks []PlaylistTrack
	if pl.IsSmart {
		// Smart playlists are recomputed on every open. Ошибку чтения правил
		// НЕ глотаем: раньше при битых rules отдавался 200 с tracks:null
		// («пустой плейлист» вместо честной ошибки).
		rs, rerr := s.smartRules(r.Context(), id)
		if rerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", rerr.Error())
			return
		}
		tracks, err = s.evaluate(r.Context(), rs, uid(r))
	} else {
		tracks, err = s.tracks(r.Context(), id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.markFavorites(r.Context(), uid(r), tracks)
	s.enqueueMissingGain(tracks)
	editable, _ := s.isOwner(r.Context(), id, uid(r))
	var liked bool
	_ = s.pool.QueryRow(r.Context(),
		`SELECT EXISTS (SELECT 1 FROM playlist_likes WHERE playlist_id=$1 AND user_id=$2)`,
		id, uid(r)).Scan(&liked)
	writeJSON(w, http.StatusOK, map[string]interface{}{"playlist": pl, "tracks": tracks, "editable": editable, "liked": liked})
}

// handleLike/-Unlike: лайк доступен всем, кто видит плейлист (свой или
// расшаренный); лайкнутые треки подмешиваются во вкусовые подсчёты.
func (s *Store) handleLike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if ok, err := s.canView(r.Context(), id, uid(r)); err != nil || !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO playlist_likes (user_id, playlist_id)
		VALUES ($1, $2) ON CONFLICT DO NOTHING`, uid(r), id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleUnlike(w http.ResponseWriter, r *http.Request) {
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM playlist_likes WHERE user_id=$1 AND playlist_id=$2`,
		uid(r), chi.URLParam(r, "id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handlePatch(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	var req struct {
		Name     *string         `json:"name"`
		TrackIDs []string        `json:"track_ids"`
		Rules    json.RawMessage `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if req.Name != nil {
		if err := s.rename(r.Context(), id, *req.Name); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	if len(req.Rules) > 0 {
		if err := s.updateSmartRules(r.Context(), id, req.Rules); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_rules", err.Error())
			return
		}
	}
	if req.TrackIDs != nil {
		if err := s.reorder(r.Context(), id, req.TrackIDs); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleCopy clones a viewable playlist (e.g. one shared by another user) into
// the current user's library.
func (s *Store) handleCopy(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	if ok, _ := s.canView(ctx, id, uid(r)); !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	pl, err := s.get(ctx, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	name := pl.Name + " (копия)"

	var newID string
	if pl.IsSmart {
		rs, rerr := s.smartRules(ctx, id)
		if rerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", rerr.Error())
			return
		}
		raw, _ := json.Marshal(rs)
		newID, err = s.createSmart(ctx, uid(r), name, raw)
	} else {
		tracks, terr := s.tracks(ctx, id)
		if terr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", terr.Error())
			return
		}
		ids := make([]string, 0, len(tracks))
		for _, t := range tracks {
			ids = append(ids, t.ID)
		}
		newID, err = s.create(ctx, uid(r), name, ids)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": newID})
}

// handleDownload zips every track file of a viewable playlist (regular or smart).
func (s *Store) handleDownload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	if ok, _ := s.canView(ctx, id, uid(r)); !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	pl, err := s.get(ctx, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	var tracks []PlaylistTrack
	if pl.IsSmart {
		rs, rerr := s.smartRules(ctx, id)
		if rerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", rerr.Error())
			return
		}
		tracks, err = s.evaluate(ctx, rs, uid(r))
	} else {
		tracks, err = s.tracks(ctx, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	ids := make([]string, 0, len(tracks))
	for _, t := range tracks {
		ids = append(ids, t.ID)
	}
	paths := map[string]string{}
	if len(ids) > 0 {
		rows, qerr := s.pool.Query(ctx,
			`SELECT id, path FROM tracks WHERE id = ANY($1) AND deleted_at IS NULL`, ids)
		if qerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", qerr.Error())
			return
		}
		for rows.Next() {
			var tid, p string
			if err := rows.Scan(&tid, &p); err != nil {
				rows.Close()
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			paths[tid] = p
		}
		rows.Close()
	}

	var files []download.File
	for _, t := range tracks { // preserve playlist order
		if p, ok := paths[t.ID]; ok {
			files = append(files, download.File{Path: filepath.FromSlash(p)})
		}
	}
	name := pl.Name
	if name == "" {
		name = "playlist"
	}
	download.ServeZip(w, r, name+".zip", files)
}

func (s *Store) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	if err := s.del(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Store) handleAddTracks(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	var req struct {
		TrackID  string   `json:"track_id"`
		TrackIDs []string `json:"track_ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ids := req.TrackIDs
	if req.TrackID != "" {
		ids = append(ids, req.TrackID)
	}
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid_request", "no track ids")
		return
	}
	if err := s.addTracks(r.Context(), id, ids); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "added"})
}

func (s *Store) handleRemoveTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	if err := s.removeTrack(r.Context(), id, chi.URLParam(r, "track_id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

func (s *Store) handleReorder(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	var req struct {
		TrackIDs []string `json:"track_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if err := s.reorder(r.Context(), id, req.TrackIDs); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reordered"})
}

func (s *Store) handleCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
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
	coverID := "playlist-" + id
	if err := s.covers.Generate(coverID, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	if err := s.setCover(r.Context(), id, coverID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"cover_path": coverID})
}

func (s *Store) handleShare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	var req struct {
		UserIDs []string `json:"user_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if err := s.share(r.Context(), id, req.UserIDs); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "shared"})
}

func (s *Store) handleUnshare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !s.requireOwner(w, r, id) {
		return
	}
	if err := s.unshare(r.Context(), id, chi.URLParam(r, "user_id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "unshared"})
}

func (s *Store) handleImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		Content string `json:"content"`
		Format  string `json:"format"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name and content required")
		return
	}
	if req.Format != "m3u" {
		req.Format = "txt"
	}
	lines := ParseImport(req.Content, req.Format)
	var matchedIDs []string
	var unmatched []string
	for _, l := range lines {
		if id := s.matchLine(r.Context(), l); id != "" {
			matchedIDs = append(matchedIDs, id)
		} else {
			unmatched = append(unmatched, l.Raw)
		}
	}
	plID, err := s.create(r.Context(), uid(r), req.Name, matchedIDs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"playlist_id": plID,
		"matched":     len(matchedIDs),
		"unmatched":   unmatched,
	})
}

func (s *Store) handleExport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ok, err := s.canView(r.Context(), id, uid(r))
	if err != nil || !ok {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	pl, err := s.get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	var text string
	if pl.IsSmart {
		// Smart playlists have no playlist_tracks rows — evaluate the rules, like
		// handleDownload/handleGet do, else the export is always empty.
		rs, rerr := s.smartRules(r.Context(), id)
		if rerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", rerr.Error())
			return
		}
		tracks, eerr := s.evaluate(r.Context(), rs, uid(r))
		if eerr != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", eerr.Error())
			return
		}
		var b strings.Builder
		for _, t := range tracks {
			if t.ArtistName != nil && *t.ArtistName != "" {
				fmt.Fprintf(&b, "%s - %s\n", *t.ArtistName, t.Title)
			} else {
				fmt.Fprintf(&b, "%s\n", t.Title)
			}
		}
		text = b.String()
	} else {
		text, err = s.exportText(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", pl.Name+".txt"))
	_, _ = w.Write([]byte(text))
}

func (s *Store) handlePlaylistOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if err := s.setPlaylistOrder(r.Context(), uid(r), req.IDs); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
