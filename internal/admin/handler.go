package admin

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code, "message": msg}})
}

// Routes registers admin endpoints (mounted behind RequireAuth + RequireAdmin).
func (s *Store) Routes(r chi.Router) {
	r.Get("/api/v1/admin/dashboard", s.handleDashboard)
	r.Get("/api/v1/admin/failed-files", s.handleFailed)
	r.Post("/api/v1/admin/failed-files/{id}/retry", s.handleRetry)
	r.Post("/api/v1/admin/failed-files/{id}/ignore", s.handleIgnore)
	r.Get("/api/v1/admin/unidentified", s.handleUnidentified)
	r.Patch("/api/v1/admin/tracks/{id}", s.handlePatchTrack)
	r.Get("/api/v1/admin/backups", s.handleBackups)
	r.Post("/api/v1/admin/backups", s.handleBackupUpload)
	r.Post("/api/v1/admin/backups/create", s.handleBackupCreate)
	r.Get("/api/v1/admin/backups/{name}/download", s.handleBackupDownload)
}

func (s *Store) handleDashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.dashboard(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Store) handleFailed(w http.ResponseWriter, r *http.Request) {
	out, err := s.listFailed(r.Context(), r.URL.Query().Get("all") == "true")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) handleRetry(w http.ResponseWriter, r *http.Request) {
	if err := s.retryFailed(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

func (s *Store) handleIgnore(w http.ResponseWriter, r *http.Request) {
	if err := s.ignoreFailed(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
}

func (s *Store) handleUnidentified(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	out, total, err := s.listUnidentified(r.Context(), limit, offset, r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out, "total": total})
}

func (s *Store) handlePatchTrack(w http.ResponseWriter, r *http.Request) {
	var e TrackEdit
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if err := s.patchTrack(r.Context(), chi.URLParam(r, "id"), e); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}
