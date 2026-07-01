package streaming

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

var (
	segmentName = regexp.MustCompile(`^seg\d+\.ts$`)
	variantName = regexp.MustCompile(`^a-?\d+-t\d+$`)
	segmentRef  = regexp.MustCompile(`seg\d+\.ts`)
)

type hlsSession struct {
	id         string // media id (one media id can have several variants)
	dir        string
	cancel     context.CancelFunc
	done       chan struct{} // closed once the ffmpeg process has exited
	lastAccess time.Time
}

// hlsFFmpeg starts the HLS packager for srcPath into dir, mapping the chosen
// audio stream (audio<0 → ffmpeg's default selection) and seeking to start sec.
// baseURL prefixes segment references in the playlist (the variant subpath).
func hlsFFmpeg(ctx context.Context, srcPath, dir, baseURL string, audio, start int) *exec.Cmd {
	args := []string{"-y"}
	if start > 0 {
		args = append(args, "-ss", strconv.Itoa(start))
	}
	args = append(args, "-i", srcPath)
	if audio >= 0 {
		args = append(args, "-map", "0:v:0", "-map", fmt.Sprintf("0:%d", audio))
	}
	args = append(args,
		"-c:v", "copy", "-c:a", "aac",
		"-f", "hls", "-hls_time", "6", "-hls_list_size", "0",
		// EVENT: players expose the whole packaged window as seekable (rewind
		// without a re-package) and ffmpeg closes it with ENDLIST → clean VOD.
		"-hls_playlist_type", "event",
		"-hls_flags", "independent_segments",
		"-hls_base_url", baseURL,
		"-hls_segment_filename", filepath.Join(dir, "seg%d.ts"),
		filepath.Join(dir, "index.m3u8"))
	return exec.CommandContext(ctx, "ffmpeg", args...)
}

// HLSManager runs one ffmpeg HLS packager per media id on tmpfs and garbage
// collects idle session directories.
type HLSManager struct {
	baseDir string
	log     *slog.Logger
	idle    time.Duration

	mu       sync.Mutex
	sessions map[string]*hlsSession
}

func NewHLSManager(baseDir string, log *slog.Logger, idle time.Duration) *HLSManager {
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	return &HLSManager{baseDir: baseDir, log: log, idle: idle, sessions: make(map[string]*hlsSession)}
}

// hlsVariant names the (audio, start) packaging of a media id; each variant is
// its own session with its own directory and ffmpeg.
func hlsVariant(audio, start int) string {
	return fmt.Sprintf("a%d-t%d", audio, start)
}

// maxVariantsPerID bounds abandoned seek leftovers: every seek/audio-switch
// creates a new variant, and an active viewer touches its variant on every
// segment request, so evicting the least-recently-used one only drops streams
// nobody is pulling anymore.
const maxVariantsPerID = 4

