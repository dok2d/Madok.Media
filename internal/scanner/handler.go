package scanner

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

// Handler provides HTTP endpoints for scan management.
type Handler struct {
	engine *Engine
	log    *slog.Logger

	mu        sync.Mutex
	lastStart time.Time
	starts    int // starts within the current debounce window
}

const startDebounceWindow = 10 * time.Second
const startMaxPerWindow = 5

// NewHandler creates a new scanner HTTP handler.
func NewHandler(engine *Engine, log *slog.Logger) *Handler {
	return &Handler{engine: engine, log: log}
}

// Status returns the current scan state as JSON.
// GET /api/v1/admin/scan/status
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	status := h.engine.Status()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

// Start triggers a manual full scan in the background and returns 202 Accepted.
// POST /api/v1/admin/scan/start
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	if !h.allowStart() {
		writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "too many scan requests")
		h.log.Warn("scan start rate limited")
		return
	}

	if h.engine.IsRunning() {
		writeJSONError(w, http.StatusConflict, "scan_in_progress", "a scan is already running")
		return
	}

	// Optional ?type=audio|video|all and ?path=<subdir within a media root>.
	q := r.URL.Query()
	var kinds []string
	switch q.Get("type") {
	case "audio":
		kinds = []string{"audio"}
	case "video":
		kinds = []string{"video"}
	}
	path := q.Get("path")
	if path != "" && !h.engine.UnderAnyRoot(path) {
		writeJSONError(w, http.StatusBadRequest, "invalid_path", "path is outside the media roots")
		return
	}
	opts := ScanOpts{Incremental: false, Kinds: kinds, Path: path}

	// Run detached from the request context so the 60s HTTP timeout can't abort it.
	go func() {
		if err := h.engine.RunScan(context.Background(), opts); err != nil {
			h.log.Error("manual scan failed", "error", err)
		} else {
			h.log.Info("manual scan completed")
		}
	}()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "started"})
}

// Browse lists media-root subdirectories for the scan directory picker.
// GET /api/v1/admin/scan/browse?path=<dir>  (empty path → the media roots)
func (h *Handler) Browse(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	out := []entry{}
	if path == "" {
		for _, rt := range h.engine.Roots() {
			out = append(out, entry{Name: rt.Name, Path: rt.Path})
		}
	} else {
		dirs, err := h.engine.BrowseDirs(path)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid_path", err.Error())
			return
		}
		for _, d := range dirs {
			out = append(out, entry{Name: filepath.Base(d), Path: d})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"path": path, "dirs": out})
}

// Count reports how many catalog rows have a file under the given path.
// GET /api/v1/admin/scan/count?path=<dir>
func (h *Handler) Count(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	n := 0
	if path != "" {
		var err error
		n, err = h.engine.CountUnderPath(r.Context(), path)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid_path", err.Error())
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"count": n})
}

// GET /api/v1/admin/scan/dirinfo?path=<dir>
func (h *Handler) DirInfo(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "path required")
		return
	}
	di, err := h.engine.DirInfo(r.Context(), path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(di)
}

// Items lists editable catalog rows under the given path (for the meta editor).
// GET /api/v1/admin/scan/items?path=<dir>
func (h *Handler) Items(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "path required")
		return
	}
	items, err := h.engine.ItemsUnderPath(r.Context(), path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
}

// Purge removes catalog rows whose file lives under the given path (recursively).
// POST /api/v1/admin/scan/purge?path=<dir>&hard=bool
func (h *Handler) Purge(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "path required")
		return
	}
	hard := r.URL.Query().Get("hard") == "true"
	n, err := h.engine.PurgeUnderPath(r.Context(), path, hard)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"removed": n, "hard": hard})
}

// Stop cancels an in-progress scan.
// POST /api/v1/admin/scan/stop
func (h *Handler) Stop(w http.ResponseWriter, r *http.Request) {
	stopped := h.engine.StopScan()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	status := "no_scan_running"
	if stopped {
		status = "stopping"
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

// allowStart implements a small debounce: at most startMaxPerWindow starts per window.
func (h *Handler) allowStart() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if now.Sub(h.lastStart) >= startDebounceWindow {
		h.starts = 0
		h.lastStart = now
	}
	if h.starts >= startMaxPerWindow {
		return false
	}
	h.starts++
	return true
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]map[string]string{
		"error": {"code": code, "message": msg},
	})
}
