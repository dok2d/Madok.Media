package metadata

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BPMAnalyzer fills missing track BPM using aubio's beat tracker. Any format is
// supported: the file is decoded to a mono WAV with ffmpeg (already a runtime
// dependency), then `aubiotrack` prints beat timestamps and BPM is the median of
// the inter-beat intervals. aubiotrack (not the unified `aubio` command) is used
// because that's what the Alpine `aubio` package ships. Runs are guarded so the
// background loop and the on-demand "recalculate" trigger never overlap, and
// progress is exposed for the admin UI.
type BPMAnalyzer struct {
	pool       *pgxpool.Pool
	log        *slog.Logger
	aubioTrack string
	ffmpeg     string
	workers    int
	tmpDir     string

	mu      sync.Mutex
	running bool
	done    int32
	total   int
}

// NewBPMAnalyzer creates an analyzer. aubioTrack defaults to "aubiotrack" (from
// PATH); workers defaults to 2.
func NewBPMAnalyzer(pool *pgxpool.Pool, log *slog.Logger, aubioTrack string, workers int) *BPMAnalyzer {
	if aubioTrack == "" {
		aubioTrack = "aubiotrack"
	}
	if workers <= 0 {
		workers = 2
	}
	return &BPMAnalyzer{pool: pool, log: log, aubioTrack: aubioTrack, ffmpeg: "ffmpeg", workers: workers, tmpDir: os.TempDir()}
}

// Available reports whether both aubiotrack and ffmpeg can be found.
func (a *BPMAnalyzer) Available() bool {
	return lookable(a.aubioTrack) && lookable(a.ffmpeg)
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
		if _, err := a.RunOnce(context.WithoutCancel(parent)); err != nil && !errors.Is(err, ErrBusy) {
			a.log.Warn("bpm analysis run failed", "error", err)
		}
	}()
	return true
}

// ErrBusy is returned when an analysis pass is already running (background
// metadata loop or the legacy trigger endpoint). The job queue matches the
// "already in progress" text and retries instead of reporting instant success.
var ErrBusy = errors.New("bpm analysis already in progress")

type pendingTrack struct {
	id   string
	path string
}

// RunOnce analyses tracks with NULL bpm (any format) and returns how many were
// processed; an optional path prefix scopes the pass to one directory (the
// scanner's per-folder BPM action). Returns ErrBusy when a pass is already
// running, and (0, nil) with a warning when aubio/ffmpeg are unavailable.
func (a *BPMAnalyzer) RunOnce(ctx context.Context, pathPrefix ...string) (int, error) {
	prefix := ""
	if len(pathPrefix) > 0 {
		prefix = pathPrefix[0]
	}
	return a.runOnce(ctx, prefix)
}

func (a *BPMAnalyzer) runOnce(ctx context.Context, prefix string) (int, error) {
	if !a.Available() {
		a.log.Warn("aubiotrack/ffmpeg not found; skipping BPM analysis",
			"aubiotrack", a.aubioTrack, "aubiotrack_found", lookable(a.aubioTrack), "ffmpeg_found", lookable(a.ffmpeg))
		return 0, nil
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return 0, ErrBusy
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
		WHERE bpm IS NULL AND deleted_at IS NULL
		  AND section_id IS NULL -- только музыка: BPM аудиокниги бессмысленен
		  AND ($1 = '' OR path = $1 OR path LIKE $1 || '/%')
		ORDER BY created_at`, prefix)
	if err != nil {
		return 0, fmt.Errorf("query pending bpm tracks: %w", err)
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
			return int(a.done), ctx.Err()
		case jobs <- p:
		}
	}
	close(jobs)
	wg.Wait()
	return int(a.done), nil
}

// analyze decodes the track to a temp mono WAV (first 120s, enough for a stable
// estimate) and derives BPM from aubiotrack's beat timestamps.
func (a *BPMAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	wav := filepath.Join(a.tmpDir, "bpm-"+p.id+".wav")
	defer os.Remove(wav)

	dec := exec.CommandContext(ctx, a.ffmpeg, "-y", "-v", "quiet", "-i", p.path,
		"-ac", "1", "-ar", "44100", "-t", "120", "-f", "wav", wav)
	if out, err := dec.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg decode: %w [%s]", err, truncate(string(out), 200))
	}

	out, err := exec.CommandContext(ctx, a.aubioTrack, wav).Output()
	if err != nil {
		return fmt.Errorf("aubiotrack: %w", err)
	}
	bpm, err := beatsToBPM(string(out))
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

// beatsToBPM computes BPM from aubiotrack's output (one beat timestamp, in
// seconds, per line) as 60 / median(inter-beat interval). The median is robust
// to the odd missed/extra beat.
func beatsToBPM(out string) (float64, error) {
	var ts []float64
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
			ts = append(ts, v)
		}
	}
	if len(ts) < 3 {
		return 0, fmt.Errorf("not enough beats (%d)", len(ts))
	}
	diffs := make([]float64, 0, len(ts)-1)
	for i := 1; i < len(ts); i++ {
		if d := ts[i] - ts[i-1]; d > 0 {
			diffs = append(diffs, d)
		}
	}
	if len(diffs) == 0 {
		return 0, fmt.Errorf("no beat intervals")
	}
	sort.Float64s(diffs)
	med := diffs[len(diffs)/2]
	bpm := 60.0 / med
	if bpm < 30 || bpm > 300 {
		return 0, fmt.Errorf("bpm out of range: %.1f", bpm)
	}
	return bpm, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
