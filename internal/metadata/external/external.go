// Package external provides cached, rate-limited clients for third-party
// metadata sources (MusicBrainz, TMDB, …). Each client degrades to disabled
// when its API token is absent.
package external

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Result is the normalised enrichment payload returned by every client.
type Result struct {
	Found       bool
	Genre       string
	Description string
	CoverURL    string
	Lyrics      string
	ExternalIDs map[string]string
}

// Cache stores raw API responses in external_api_cache keyed by (source, query).
type Cache struct {
	pool *pgxpool.Pool
}

func NewCache(pool *pgxpool.Pool) *Cache { return &Cache{pool: pool} }

func hashQuery(q string) string {
	sum := sha256.Sum256([]byte(q))
	return hex.EncodeToString(sum[:]) // 64 chars → CHAR(64)
}

// Get returns a cached, non-expired response for (source, query).
func (c *Cache) Get(ctx context.Context, source, query string) ([]byte, bool) {
	if c == nil || c.pool == nil {
		return nil, false
	}
	var body []byte
	err := c.pool.QueryRow(ctx,
		`SELECT response FROM external_api_cache
		 WHERE source = $1 AND query_hash = $2 AND expires_at > now()`,
		source, hashQuery(query)).Scan(&body)
	if err != nil {
		return nil, false
	}
	return body, true
}

// Put upserts a cached response with the given TTL.
func (c *Cache) Put(ctx context.Context, source, query string, body []byte, ttl time.Duration) {
	if c == nil || c.pool == nil {
		return
	}
	_, _ = c.pool.Exec(ctx,
		`INSERT INTO external_api_cache (source, query_hash, response, fetched_at, expires_at)
		 VALUES ($1, $2, $3, now(), now() + $4::interval)`,
		source, hashQuery(query), body, fmt.Sprintf("%d seconds", int(ttl.Seconds())))
}

// httpClient performs GETs with retry + exponential backoff, and an optional
// minimum interval between requests (MusicBrainz requires ≤1 req/s or it starts
// returning 503 and can block the User-Agent).
type httpClient struct {
	hc          *http.Client
	userAgent   string
	log         *slog.Logger
	minInterval time.Duration
	mu          sync.Mutex
	last        time.Time
}

func newHTTPClient(log *slog.Logger) *httpClient {
	return &httpClient{
		hc:        &http.Client{Timeout: 15 * time.Second},
		userAgent: "madok-media/1.0 (+https://example.com)",
		log:       log,
	}
}

// throttle blocks until at least minInterval has elapsed since the previous
// call (serialized across goroutines). No-op when minInterval is zero.
func (h *httpClient) throttle(ctx context.Context) error {
	if h.minInterval <= 0 {
		return nil
	}
	h.mu.Lock()
	wait := h.minInterval - time.Since(h.last)
	if wait > 0 {
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		h.mu.Lock()
	}
	h.last = time.Now()
	h.mu.Unlock()
	return nil
}

func (h *httpClient) getJSON(ctx context.Context, url string, headers map[string]string) ([]byte, error) {
	const maxAttempts = 3
	backoff := 300 * time.Millisecond
	var lastErr error

	if err := h.throttle(ctx); err != nil {
		return nil, err
	}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", h.userAgent)
		req.Header.Set("Accept", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := h.hc.Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20)) // JSON APIs; never slurp an unbounded body
			resp.Body.Close()
			switch {
			case resp.StatusCode == http.StatusOK:
				return body, nil
			case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
				lastErr = fmt.Errorf("http %d", resp.StatusCode) // retryable
			default:
				return nil, fmt.Errorf("http %d: %s", resp.StatusCode, truncate(string(body), 200))
			}
		}

		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
		}
	}
	return nil, fmt.Errorf("request failed after %d attempts: %w", maxAttempts, lastErr)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
