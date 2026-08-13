package history

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/dok/madok-media/internal/auth"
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

// Routes registers history/resume endpoints (mounted behind RequireAuth).
func (s *Store) Routes(r chi.Router) {
	r.Post("/api/v1/events/listening/start", s.handleStart)
	r.Patch("/api/v1/events/listening/{id}", s.handleProgress)
	r.Patch("/api/v1/events/listening/{id}/complete", s.handleComplete)
	r.Get("/api/v1/users/me/resume/audio", s.handleGetAudioResume)
	r.Put("/api/v1/users/me/resume/audio", s.handlePutAudioResume)
	r.Get("/api/v1/users/me/resume/video/{type}/{id}", s.handleGetVideoResume)
	r.Put("/api/v1/users/me/resume/video/{type}/{id}", s.handlePutVideoResume)
	// navigator.sendBeacon (tab close / hide) can only issue POST — without
	// these aliases every beacon bounced with 405 and the final resume position
	// and event completion were silently lost.
	r.Post("/api/v1/events/listening/{id}/complete", s.handleComplete)
	r.Post("/api/v1/users/me/resume/audio", s.handlePutAudioResume)
	r.Post("/api/v1/users/me/resume/video/{type}/{id}", s.handlePutVideoResume)
	r.Delete("/api/v1/users/me/resume/video/{type}/{id}", s.handleDeleteVideoResume)
	r.Post("/api/v1/episodes/{id}/watched", s.handleWatched)
	r.Post("/api/v1/items/{id}/watched", s.handleWatchedItem)
	r.Get("/api/v1/users/me/history", s.handleHistory)
	r.Delete("/api/v1/users/me/history/tracks/{id}", s.handleHistoryDeleteTrack)
	r.Get("/api/v1/tracks/{id}/last-position", s.handleLastPosition)
}

func (s *Store) handleStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrackID     string `json:"track_id"`
		ContextType string `json:"context_type"`
		ContextID   string `json:"context_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TrackID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "track_id required")
		return
	}
	id, err := s.startEvent(r.Context(), uid(r), req.TrackID, req.ContextType, req.ContextID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"event_id": id})
}

// sanitizeSeconds clamps a client-supplied position/played value to a sane range
// so negative/NaN/absurd numbers can't corrupt history/stats or force a track
// "completed" by sending a huge value.
func sanitizeSeconds(v float64) float64 {
	const maxSeconds = 24 * 60 * 60
	if v != v || v < 0 { // NaN or negative
		return 0
	}
	if v > maxSeconds {
		return maxSeconds
	}
	return v
}

func (s *Store) handleProgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlayedSeconds float64 `json:"played_seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.progressEvent(r.Context(), uid(r), chi.URLParam(r, "id"), sanitizeSeconds(req.PlayedSeconds)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlayedSeconds float64 `json:"played_seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.completeEvent(r.Context(), uid(r), chi.URLParam(r, "id"), sanitizeSeconds(req.PlayedSeconds)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleGetAudioResume(w http.ResponseWriter, r *http.Request) {
	res, err := s.getResumeAudio(r.Context(), uid(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Store) handlePutAudioResume(w http.ResponseWriter, r *http.Request) {
	var req AudioResume
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if err := s.putResumeAudio(r.Context(), uid(r), req); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// validVideoMediaType matches the video_resume_positions CHECK constraint.
var validVideoMediaType = map[string]bool{"movie": true, "episode": true, "item": true}

func (s *Store) handleGetVideoResume(w http.ResponseWriter, r *http.Request) {
	if !validVideoMediaType[chi.URLParam(r, "type")] {
		writeErr(w, http.StatusBadRequest, "invalid_request", "unknown media type")
		return
	}
	pos, err := s.getResumeVideo(r.Context(), uid(r), chi.URLParam(r, "type"), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{"position_seconds": pos})
}

func (s *Store) handlePutVideoResume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PositionSeconds float64 `json:"position_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	if !validVideoMediaType[chi.URLParam(r, "type")] {
		writeErr(w, http.StatusBadRequest, "invalid_request", "unknown media type")
		return
	}
	if err := s.putResumeVideo(r.Context(), uid(r), chi.URLParam(r, "type"), chi.URLParam(r, "id"), sanitizeSeconds(req.PositionSeconds)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteVideoResume removes an item (and, for series, the whole series)
// from «Продолжить просмотр».
func (s *Store) handleDeleteVideoResume(w http.ResponseWriter, r *http.Request) {
	if !validVideoMediaType[chi.URLParam(r, "type")] {
		writeErr(w, http.StatusBadRequest, "invalid_request", "unknown media type")
		return
	}
	if err := s.deleteResumeVideo(r.Context(), uid(r), chi.URLParam(r, "id")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleWatched(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PositionSeconds float64 `json:"position_seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.markWatched(r.Context(), uid(r), chi.URLParam(r, "id"), sanitizeSeconds(req.PositionSeconds)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "watched"})
}

// handleWatchedItem marks a unified video item watched (new model).
func (s *Store) handleWatchedItem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PositionSeconds float64 `json:"position_seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	_, err := s.pool.Exec(r.Context(), `
		INSERT INTO watched_items (user_id, item_id, position_seconds, watched_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (user_id, item_id) DO UPDATE SET position_seconds = EXCLUDED.position_seconds, watched_at = now()`,
		uid(r), chi.URLParam(r, "id"), sanitizeSeconds(req.PositionSeconds))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "watched"})
}

// handleHistoryDeleteTrack erases ALL of the user's listening events for one
// track. An accidental background play would otherwise keep feeding the taste
// profile (wave affinities, top genres, most played) forever — deleting the
// events is the only way to un-teach it.
func (s *Store) handleHistoryDeleteTrack(w http.ResponseWriter, r *http.Request) {
	trackID := chi.URLParam(r, "id")
	ct, err := s.pool.Exec(r.Context(),
		`DELETE FROM listening_events WHERE user_id = $1 AND track_id = $2`, uid(r), trackID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "deleted", "events": ct.RowsAffected()})
}

func (s *Store) handleHistory(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 { // ?offset=-1 иначе → «OFFSET must not be negative» → 500
		offset = 0
	}
	out, err := s.listHistory(r.Context(), uid(r), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) handleLastPosition(w http.ResponseWriter, r *http.Request) {
	pos, err := s.lastPosition(r.Context(), uid(r), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{"position_seconds": pos})
}
