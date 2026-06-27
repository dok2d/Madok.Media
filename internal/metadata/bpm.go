package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// bpmSupportedFormats are containers essentia handles reliably.
var bpmSupportedFormats = map[string]bool{
	"mp3": true, "flac": true, "ogg": true, "opus": true,
	"m4a": true, "wav": true, "aac": true,
}

// BPMAnalyzer computes precise BPM for tracks lacking it, via essentia.
type BPMAnalyzer struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	binary  string
	workers int
	tmpDir  string
}

// NewBPMAnalyzer creates an analyzer. binary defaults to
// "essentia_streaming_extractor_music" (resolved from PATH); workers defaults to 2.
func NewBPMAnalyzer(pool *pgxpool.Pool, log *slog.Logger, binary string, workers int) *BPMAnalyzer {
	if binary == "" {
		binary = "essentia_streaming_extractor_music"
	}
	if workers <= 0 {
		workers = 2
	}
	return &BPMAnalyzer{pool: pool, log: log, binary: binary, workers: workers, tmpDir: os.TempDir()}
}

// Available reports whether the essentia binary can be found.
func (a *BPMAnalyzer) Available() bool {
	if filepath.IsAbs(a.binary) {
		_, err := os.Stat(a.binary)
		return err == nil
	}
	_, err := exec.LookPath(a.binary)
	return err == nil
}

type pendingTrack struct {
	id   string
	path string
}

// RunOnce analyses all tracks with NULL bpm. It is a no-op (with a warning) when
// essentia is unavailable, so it never blocks startup.
func (a *BPMAnalyzer) RunOnce(ctx context.Context) error {
	if !a.Available() {
		a.log.Warn("essentia binary not found; skipping BPM analysis", "binary", a.binary)
		return nil
	}

	rows, err := a.pool.Query(ctx, `
		SELECT id, path FROM tracks
		WHERE bpm IS NULL AND deleted_at IS NULL
		  AND lower(COALESCE(format, '')) = ANY($1)`, supportedFormatList())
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

func (a *BPMAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	outFile := filepath.Join(a.tmpDir, "essentia-"+p.id+".json")
	defer os.Remove(outFile)

	cmd := exec.CommandContext(ctx, a.binary, p.path, outFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("essentia run: %w [%s]", err, truncate(string(out), 200))
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		return fmt.Errorf("read essentia output: %w", err)
	}
	bpm, err := parseEssentiaBPM(data)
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

// parseEssentiaBPM extracts rhythm.bpm from essentia's JSON output.
func parseEssentiaBPM(data []byte) (float64, error) {
	var doc struct {
		Rhythm struct {
			BPM float64 `json:"bpm"`
		} `json:"rhythm"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0, fmt.Errorf("parse essentia json: %w", err)
	}
	if doc.Rhythm.BPM <= 0 {
		return 0, fmt.Errorf("essentia returned no usable bpm")
	}
	return doc.Rhythm.BPM, nil
}

func supportedFormatList() []string {
	out := make([]string, 0, len(bpmSupportedFormats))
	for f := range bpmSupportedFormats {
		out = append(out, f)
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
