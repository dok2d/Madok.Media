package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EssentiaAnalyzer fills per-track audio descriptors (danceability, musical key/
// scale, replay gain, dynamic complexity, and BPM as a fallback) with Essentia's
// standalone `streaming_extractor_music` binary — invoked as a separate process
// exactly like ffmpeg/aubiotrack, so Essentia's AGPL stays at arm's length and
// the extractor is fully OPTIONAL: if the binary is absent the analyzer simply
// no-ops and the catalog behaves as before. The extractor decodes any format on
// its own (built against libav), writes a JSON «sig» file, which we parse and
// store. Runs are guarded so the background loop and the admin trigger never
// overlap; progress is exposed for the admin UI.
type EssentiaAnalyzer struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	extractor string
	workers   int
	tmpDir    string

	mu      sync.Mutex
	running bool
	done    int
	total   int
}

// NewEssentiaAnalyzer creates an analyzer. extractor defaults to
// "essentia_streaming_extractor_music" (from PATH); workers defaults to 1
// (the extractor is heavy — one at a time keeps the box responsive).
func NewEssentiaAnalyzer(pool *pgxpool.Pool, log *slog.Logger, extractor string, workers int) *EssentiaAnalyzer {
	if extractor == "" {
		extractor = "essentia_streaming_extractor_music"
	}
	if workers <= 0 {
		workers = 1
	}
	return &EssentiaAnalyzer{pool: pool, log: log, extractor: extractor, workers: workers, tmpDir: os.TempDir()}
}

// Available reports whether the extractor binary can be found.
func (a *EssentiaAnalyzer) Available() bool { return lookable(a.extractor) }

// Status reports current progress for the admin UI.
func (a *EssentiaAnalyzer) Status() (running bool, done, total int, available bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, a.done, a.total, a.Available()
}

// Trigger starts a background run if one isn't already going. Returns false if
// the extractor is unavailable or a pass is already running.
func (a *EssentiaAnalyzer) Trigger(parent context.Context) bool {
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
		if _, err := a.RunOnce(context.WithoutCancel(parent)); err != nil && !errors.Is(err, ErrEssentiaBusy) {
			a.log.Warn("essentia analysis run failed", "error", err)
		}
	}()
	return true
}

// ErrEssentiaBusy is returned when a pass is already running.
var ErrEssentiaBusy = errors.New("essentia analysis already in progress")

// RunOnce analyses tracks with no descriptors yet (optionally scoped to a path
// prefix, for the scanner's per-folder action) and returns how many were
// processed. Returns ErrEssentiaBusy if a pass is already running, and (0, nil)
// with a warning when the extractor is unavailable.
func (a *EssentiaAnalyzer) RunOnce(ctx context.Context, pathPrefix ...string) (int, error) {
	prefix := ""
	if len(pathPrefix) > 0 {
		prefix = pathPrefix[0]
	}
	if !a.Available() {
		a.log.Warn("essentia extractor not found; skipping descriptor analysis", "extractor", a.extractor)
		return 0, nil
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return 0, ErrEssentiaBusy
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
		WHERE descriptors_analyzed_at IS NULL AND deleted_at IS NULL
		  -- Только музыка: секции (аудиокниги/подкасты) волной и похожестью
		  -- не пользуются, а многочасовая глава книги съедает часы анализа.
		  AND section_id IS NULL
		  AND ($1 = '' OR path = $1 OR path LIKE $1 || '/%')
		ORDER BY created_at`, prefix)
	if err != nil {
		return 0, fmt.Errorf("query pending descriptor tracks: %w", err)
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
	a.log.Info("starting Essentia descriptor analysis", "tracks", len(pending), "workers", a.workers)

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
						a.log.Warn("essentia analysis failed", "path", p.path, "error", err)
						// Отметим попытку, чтобы битый файл не крутился вечно в очереди.
						_, _ = a.pool.Exec(ctx,
							`UPDATE tracks SET descriptors_analyzed_at = now() WHERE id = $1`, p.id)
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

// essSig maps the subset of the music extractor's JSON output we care about.
// YamlOutput expands dotted pool keys (e.g. "tonal.key_key") into nested objects.
type essSig struct {
	Rhythm struct {
		Bpm          float64 `json:"bpm"`
		Danceability float64 `json:"danceability"`
	} `json:"rhythm"`
	Tonal struct {
		KeyKey   string `json:"key_key"`
		KeyScale string `json:"key_scale"`
	} `json:"tonal"`
	Lowlevel struct {
		DynamicComplexity float64 `json:"dynamic_complexity"`
	} `json:"lowlevel"`
	Metadata struct {
		AudioProperties struct {
			ReplayGain float64 `json:"replay_gain"`
		} `json:"audio_properties"`
	} `json:"metadata"`
}

// analyze runs the extractor on one track and stores its descriptors. BPM is
// only written when the track has none yet (aubio stays the primary source when
// already filled), so the two analyzers don't fight over the column.
func (a *EssentiaAnalyzer) analyze(ctx context.Context, p pendingTrack) error {
	out := filepath.Join(a.tmpDir, "ess-"+p.id+".json")
	defer os.Remove(out)

	// nice: фоновый пакетный анализ (на большой библиотеке — недели) не должен
	// отбирать CPU у API и соседей по хосту (тот же принцип, что у RG/конвертации).
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", a.extractor, p.path, out)
	if o, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extractor: %w [%s]", err, truncate(string(o), 200))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return fmt.Errorf("read sig: %w", err)
	}
	var sig essSig
	if err := json.Unmarshal(raw, &sig); err != nil {
		return fmt.Errorf("parse sig: %w", err)
	}

	key := strings.TrimSpace(sig.Tonal.KeyKey)
	scale := strings.TrimSpace(strings.ToLower(sig.Tonal.KeyScale))
	var bpm *int
	if sig.Rhythm.Bpm >= 30 && sig.Rhythm.Bpm <= 300 {
		v := int(sig.Rhythm.Bpm + 0.5)
		bpm = &v
	}

	// COALESCE bpm: не перетираем уже посчитанный aubio-BPM.
	_, err = a.pool.Exec(ctx, `
		UPDATE tracks SET
			danceability = $2,
			music_key = NULLIF($3, ''),
			music_scale = NULLIF($4, ''),
			replay_gain = $5,
			dynamic_complexity = $6,
			bpm = COALESCE(bpm, $7),
			descriptors_analyzed_at = now(),
			updated_at = now()
		WHERE id = $1`,
		p.id, sig.Rhythm.Danceability, key, scale,
		sig.Metadata.AudioProperties.ReplayGain, sig.Lowlevel.DynamicComplexity, bpm)
	if err != nil {
		return fmt.Errorf("update descriptors: %w", err)
	}
	return nil
}
