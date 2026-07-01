package metadata

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BPMAnalyzer fills missing track BPM using aubio. Any format is supported: the
// file is first decoded to a mono WAV with ffmpeg (already a runtime dependency),
// then `aubio tempo` estimates the tempo. Runs are guarded so the background
// loop and the on-demand "recalculate" trigger never overlap, and progress is
// exposed for the admin UI.
type BPMAnalyzer struct {
	pool     *pgxpool.Pool
	log      *slog.Logger
	aubioBin string
	ffmpeg   string
	workers  int
	tmpDir   string

	mu      sync.Mutex
	running bool
	done    int32
	total   int
}

// NewBPMAnalyzer creates an analyzer. aubioBin defaults to "aubio" (from PATH);
// workers defaults to 2.
func NewBPMAnalyzer(pool *pgxpool.Pool, log *slog.Logger, aubioBin string, workers int) *BPMAnalyzer {
	if aubioBin == "" {
		aubioBin = "aubio"
	}
	if workers <= 0 {
		workers = 2
	}
	return &BPMAnalyzer{pool: pool, log: log, aubioBin: aubioBin, ffmpeg: "ffmpeg", workers: workers, tmpDir: os.TempDir()}
}

// Available reports whether both aubio and ffmpeg can be found.
func (a *BPMAnalyzer) Available() bool {
	return lookable(a.aubioBin) && lookable(a.ffmpeg)
}

func lookable(bin string) bool {
	if filepath.IsAbs(bin) {
		_, err := os.Stat(bin)
		return err == nil
	}
	_, err := exec.LookPath(bin)
	return err == nil
}

// Status reports the current progress of BPM analysis for the admin UI.
func (a *BPMAnalyzer) Status() (running bool, done, total int, available bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, int(a.done), a.total, a.Available()
}

// Trigger starts an analysis run in the background if one isn't already running.
// Returns false if analysis is unavailable or already in progress.
func (a *BPMAnalyzer) Trigger(parent context.Context) bool {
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
		if err := a.RunOnce(context.WithoutCancel(parent)); err != nil {
			a.log.Warn("bpm analysis run failed", "error", err)
		}
	}()
	return true
}

type pendingTrack struct {
	id   string
	path string
}

// RunOnce analyses every track with NULL bpm (any format). No-op with a warning
// when aubio/ffmpeg are unavailable, or when a run is already in progress.
func (a *BPMAnalyzer) RunOnce(ctx context.Context) error {
	if !a.Available() {
		a.log.Warn("aubio/ffmpeg not found; skipping BPM analysis", "aubio", a.aubioBin)
		return nil
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return nil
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
		SELECT id, path FROM tracks WHERE bpm IS NULL AND deleted_at IS NULL ORDER BY created_at`)
	if err != nil {
		return fmt.Errorf("query pending bpm tracks: %w", err)
	}
	var pending []pendingTrack
	for rows.Next() {
		var p pendingTrack
		if err := rows.Scan(&p.id, &p.path); err != nil {
			rows.Close()
			return fmt.Errorf("scan pending track: %w", err)
		}
		pending = append(pending, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	a.mu.Lock()
	a.total = len(pending)
	a.mu.Unlock()
	a.log.Info("starting BPM analysis", "tracks", len(pending), "workers", a.workers)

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
						a.log.Warn("bpm analysis failed", "path", p.path, "error", err)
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
			return ctx.Err()
		case jobs <- p:
		}
	}
	close(jobs)
	wg.Wait()
	return nil
}

// analyze decodes the track to a temp mono WAV (first 120s, enough for a stable
// estimate) and runs `aubio tempo` on it.
func (a *BPMAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	wav := filepath.Join(a.tmpDir, "bpm-"+p.id+".wav")
	defer os.Remove(wav)

	dec := exec.CommandContext(ctx, a.ffmpeg, "-y", "-i", p.path,
		"-ac", "1", "-ar", "44100", "-t", "120", "-f", "wav", wav)
	if out, err := dec.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg decode: %w [%s]", err, truncate(string(out), 200))
	}

	out, err := exec.CommandContext(ctx, a.aubioBin, "tempo", wav).Output()
	if err != nil {
		return fmt.Errorf("aubio tempo: %w", err)
	}
	bpm, err := parseAubioBPM(string(out))
	if err != nil {
		return err
	}
	rounded := int(bpm + 0.5)
	if _, err := a.pool.Exec(ctx,
		`UPDATE tracks SET bpm = $1, bpm_analyzed_at = now(), updated_at = now() WHERE id = $2`,
		rounded, p.id); err != nil {
		return fmt.Errorf("update bpm: %w", err)
	}
	return nil
}

var aubioBPMRe = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*bpm`)

// parseAubioBPM extracts the tempo from `aubio tempo` output, which prints a
// line like "120.16 bpm".
func parseAubioBPM(s string) (float64, error) {
	m := aubioBPMRe.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return 0, fmt.Errorf("aubio returned no bpm")
	}
	v, err := strconv.ParseFloat(m[len(m)-1][1], 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("aubio returned no usable bpm")
	}
	return v, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
