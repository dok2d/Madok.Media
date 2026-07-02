// Package metrics exposes Prometheus instrumentation (stage 16): an HTTP
// middleware for request counters/latency and periodically-refreshed gauges for
// DB pool, scan progress, queues and HLS sessions.
package metrics

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	registry = prometheus.NewRegistry()

	httpRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "http_requests_total", Help: "Total HTTP requests."},
		[]string{"method", "path", "status"})
	httpDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{Name: "http_request_duration_seconds", Help: "HTTP request duration.", Buckets: prometheus.DefBuckets},
		[]string{"method", "path"})

	dbPoolConns     = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "db_pool_connections", Help: "DB pool connections by state."}, []string{"state"})
	scanProgress    = prometheus.NewGauge(prometheus.GaugeOpts{Name: "scan_progress_percent", Help: "Current scan progress (0..100)."})
	scanFailedFiles = prometheus.NewGauge(prometheus.GaugeOpts{Name: "scan_failed_files_total", Help: "Failed files awaiting handling."})
	lastfmPending   = prometheus.NewGauge(prometheus.GaugeOpts{Name: "lastfm_scrobbles_pending", Help: "Queued offline scrobbles."})
	bpmPending      = prometheus.NewGauge(prometheus.GaugeOpts{Name: "bpm_analysis_pending", Help: "Tracks without BPM."})
	activeHLS       = prometheus.NewGauge(prometheus.GaugeOpts{Name: "active_streams_hls", Help: "Active HLS sessions."})
)

func init() {
	registry.MustRegister(httpRequests, httpDuration, dbPoolConns, scanProgress,
		scanFailedFiles, lastfmPending, bpmPending, activeHLS,
		prometheus.NewGoCollector())
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Middleware records request count + duration, labelled by the matched route
// pattern (low cardinality) rather than the raw path.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)

		pattern := r.URL.Path
		if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
			pattern = rc.RoutePattern()
		}
		httpRequests.WithLabelValues(r.Method, pattern, strconv.Itoa(sw.status)).Inc()
		httpDuration.WithLabelValues(r.Method, pattern).Observe(time.Since(start).Seconds())
	})
}

// Sources supplies live values for the gauges.
type Sources struct {
	PoolStat    func() (acquired, idle, total int32)
	ScanStatus  func() (progress float32)
	FailedFiles func(context.Context) int64
	LastfmQueue func(context.Context) int64
	BPMPending  func(context.Context) int64
	HLSSessions func() int
}

// StartCollector refreshes gauges every 10s until ctx is cancelled.
func StartCollector(ctx context.Context, s Sources) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	refresh := func() {
		if s.PoolStat != nil {
			acq, idle, total := s.PoolStat()
			dbPoolConns.WithLabelValues("acquired").Set(float64(acq))
			dbPoolConns.WithLabelValues("idle").Set(float64(idle))
			dbPoolConns.WithLabelValues("total").Set(float64(total))
		}
		if s.ScanStatus != nil {
			scanProgress.Set(float64(s.ScanStatus()))
		}
		if s.FailedFiles != nil {
			scanFailedFiles.Set(float64(s.FailedFiles(ctx)))
		}
		if s.LastfmQueue != nil {
			lastfmPending.Set(float64(s.LastfmQueue(ctx)))
		}
		if s.BPMPending != nil {
			bpmPending.Set(float64(s.BPMPending(ctx)))
		}
		if s.HLSSessions != nil {
			activeHLS.Set(float64(s.HLSSessions()))
		}
	}
	refresh()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}

// Handler serves /metrics, optionally gated by a bearer token.
func Handler(token string) http.Handler {
	h := promhttp.HandlerFor(registry, promhttp.HandlerOpts{})
	if token == "" {
		return h
	}
	want := "Bearer " + token
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Constant-time compare; header only (a ?token= query would leak the
		// secret into access logs and Referer).
		got := r.Header.Get("Authorization")
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}
