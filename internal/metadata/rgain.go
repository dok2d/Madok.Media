package metadata

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RGainAnalyzer fills missing track ReplayGain using ffmpeg's ebur128 filter —
// no optional analyzers required (ffmpeg is already a runtime dependency).
// Without it, libraries ripped without REPLAYGAIN_* tags and without the
// Essentia analyzer (ANALYZERS=none) have NULL gain everywhere, so the players
// have nothing to level and mixed-source playlists jump in loudness. The value
// goes to tracks.replay_gain — the same column Essentia fills — and all track
// queries already COALESCE(replaygain_track, replay_gain); an Essentia pass
// simply overwrites it later with its own estimate.
type RGainAnalyzer struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	ffmpeg  string
	workers int

	mu      sync.Mutex
	running bool
	done    int32
	total   int
}

// NewRGainAnalyzer creates an analyzer; workers defaults to 2.
func NewRGainAnalyzer(pool *pgxpool.Pool, log *slog.Logger, workers int) *RGainAnalyzer {
	if workers <= 0 {
		workers = 2
	}
	return &RGainAnalyzer{pool: pool, log: log, ffmpeg: "ffmpeg", workers: workers}
}

// Available reports whether ffmpeg can be found.
func (a *RGainAnalyzer) Available() bool { return lookable(a.ffmpeg) }

// Status reports the current progress for the admin UI.
func (a *RGainAnalyzer) Status() (running bool, done, total int, available bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, int(a.done), a.total, a.Available()
}

// ErrRGainBusy is returned when a pass is already running.
var ErrRGainBusy = errors.New("replaygain analysis already in progress")

// RunOnce analyses tracks that have neither a ReplayGain tag nor a computed
// replay_gain and returns how many were processed.
func (a *RGainAnalyzer) RunOnce(ctx context.Context) (int, error) {
	if !a.Available() {
		a.log.Warn("ffmpeg not found; skipping replaygain analysis")
		return 0, nil
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return 0, ErrRGainBusy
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
		WHERE replaygain_track IS NULL AND replay_gain IS NULL AND deleted_at IS NULL
		  AND section_id IS NULL -- только музыка: выравнивать аудиокниги незачем
		ORDER BY created_at`)
	if err != nil {
		return 0, fmt.Errorf("query pending replaygain tracks: %w", err)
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
	a.log.Info("starting replaygain analysis", "tracks", len(pending), "workers", a.workers)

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
						a.log.Warn("replaygain analysis failed", "path", p.path, "error", err)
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

// ebur128Summary matches the integrated loudness line of ffmpeg's ebur128
// summary, e.g. "    I:         -23.1 LUFS".
var ebur128Summary = regexp.MustCompile(`I:\s+(-?\d+(?:\.\d+)?)\s+LUFS`)

// analyze measures the track's integrated loudness (EBU R128) and stores the
// ReplayGain 2.0 gain relative to the −18 LUFS reference.
func (a *RGainAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	// Полный проход по треку одним процессом ffmpeg: декодирование в null-мукс,
	// сводка фильтра уходит в stderr. nice: фоновая пакетная работа не должна
	// отбирать CPU у API (тот же принцип, что у оффлайн-конвертации).
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", a.ffmpeg,
		"-hide_banner", "-nostats", "-i", p.path,
		"-map", "a:0", "-af", "ebur128", "-f", "null", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg ebur128: %w [%s]", err, truncate(string(out), 200))
	}
	// Берём ПОСЛЕДНЕЕ совпадение: строки прогресса фильтра тоже содержат "I:",
	// итог — в финальной сводке.
	matches := ebur128Summary.FindAllStringSubmatch(string(out), -1)
	if len(matches) == 0 {
		return fmt.Errorf("no integrated loudness in ffmpeg output [%s]", truncate(string(out), 200))
	}
	lufs, err := strconv.ParseFloat(matches[len(matches)-1][1], 64)
	if err != nil {
		return fmt.Errorf("parse loudness: %w", err)
	}
	gain := -18.0 - lufs // ReplayGain 2.0: референс −18 LUFS
	if gain < -24 || gain > 24 {
		return fmt.Errorf("gain out of range: %.1f dB (I=%.1f LUFS)", gain, lufs)
	}
	if _, err := a.pool.Exec(ctx,
		`UPDATE tracks SET replay_gain = $1, updated_at = now() WHERE id = $2`,
		gain, p.id); err != nil {
		return fmt.Errorf("update replay_gain: %w", err)
	}
	return nil
}
