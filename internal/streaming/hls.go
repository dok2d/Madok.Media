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

var segmentName = regexp.MustCompile(`^seg\d+\.ts$`)

type hlsSession struct {
	dir        string
	cancel     context.CancelFunc
	lastAccess time.Time
	audio      int // absolute audio stream index this session was packaged with (-1 = default)
	start      int // input seek offset in seconds the playlist begins at
}

// hlsFFmpeg starts the HLS packager for srcPath into dir, mapping the chosen
// audio stream (audio<0 → ffmpeg's default selection) and seeking to start sec.
func hlsFFmpeg(ctx context.Context, srcPath, dir string, audio, start int) *exec.Cmd {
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
		"-hls_flags", "independent_segments",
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

// ensure starts (once) the HLS packaging for id with the given audio stream and
// waits for the playlist. Switching audio restarts ffmpeg in the same dir.
func (m *HLSManager) ensure(id, srcPath string, audio, start int) (string, error) {
	m.mu.Lock()
	if sess, ok := m.sessions[id]; ok {
		sess.lastAccess = time.Now()
		dir := sess.dir
		if sess.audio == audio && sess.start == start {
			m.mu.Unlock()
			return dir, m.waitForPlaylist(dir)
		}
		// Audio track or start offset changed → restart the packager in place.
		sess.cancel()
		clearSegments(dir)
		ctx, cancel := context.WithCancel(context.Background())
		cmd := hlsFFmpeg(ctx, srcPath, dir, audio, start)
		if err := cmd.Start(); err != nil {
			cancel()
			m.mu.Unlock()
			return "", fmt.Errorf("restart ffmpeg hls: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		sess.cancel = cancel
		sess.audio = audio
		sess.start = start
		m.mu.Unlock()
		return dir, m.waitForPlaylist(dir)
	}

	dir := filepath.Join(m.baseDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.mu.Unlock()
		return "", fmt.Errorf("create hls dir: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hlsFFmpeg(ctx, srcPath, dir, audio, start)
	if err := cmd.Start(); err != nil {
		cancel()
		m.mu.Unlock()
		return "", fmt.Errorf("start ffmpeg hls: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	m.sessions[id] = &hlsSession{dir: dir, cancel: cancel, lastAccess: time.Now(), audio: audio, start: start}
	m.mu.Unlock()

	return dir, m.waitForPlaylist(dir)
}

// clearSegments removes the playlist and segments so waitForPlaylist blocks until
// the restarted packager produces fresh output.
func clearSegments(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if name == "index.m3u8" || segmentName.MatchString(name) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// waitForPlaylist blocks until index.m3u8 has at least one segment referenced.
func (m *HLSManager) waitForPlaylist(dir string) error {
	playlist := filepath.Join(dir, "index.m3u8")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(playlist); err == nil && hasSegment(data) {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("hls playlist not ready in time")
}

func hasSegment(playlist []byte) bool {
	return regexp.MustCompile(`seg\d+\.ts`).Match(playlist)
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

func (m *HLSManager) touch(id string) {
	m.mu.Lock()
	if sess, ok := m.sessions[id]; ok {
		sess.lastAccess = time.Now()
	}
	m.mu.Unlock()
}

func (m *HLSManager) remove(id string) {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if ok {
		sess.cancel()
		_ = os.RemoveAll(sess.dir)
	}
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
	for id, sess := range m.sessions {
		if now.Sub(sess.lastAccess) > m.idle {
			stale = append(stale, sess)
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	for _, sess := range stale {
		sess.cancel()
		_ = os.RemoveAll(sess.dir)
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
	if !segmentName.MatchString(seg) {
		writeErr(w, http.StatusBadRequest, "bad_segment", "invalid segment name")
		return
	}
	s.hls.touch(id)
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeFile(w, r, filepath.Join(s.hls.baseDir, id, seg))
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
