package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MLAnalyzer computes per-track ML embeddings (MusiCNN) and auto-tags with an
// EXTERNAL analyzer command (see tools/madok-ml-analyze) — same arm's-length
// pattern as ffmpeg/aubio/essentia, so the heavy TensorFlow stack never links
// into the server and the whole feature is optional: no binary → no-op.
// The embedding (L2-normalised, mean-pooled) feeds the in-memory similarity
// index (sound-based "similar tracks" and the seeded wave).
type MLAnalyzer struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	bin     string
	workers int

	mu      sync.Mutex
	running bool
	done    int
	total   int
}

// NewMLAnalyzer creates an analyzer. bin defaults to "madok-ml-analyze" (from
// PATH); workers defaults to 1 (TF inference is heavy).
func NewMLAnalyzer(pool *pgxpool.Pool, log *slog.Logger, bin string, workers int) *MLAnalyzer {
	if bin == "" {
		bin = "madok-ml-analyze"
	}
	if workers <= 0 {
		workers = 1
	}
	return &MLAnalyzer{pool: pool, log: log, bin: bin, workers: workers}
}

// Available reports whether the analyzer command can be found.
func (a *MLAnalyzer) Available() bool { return lookable(a.bin) }

// Status reports current progress for the admin UI.
func (a *MLAnalyzer) Status() (running bool, done, total int, available bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, a.done, a.total, a.Available()
}

// Trigger starts a background run if one isn't already going.
func (a *MLAnalyzer) Trigger(parent context.Context) bool {
	if !a.Available() {
		return false
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return false
	}
	a.mu.Unlock()
	go func() {
		if _, err := a.RunOnce(context.WithoutCancel(parent)); err != nil && !errors.Is(err, ErrMLBusy) {
			a.log.Warn("ml analysis run failed", "error", err)
		}
	}()
	return true
}

// ErrMLBusy is returned when a pass is already running.
var ErrMLBusy = errors.New("ml analysis already in progress")

// RunOnce analyses tracks without embeddings yet (optionally scoped to a path
// prefix) and returns how many were processed.
func (a *MLAnalyzer) RunOnce(ctx context.Context, pathPrefix ...string) (int, error) {
	prefix := ""
	if len(pathPrefix) > 0 {
		prefix = pathPrefix[0]
	}
	if !a.Available() {
		a.log.Warn("ml analyzer not found; skipping embedding analysis", "bin", a.bin)
		return 0, nil
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return 0, ErrMLBusy
	}
	a.running = true
	a.done = 0
	a.total = 0
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.running = false
		a.mu.Unlock()
	}()

	rows, err := a.pool.Query(ctx, `
		SELECT id, path FROM tracks
		WHERE ml_analyzed_at IS NULL AND deleted_at IS NULL
		  AND section_id IS NULL -- только музыка (см. essentia.go)
		  AND ($1 = '' OR path = $1 OR path LIKE $1 || '/%')
		ORDER BY created_at`, prefix)
	if err != nil {
		return 0, fmt.Errorf("query pending ml tracks: %w", err)
	}
	var pending []pendingTrack
	for rows.Next() {
		var p pendingTrack
		if err := rows.Scan(&p.id, &p.path); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan pending track: %w", err)
		}
		pending = append(pending, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, nil
	}
	a.mu.Lock()
	a.total = len(pending)
	a.mu.Unlock()
	a.log.Info("starting ML embedding analysis", "tracks", len(pending), "workers", a.workers)

	jobs := make(chan pendingTrack)
	var wg sync.WaitGroup
	for i := 0; i < a.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case p, ok := <-jobs:
					if !ok {
						return
					}
					if err := a.analyze(ctx, p); err != nil {
						a.log.Warn("ml analysis failed", "path", p.path, "error", err)
						// Отметить попытку — битый файл не должен зацикливать очередь.
						_, _ = a.pool.Exec(ctx,
							`UPDATE tracks SET ml_analyzed_at = now() WHERE id = $1`, p.id)
					}
					a.mu.Lock()
					a.done++
					a.mu.Unlock()
				}
			}
		}()
	}
	for _, p := range pending {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return a.done, ctx.Err()
		case jobs <- p:
		}
	}
	close(jobs)
	wg.Wait()
	return a.done, nil
}

// mlResult is the analyzer's stdout JSON contract (tools/madok-ml-analyze).
type mlResult struct {
	Model     string             `json:"model"`
	Dim       int                `json:"dim"`
	Embedding []float32          `json:"embedding"`
	Tags      map[string]float64 `json:"tags"`
}

func (a *MLAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	// nice: TF-инференс многопоточный и тяжёлый — только свободный CPU (см. essentia.go).
	out, err := exec.CommandContext(ctx, "nice", "-n", "19", a.bin, p.path).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("analyzer: %w [%s]", err, truncate(string(ee.Stderr), 200))
		}
		return fmt.Errorf("analyzer: %w", err)
	}
	var res mlResult
	if err := json.Unmarshal(out, &res); err != nil {
		return fmt.Errorf("parse analyzer output: %w", err)
	}
	if res.Dim <= 0 || len(res.Embedding) != res.Dim {
		return fmt.Errorf("bad embedding: dim=%d len=%d", res.Dim, len(res.Embedding))
	}

	if _, err := a.pool.Exec(ctx, `
		INSERT INTO track_embeddings (track_id, model, dim, embedding)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (track_id) DO UPDATE SET
			model = EXCLUDED.model, dim = EXCLUDED.dim,
			embedding = EXCLUDED.embedding, created_at = now()`,
		p.id, res.Model, res.Dim, res.Embedding); err != nil {
		return fmt.Errorf("store embedding: %w", err)
	}
	tagsJSON, _ := json.Marshal(res.Tags)
	if _, err := a.pool.Exec(ctx, `
		UPDATE tracks SET ml_tags = $2, ml_analyzed_at = now(), updated_at = now()
		WHERE id = $1`, p.id, tagsJSON); err != nil {
		return fmt.Errorf("store ml tags: %w", err)
	}
	return nil
}