// ensure starts (once) the HLS packaging for the (id, audio, start) variant and
// waits for the playlist. Sessions are keyed per VARIANT, not per media id:
// concurrent viewers (or tabs) with different positions/audio tracks no longer
// clobber each other's segments by restarting one shared packager in place.
func (m *HLSManager) ensure(id, srcPath string, audio, start int) (string, error) {
	variant := hlsVariant(audio, start)
	key := id + "/" + variant
	m.mu.Lock()
	if sess, ok := m.sessions[key]; ok {
		sess.lastAccess = time.Now()
		dir, done := sess.dir, sess.done
		m.mu.Unlock()
		return dir, m.waitForPlaylist(dir, done)
	}

	m.evictVariantsLocked(id)

	dir := filepath.Join(m.baseDir, id, variant)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.mu.Unlock()
		return "", fmt.Errorf("create hls dir: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hlsFFmpeg(ctx, srcPath, dir, variant+"/", audio, start)
	if err := cmd.Start(); err != nil {
		cancel()
		m.mu.Unlock()
		return "", fmt.Errorf("start ffmpeg hls: %w", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	m.sessions[key] = &hlsSession{id: id, dir: dir, cancel: cancel, done: done, lastAccess: time.Now()}
	m.mu.Unlock()

	return dir, m.waitForPlaylist(dir, done)
}

// evictVariantsLocked drops the least-recently-used variants of id down to the
// cap before a new one is added. Caller holds m.mu.
func (m *HLSManager) evictVariantsLocked(id string) {
	var own []string
	for key, sess := range m.sessions {
		if sess.id == id {
			own = append(own, key)
		}
	}
	for len(own) >= maxVariantsPerID {
		oldest := ""
		for _, key := range own {
			if oldest == "" || m.sessions[key].lastAccess.Before(m.sessions[oldest].lastAccess) {
				oldest = key
			}
		}
		sess := m.sessions[oldest]
		delete(m.sessions, oldest)
		for i, k := range own {
			if k == oldest {
				own = append(own[:i], own[i+1:]...)
				break
			}
		}
		go stopSession(sess)
	}
}

// stopSession kills the packager, waits for it to actually exit (bounded) and
// only then removes the directory — otherwise a dying ffmpeg can re-create
// files after RemoveAll.
func stopSession(sess *hlsSession) {
	sess.cancel()
	select {
	case <-sess.done:
	case <-time.After(3 * time.Second):
	}
	_ = os.RemoveAll(sess.dir)
	_ = os.Remove(filepath.Dir(sess.dir)) // drop the parent id dir if now empty
}

// waitForPlaylist blocks until index.m3u8 references at least one segment.
// If the packager process dies first (unsupported codec for -c:v copy, broken
// source), it fails immediately instead of burning the whole 15s deadline.
func (m *HLSManager) waitForPlaylist(dir string, done <-chan struct{}) error {
	playlist := filepath.Join(dir, "index.m3u8")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(playlist); err == nil && hasSegment(data) {
			return nil
		}
		select {
		case <-done:
			// One last look — ffmpeg may have finished a very short file cleanly.
			if data, err := os.ReadFile(playlist); err == nil && hasSegment(data) {
				return nil
			}
			return fmt.Errorf("hls packager exited before producing a playlist (unsupported codec?)")
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("hls playlist not ready in time")
}

func hasSegment(playlist []byte) bool {
	return segmentRef.Match(playlist) // compiled once — this polls every 150ms
}

// Count returns the number of active HLS sessions.
func (m *HLSManager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// shutdown cancels all sessions and removes their directories.
func (m *HLSManager) shutdown() {
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = make(map[string]*hlsSession)
	m.mu.Unlock()
	for _, sess := range sessions {
		sess.cancel()
		_ = os.RemoveAll(sess.dir)
	}
}

func (m *HLSManager) touch(key string) {
	m.mu.Lock()
	if sess, ok := m.sessions[key]; ok {
		sess.lastAccess = time.Now()
	}
	m.mu.Unlock()
}

// remove drops every variant session of the given media id.
func (m *HLSManager) remove(id string) {
	var stale []*hlsSession
	m.mu.Lock()
	for key, sess := range m.sessions {
		if sess.id == id {
			stale = append(stale, sess)
			delete(m.sessions, key)
		}
	}
	m.mu.Unlock()
	for _, sess := range stale {
		stopSession(sess)
	}
	_ = os.RemoveAll(filepath.Join(m.baseDir, id))
}

// gcLoop removes session directories idle longer than the timeout.
func (m *HLSManager) gcLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.collect()
		}
	}
}

func (m *HLSManager) collect() {
	now := time.Now()
	var stale []*hlsSession
	m.mu.Lock()
	for key, sess := range m.sessions {
		if now.Sub(sess.lastAccess) > m.idle {
			stale = append(stale, sess)
			delete(m.sessions, key)
		}
	}
	m.mu.Unlock()
	for _, sess := range stale {
		stopSession(sess)
		m.log.Info("hls session garbage-collected", "dir", sess.dir)
	}
}

// ── Handlers ───────────────────────────────────────────────────────

func (s *Store) hlsIndex(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	path, _, err := s.videoPath(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	audio := atoiDefault(r.URL.Query().Get("a"), -1)
	start := atoiDefault(r.URL.Query().Get("t"), 0)
	dir, err := s.hls.ensure(id, path, audio, start)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hls_error", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(dir, "index.m3u8"))
}

func (s *Store) hlsSegment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	seg := chi.URLParam(r, "segment")
	variant := chi.URLParam(r, "variant")
	if !segmentName.MatchString(seg) || !variantName.MatchString(variant) {
		writeErr(w, http.StatusBadRequest, "bad_segment", "invalid segment name")
		return
	}
	s.hls.touch(id + "/" + variant)
	w.Header().Set("Content-Type", "video/mp2t")
	// A produced segment never changes within its variant — cacheable, so
	// backward seeks replay from the browser cache instead of re-downloading.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, filepath.Join(s.hls.baseDir, id, variant, seg))
}

func (s *Store) hlsDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	s.hls.remove(id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
