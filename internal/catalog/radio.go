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
	"os/exec"
	"sync"
)

// RadioStation is a shared internet-radio stream.
type RadioStation struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	StreamURL string    `json:"stream_url"`
	CreatedAt time.Time `json:"created_at"`
	Favorite  bool      `json:"favorite"`
}

// listRadio returns the shared station list; the caller's favorites first.
func (s *Store) listRadio(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(),
		`SELECT rs.id, rs.name, rs.stream_url, rs.created_at,
		        (rf.station_id IS NOT NULL) AS favorite
		 FROM radio_stations rs
		 LEFT JOIN radio_favorites rf ON rf.station_id = rs.id AND rf.user_id = $1
		 ORDER BY favorite DESC, rs.created_at`, userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []RadioStation{}
	for rows.Next() {
		var st RadioStation
		if err := rows.Scan(&st.ID, &st.Name, &st.StreamURL, &st.CreatedAt, &st.Favorite); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, st)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// favoriteRadio / unfavoriteRadio toggle the caller's per-user star.
func (s *Store) favoriteRadio(w http.ResponseWriter, r *http.Request) {
	_, err := s.pool.Exec(r.Context(),
		`INSERT INTO radio_favorites (user_id, station_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		userID(r), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Store) unfavoriteRadio(w http.ResponseWriter, r *http.Request) {
	_, err := s.pool.Exec(r.Context(),
		`DELETE FROM radio_favorites WHERE user_id = $1 AND station_id = $2`,
		userID(r), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// addRadio adds a station to the shared list. Mounted under the ADMIN routes
// (AdminRoutes): the server later fetches the stream URL, so only an admin may
// register one.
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
	title, icyErr := fetchICYTitle(r.Context(), streamURL)
	if title == "" {
		// The raw ICY reader covers classic Icecast/SHOUTcast; ffprobe picks up
		// what it can't (chunked HTTP/1.1 quirks, AAC containers, HLS radio).
		title = ffprobeICYTitle(r.Context(), streamURL)
	}
	if title == "" && icyErr != nil {
		s.log.Debug("radio now-playing unavailable", "station", id, "error", icyErr)
	}
	// ICY carries only "Artist - Title"; album and artwork are enrichment: the
	// local library first (free + instant covers), then a cached Deezer lookup.
	info := s.enrichRadioTitle(r.Context(), title)
	writeJSON(w, http.StatusOK, info)
}

// ── ffprobe fallback ────────────────────────────────────────────────

// ffprobeNoMeta remembers stream URLs where ffprobe found nothing, so a
// metadata-less station doesn't spawn an ffprobe process on every 15s poll.
var ffprobeNoMeta = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

func ffprobeICYTitle(ctx context.Context, streamURL string) string {
	u, err := url.Parse(streamURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	// Same SSRF stance as the raw reader: only probe hosts that resolve to
	// public addresses. ffprobe does its own DNS/redirects, so this is a
	// best-effort pre-check; adding a station is admin-only (see addRadio), which
	// bounds the surface, and -protocol_whitelist below denies a redirect from
	// pivoting to file:/gopher:/data: even if it reaches an internal responder.
	if !resolvesPublic(ctx, u.Hostname()) {
		return ""
	}

	ffprobeNoMeta.Lock()
	if until, ok := ffprobeNoMeta.m[streamURL]; ok && time.Now().Before(until) {
		ffprobeNoMeta.Unlock()
		return ""
	}
	ffprobeNoMeta.Unlock()

	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pctx, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format",
		"-protocol_whitelist", "http,https,tcp,tls,crypto",
		"-icy", "1", "-user_agent", "Madok/1.0", streamURL).Output()
	title := ""
	if err == nil {
		var probe struct {
			Format struct {
				Tags map[string]string `json:"tags"`
			} `json:"format"`
		}
		if json.Unmarshal(out, &probe) == nil {
			for k, v := range probe.Format.Tags {
				if strings.EqualFold(k, "StreamTitle") && strings.TrimSpace(v) != "" {
					title = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	if title == "" {
		ffprobeNoMeta.Lock()
		if len(ffprobeNoMeta.m) > 200 {
			ffprobeNoMeta.m = map[string]time.Time{}
		}
		ffprobeNoMeta.m[streamURL] = time.Now().Add(5 * time.Minute)
		ffprobeNoMeta.Unlock()
	}
	return title
}

// resolvesPublic reports whether every resolved address of host is public.
func resolvesPublic(ctx context.Context, host string) bool {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return false
		}
	}
	return true
}

// radioNowInfo is the enriched now-playing payload for one ICY StreamTitle.
type radioNowInfo struct {
	NowPlaying string `json:"now_playing"`
	Artist     string `json:"artist,omitempty"`
	Title      string `json:"title,omitempty"`
	Album      string `json:"album,omitempty"`
	CoverURL   string `json:"cover_url,omitempty"`
}

// radioMetaCache remembers enrichment per StreamTitle so each song hits the
// library/Deezer once, no matter how many listeners poll every 15 s.
var radioMetaCache = struct {
	sync.Mutex
	m map[string]radioNowInfo
}{m: map[string]radioNowInfo{}}

func (s *Store) enrichRadioTitle(ctx context.Context, streamTitle string) radioNowInfo {
	info := radioNowInfo{NowPlaying: streamTitle}
	parts := strings.SplitN(streamTitle, " - ", 2)
	if len(parts) != 2 {
		return info
	}
	info.Artist = strings.TrimSpace(parts[0])
	info.Title = strings.TrimSpace(parts[1])
	if info.Artist == "" || info.Title == "" {
		return info
	}

	radioMetaCache.Lock()
	if cached, ok := radioMetaCache.m[streamTitle]; ok {
		radioMetaCache.Unlock()
		return cached
	}
	radioMetaCache.Unlock()

	// 1) Local library: exact case-insensitive artist+title match.
	var album *string
	var albumID *string
	err := s.pool.QueryRow(ctx, `
		SELECT al.title, t.album_id
		FROM tracks t
		JOIN artists ar ON ar.id = t.artist_id
		LEFT JOIN albums al ON al.id = t.album_id
		WHERE lower(ar.name) = lower($1) AND lower(t.title) = lower($2)
		  AND t.deleted_at IS NULL
		LIMIT 1`, info.Artist, info.Title).Scan(&album, &albumID)
	if err == nil {
		if album != nil {
			info.Album = *album
		}
		if albumID != nil {
			info.CoverURL = "/api/v1/covers/" + *albumID + "?size=512"
		}
	} else {
		// 2) Deezer track search (keyless), best-effort with a short timeout.
		if a, c, derr := deezerTrackLookup(ctx, info.Artist, info.Title); derr == nil {
			info.Album = a
			info.CoverURL = c
		}
		// 3) iTunes Search (keyless) — покрывает synthwave/инди лучше Deezer,
		// когда у того обложки нет.
		if info.CoverURL == "" {
			if a, c, ierr := itunesTrackLookup(ctx, info.Artist, info.Title); ierr == nil && c != "" {
				if info.Album == "" {
					info.Album = a
				}
				info.CoverURL = c
			}
		}
	}

	radioMetaCache.Lock()
	if len(radioMetaCache.m) > 500 { // crude cap; radio titles churn slowly
		radioMetaCache.m = map[string]radioNowInfo{}
	}
	radioMetaCache.m[streamTitle] = info
	radioMetaCache.Unlock()
	return info
}

// deezerTrackLookup resolves album title + cover for an (artist, title) pair.
// Serialized + min-interval-throttled so radio polling can never contribute a
// meaningful load to the shared Deezer quota (artist images use it too).
var deezerRadioMu sync.Mutex
var deezerRadioLast time.Time

var (
	itunesRadioMu   sync.Mutex
	itunesRadioLast time.Time
)

// itunesTrackLookup: обложка + альбом из iTunes Search API (без ключа).
// Обложку берём 600×600 (artworkUrl100 → замена 100x100 на 600x600).
func itunesTrackLookup(ctx context.Context, artist, title string) (album, cover string, err error) {
	itunesRadioMu.Lock()
	defer itunesRadioMu.Unlock()
	if wait := 500*time.Millisecond - time.Since(itunesRadioLast); wait > 0 {
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(wait):
		}
	}
	itunesRadioLast = time.Now()

	q := url.QueryEscape(artist + " " + title)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://itunes.apple.com/search?media=music&entity=song&limit=1&term="+q, nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("itunes status %d", resp.StatusCode)
	}
	var body struct {
		Results []struct {
			CollectionName string `json:"collectionName"`
			ArtworkURL100  string `json:"artworkUrl100"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", "", err
	}
	if len(body.Results) == 0 || body.Results[0].ArtworkURL100 == "" {
		return "", "", nil
	}
	album = body.Results[0].CollectionName
	cover = strings.Replace(body.Results[0].ArtworkURL100, "100x100bb", "600x600bb", 1)
	return album, cover, nil
}

func deezerTrackLookup(ctx context.Context, artist, title string) (album, cover string, err error) {
	deezerRadioMu.Lock()
	defer deezerRadioMu.Unlock()
	if wait := 500*time.Millisecond - time.Since(deezerRadioLast); wait > 0 {
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(wait):
		}
	}
	deezerRadioLast = time.Now()

	q := url.QueryEscape(fmt.Sprintf(`artist:"%s" track:"%s"`, artist, title))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.deezer.com/search/track?limit=1&q="+q, nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("deezer status %d", resp.StatusCode)
	}
	var body struct {
		Data []struct {
			Album struct {
				Title    string `json:"title"`
				CoverXL  string `json:"cover_xl"`
				CoverBig string `json:"cover_big"`
			} `json:"album"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", "", err
	}
	if len(body.Data) == 0 {
		return "", "", nil
	}
	al := body.Data[0].Album
	cover = al.CoverXL
	if cover == "" {
		cover = al.CoverBig
	}
	return al.Title, cover, nil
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
	// Station URLs are often .m3u/.pls playlist files, not the stream itself —
	// unwrap one level to the first stream entry before reading ICY.
	if resolved, ok := unwrapPlaylistURL(ctx, streamURL); ok {
		streamURL = resolved
	}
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

// unwrapPlaylistURL fetches an .m3u/.m3u8/.pls URL (small text file) and
// returns the first stream URL inside it.
func unwrapPlaylistURL(ctx context.Context, streamURL string) (string, bool) {
	u, err := url.Parse(streamURL)
	if err != nil {
		return "", false
	}
	lower := strings.ToLower(u.Path)
	if !strings.HasSuffix(lower, ".m3u") && !strings.HasSuffix(lower, ".pls") {
		return "", false
	}
	conn, err := safeDial(ctx, u)
	if err != nil {
		return "", false
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := fmt.Fprintf(conn,
		"GET %s HTTP/1.0\r\nHost: %s\r\nUser-Agent: Madok/1.0\r\nConnection: close\r\n\r\n",
		u.RequestURI(), u.Host); err != nil {
		return "", false
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		// .pls: File1=http://…  |  .m3u: bare URL lines
		if eq := strings.Index(line, "="); eq >= 0 && strings.HasPrefix(strings.ToLower(line), "file") {
			line = line[eq+1:]
		}
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			return line, true
		}
	}
	return "", false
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
