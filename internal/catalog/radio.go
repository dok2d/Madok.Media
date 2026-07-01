package catalog

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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
// metadata (Icy-MetaData: 1) and parses StreamTitle. It dials a pinned, public
// IP itself (SSRF-safe, see safeDial), tolerates SHOUTcast's non-HTTP "ICY 200
// OK" status line which net/http cannot parse, follows a few redirects, and
// reads several metadata blocks (the first is often empty — the title arrives a
// block or two later).
func fetchICYTitle(ctx context.Context, streamURL string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for redirects := 0; redirects < 3; redirects++ {
		u, err := url.Parse(streamURL)
		if err != nil {
			return "", err
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("unsupported scheme")
		}
		conn, err := safeDial(ctx, u)
		if err != nil {
			return "", err
		}
		title, location, err := readICYStream(ctx, conn, u)
		conn.Close()
		if err != nil {
			return "", err
		}
		if location != "" { // redirect → re-validate the new target on next loop
			ref, perr := url.Parse(location)
			if perr != nil {
				return "", perr
			}
			streamURL = u.ResolveReference(ref).String()
			continue
		}
		return title, nil
	}
	return "", fmt.Errorf("too many redirects")
}

// readICYStream issues the HTTP/1.0 request on an already-dialed conn, rewrites a
// leading "ICY" status line to "HTTP/1.0" so net/http can parse it, and returns
// the StreamTitle (or a redirect Location).
func readICYStream(ctx context.Context, conn net.Conn, u *url.URL) (title, location string, err error) {
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err = fmt.Fprintf(conn,
		"GET %s HTTP/1.0\r\nHost: %s\r\nUser-Agent: Madok/1.0\r\nAccept: */*\r\nIcy-MetaData: 1\r\nConnection: close\r\n\r\n",
		u.RequestURI(), u.Host); err != nil {
		return "", "", err
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(statusLine, "ICY ") {
		statusLine = "HTTP/1.0 " + statusLine[len("ICY "):]
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.MultiReader(strings.NewReader(statusLine), br)), nil)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", resp.Header.Get("Location"), nil
	}
	metaint, err := strconv.Atoi(resp.Header.Get("icy-metaint"))
	if err != nil || metaint <= 0 || metaint > 1<<20 {
		return "", "", fmt.Errorf("no icy-metaint")
	}
	// Read a few intervals until a non-empty StreamTitle shows up.
	for block := 0; block < 4; block++ {
		if _, err := io.CopyN(io.Discard, resp.Body, int64(metaint)); err != nil {
			return "", "", err
		}
		lenByte := make([]byte, 1)
		if _, err := io.ReadFull(resp.Body, lenByte); err != nil {
			return "", "", err
		}
		mlen := int(lenByte[0]) * 16
		if mlen == 0 {
			continue // no metadata this interval
		}
		meta := make([]byte, mlen)
		if _, err := io.ReadFull(resp.Body, meta); err != nil {
			return "", "", err
		}
		if t := parseStreamTitle(string(meta)); t != "" {
			return t, "", nil
		}
	}
	return "", "", nil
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

// adminEditRadio updates a station's name and/or stream URL (admin only).
func (s *Store) adminEditRadio(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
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
		UPDATE radio_stations SET name = $2, stream_url = $3 WHERE id = $1
		RETURNING id, name, stream_url, created_at`, id, req.Name, req.StreamURL).
		Scan(&st.ID, &st.Name, &st.StreamURL, &st.CreatedAt)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "station not found")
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
