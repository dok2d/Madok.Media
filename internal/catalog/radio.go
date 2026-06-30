package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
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

// radioNowPlaying reads the live ICY "StreamTitle" (usually "Artist - Track")
// from a station's stream and returns it. Looked up by station id (not an
// arbitrary URL) to avoid turning the server into an SSRF proxy. Soft-fails to
// an empty string — many streams carry no metadata, and it must never block the
// UI.
func (s *Store) radioNowPlaying(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var streamURL string
	if err := s.pool.QueryRow(r.Context(),
		`SELECT stream_url FROM radio_stations WHERE id = $1`, id).Scan(&streamURL); err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "station not found")
		return
	}
	title, _ := fetchICYTitle(r.Context(), streamURL)
	writeJSON(w, http.StatusOK, map[string]string{"now_playing": title})
}

// fetchICYTitle connects to an Icecast/SHOUTcast stream, asks for inline
// metadata (Icy-MetaData: 1), skips one audio chunk to the first metadata block
// and parses StreamTitle out of it.
func fetchICYTitle(ctx context.Context, streamURL string) (string, error) {
	if !strings.HasPrefix(streamURL, "http://") && !strings.HasPrefix(streamURL, "https://") {
		return "", fmt.Errorf("unsupported scheme")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Icy-MetaData", "1")
	req.Header.Set("User-Agent", "Madok/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	metaint, err := strconv.Atoi(resp.Header.Get("icy-metaint"))
	if err != nil || metaint <= 0 || metaint > 1<<20 {
		return "", fmt.Errorf("no icy-metaint")
	}
	// Skip one audio chunk to reach the metadata block.
	if _, err := io.CopyN(io.Discard, resp.Body, int64(metaint)); err != nil {
		return "", err
	}
	lenByte := make([]byte, 1)
	if _, err := io.ReadFull(resp.Body, lenByte); err != nil {
		return "", err
	}
	mlen := int(lenByte[0]) * 16
	if mlen == 0 {
		return "", nil // no metadata this round
	}
	meta := make([]byte, mlen)
	if _, err := io.ReadFull(resp.Body, meta); err != nil {
		return "", err
	}
	return parseStreamTitle(string(meta)), nil
}

// parseStreamTitle extracts the value of StreamTitle='...' from an ICY metadata
// block, e.g. "StreamTitle='Daft Punk - Around the World';StreamUrl='...';".
func parseStreamTitle(meta string) string {
	const key = "StreamTitle='"
	i := strings.Index(meta, key)
	if i < 0 {
		return ""
	}
	rest := meta[i+len(key):]
	end := strings.Index(rest, "';")
	if end < 0 {
		end = strings.IndexByte(rest, 0) // fall back to NUL padding
		if end < 0 {
			end = len(rest)
		}
	}
	return strings.TrimRight(strings.TrimSpace(rest[:end]), "\x00")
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
