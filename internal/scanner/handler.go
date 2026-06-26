package scanner

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

// Handler provides HTTP endpoints for scan management.
type Handler struct {
	engine   *Engine
	log      *slog.Logger
	lastStart time.Time
	counter  atomic.Int32 // simple debounce counter (max 5 per window)
}

const startDebounceWindow = 10 * time.Second
const startMaxPerWindow = 5

// NewHandler creates a new scanner HTTP handler.
func NewHandler(engine *Engine, log *slog.Logger) *Handler {
	h := &Handler{engine: engine, log: log}
	h.counter.Store(0)
	return h
}

// Status returns the current scan state as JSON.
// GET /api/v1/admin/scan/status
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	status := h.engine.Status()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

// Start triggers a manual full scan.
// POST /api/v1/admin/scan/start
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	// Simple debounce: max N starts per window
	now := time.Now()
	windowElapsed := now.Sub(h.lastStart)
	if windowElapsed < startDebounceWindow && h.counter.Load() >= startMaxPerWindow {
		http.Error(w, `{"error":{"code":"rate_limited","message":"too many scan requests"}}`, http.StatusTooManyRequests)
		h.log.Warn("scan start rate limited")
		return
	}
	if windowElapsed >= startDebounceWindow {
		h.counter.Store(0)
		h.lastStart = now
	}
	h.counter.Add(1)

	ctx := r.Context()

	err := h.engine.RunOnce(ctx)
	if err != nil {
		h.log.Error("manual scan failed", "error", err)
		http.Error(w, `{"error":{"code":"scan_failed","message":"`+err.Error()+`"}}`, http.StatusInternalServerError)
		return
	}

	h.log.Info("manual scan completed")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"status": "completed",
	})
}
