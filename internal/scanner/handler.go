package scanner

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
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

	// Run detached from the request context so the 60s HTTP timeout can't abort it.
	go func() {
		if err := h.engine.RunOnce(context.Background(), false); err != nil {
			h.log.Error("manual scan failed", "error", err)
		} else {
			h.log.Info("manual scan completed")
		}
	}()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "started"})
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
