package catalog

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// RadioStation is a shared internet-radio stream.
type RadioStation struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	StreamURL string    `json:"stream_url"`
	CreatedAt time.Time `json:"created_at"`
}

// listRadio returns the shared station list (available to every user).
func (s *Store) listRadio(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(),
		`SELECT id, name, stream_url, created_at FROM radio_stations ORDER BY created_at`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []RadioStation{}
	for rows.Next() {
		var st RadioStation
		if err := rows.Scan(&st.ID, &st.Name, &st.StreamURL, &st.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, st)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// addRadio lets any authenticated user add a station to the shared list.
func (s *Store) addRadio(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		StreamURL string `json:"stream_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.StreamURL = strings.TrimSpace(req.StreamURL)
	if req.Name == "" || req.StreamURL == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name and stream_url required")
		return
	}
	if !strings.HasPrefix(req.StreamURL, "http://") && !strings.HasPrefix(req.StreamURL, "https://") {
		writeErr(w, http.StatusBadRequest, "invalid_request", "stream_url must be http(s)")
		return
	}
	var st RadioStation
	err := s.pool.QueryRow(r.Context(), `
		INSERT INTO radio_stations (name, stream_url, added_by) VALUES ($1, $2, $3)
		ON CONFLICT (stream_url) DO UPDATE SET name = EXCLUDED.name
		RETURNING id, name, stream_url, created_at`,
		req.Name, req.StreamURL, userID(r)).
		Scan(&st.ID, &st.Name, &st.StreamURL, &st.CreatedAt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// adminDeleteRadio removes a station (admin only).
func (s *Store) adminDeleteRadio(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM radio_stations WHERE id = $1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
