package metadata

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// rgainFailedTTL — how long a track whose analysis failed is left alone before
// another attempt; without it every playlist open re-decoded the same broken
// files in full.
const rgainFailedTTL = 24 * time.Hour

// RGainAnalyzer fills missing track ReplayGain using ffmpeg's ebur128 filter —
// no optional analyzers required (ffmpeg is already a runtime dependency).
// Without it, libraries ripped without REPLAYGAIN_* tags and without the
// Essentia analyzer (ANALYZERS=none) have NULL gain everywhere, so the players
// have nothing to level and mixed-source playlists jump in loudness.
//
// Работает ПО ТРЕБОВАНИЮ, а не фоновым проходом по всей библиотеке: открытие
// плейлиста ставит его треки без gain в очередь (EnqueueIDs), воркеры считают
// громкость и пишут tracks.replay_gain — ту же колонку, что заполняет
// Essentia; все выборки уже делают COALESCE(replaygain_track, replay_gain),
// так что значения подхватываются следующим же запросом.
type RGainAnalyzer struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	ffmpeg  string
	workers int

	mu        sync.Mutex
	queued    map[string]bool
	failed    map[string]time.Time // track id → last failed attempt
	ch        chan string
	startOnce sync.Once
}

// NewRGainAnalyzer creates an analyzer; workers defaults to 2.
func NewRGainAnalyzer(pool *pgxpool.Pool, log *slog.Logger, workers int) *RGainAnalyzer {
	if workers <= 0 {
		workers = 2
	}
	return &RGainAnalyzer{
		pool: pool, log: log, ffmpeg: "ffmpeg", workers: workers,
		queued: map[string]bool{},
		failed: map[string]time.Time{},
		// Буфер с запасом на несколько больших плейлистов; переполнение не
		// теряет данные — трек снова встанет в очередь при следующем
		// открытии плейлиста.
		ch: make(chan string, 4096),
	}
}

// Available reports whether ffmpeg can be found.
func (a *RGainAnalyzer) Available() bool { return lookable(a.ffmpeg) }

// EnqueueIDs ставит треки в очередь анализа громкости (дёшево, неблокирующе).
// Дубликаты и уже посчитанные треки отсеиваются: повторный вызов на тот же
// плейлист — no-op.
func (a *RGainAnalyzer) EnqueueIDs(ids []string) {
	if len(ids) == 0 || !a.Available() {
		return
	}
	a.startOnce.Do(func() {
		for i := 0; i < a.workers; i++ {
			go a.worker()
		}
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, id := range ids {
		if id == "" || a.queued[id] {
			continue
		}
		if t, ok := a.failed[id]; ok && time.Since(t) < rgainFailedTTL {
			continue // a recently failed file is not re-decoded on every open
		}
		select {
		case a.ch <- id:
			a.queued[id] = true
		default:
			return // очередь полна — остальные догонят следующим открытием
		}
	}
}

func (a *RGainAnalyzer) worker() {
	for id := range a.ch {
		a.processID(id)
		a.mu.Lock()
		delete(a.queued, id)
		a.mu.Unlock()
	}
}

// processID перепроверяет, что gain всё ещё нужен (могли посчитать Essentia
// или второй воркер), и считает его.
func (a *RGainAnalyzer) processID(id string) {
	ctx := context.Background()
	p := pendingTrack{id: id}
	err := a.pool.QueryRow(ctx, `
		SELECT path FROM tracks
		WHERE id = $1 AND deleted_at IS NULL
		  AND replaygain_track IS NULL AND replay_gain IS NULL
		  AND section_id IS NULL`, id).Scan(&p.path)
	if err != nil {
		return // уже посчитан, удалён или не музыка
	}
	if err := a.analyze(ctx, p); err != nil {
		a.log.Warn("replaygain analysis failed", "path", p.path, "error", err)
		a.mu.Lock()
		for k, t := range a.failed { // keep the map bounded
			if time.Since(t) >= rgainFailedTTL {
				delete(a.failed, k)
			}
		}
		a.failed[id] = time.Now()
		a.mu.Unlock()
	}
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
