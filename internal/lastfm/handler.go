package lastfm

import (
	"encoding/json"
	"net/http"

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

// Routes registers Last.fm endpoints (mounted behind RequireAuth).
func (s *Service) Routes(r chi.Router) {
	r.Post("/api/v1/users/me/lastfm/auth-url", s.handleAuthURL)
	r.Post("/api/v1/users/me/lastfm/session", s.handleSession)
	r.Delete("/api/v1/users/me/lastfm/session", s.handleDisconnect)
	r.Get("/api/v1/users/me/lastfm/status", s.handleStatus)
}

func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"enabled":   s.Enabled(),
		"connected": s.Enabled() && s.Connected(r.Context(), uid(r)),
	})
}

func (s *Service) handleAuthURL(w http.ResponseWriter, r *http.Request) {
	if !s.Enabled() {
		writeErr(w, http.StatusServiceUnavailable, "lastfm_disabled", "Last.fm is not configured")
		return
	}
	scheme := "https"
	if r.Header.Get("X-Forwarded-Proto") == "http" || r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "" {
		scheme = "http"
	}
	// Last.fm appends &token=… to the callback, keeping its own query: the
	// state rides along and is verified when the SPA posts the token back.
	state := s.newAuthState(uid(r))
	callback := scheme + "://" + r.Host + "/?lfm_state=" + state
	writeJSON(w, http.StatusOK, map[string]string{"url": s.client.AuthURL(callback)})
}

func (s *Service) handleSession(w http.ResponseWriter, r *http.Request) {
	if !s.Enabled() {
		writeErr(w, http.StatusServiceUnavailable, "lastfm_disabled", "Last.fm is not configured")
		return
	}
	var req struct {
		Token string `json:"token"`
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "token required")
		return
	}
	if !s.consumeAuthState(uid(r), req.State) {
		writeErr(w, http.StatusForbidden, "state_mismatch", "Last.fm authorization was not started from this account; retry the connect button")
		return
	}
	sk, err := s.client.GetSession(r.Context(), req.Token)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "lastfm_error", err.Error())
		return
	}
	if err := s.saveToken(r.Context(), uid(r), sk); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "connected"})
}

func (s *Service) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.clearToken(r.Context(), uid(r)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}
