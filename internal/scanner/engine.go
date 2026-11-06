package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ──────────────── Configuration ────────────────

type mediaRoot struct {
	Name string
	Path string
}

type Config struct {
	AudioRoot string
	VideoRoot string
	Workers   int           // goroutines for parallel file processing; 0 = runtime.NumCPU()
	Interval  time.Duration // period between scans
}

func (c *Config) validate() error {
	if c.AudioRoot == "" && c.VideoRoot == "" {
		return fmt.Errorf("at least one media root must be configured")
	}
	if c.Workers <= 0 {
		c.Workers = runtime.NumCPU()
	}
	if c.Interval <= 0 {
		c.Interval = time.Hour
	}
	return nil
}

// ──────────────── ScanResult ────────────────

// FileAction describes what the scanner decided to do with a single file.
type FileAction int

const (
	ActionNew     FileAction = iota // brand-new file on disk
	ActionUpdated                   // mtime changed, re-indexed
	ActionSkipped                   // unchanged since last scan
	ActionRenamed                   // matched deleted entry by hash_head
	ActionFailed                    // couldn't read tags/ffprobe data
)

// FileInfo holds metadata about a single scanned file.
type FileInfo struct {
	Path      string
	Size      int64
	MTime     time.Time
	HashHead  []byte // SHA-256 of first ~1 MB, used for rename detection
	Action    FileAction
	Error     string         // non-empty if ActionFailed
	AudioTags *AudioMetadata // populated for audio files
	VideoInfo *VideoInfo     // populated for video files
	Series    *SeriesInfo    // set when path matches series pattern
}

// ──────────────── Engine ────────────────

// Engine orchestrates media scanning: periodic full scans, incremental updates,
// rename detection, and progress tracking.
// CoverSink stores embedded cover art extracted during scanning. *metadata.CoverStore
// satisfies it; kept as an interface to avoid a scanner→metadata import cycle.
type CoverSink interface {
	Generate(id string, src []byte) error
	Has(id string, size int) bool
}

type Engine struct {
	cfg    Config
	pool   *pgxpool.Pool
	log    *slog.Logger
	covers CoverSink // optional; set via SetCoverSink

	mu          sync.Mutex
	isRunning   bool
	currentRoot string // "audio" | "video" or "" when idle
	progress    float32
	lastFullAt  time.Time
	lastIncAt   time.Time
	failedCount int
	scanCancel  context.CancelFunc // cancels the active scan (for Stop endpoint)

	watcherDebounce time.Duration // quiet period before an inotify event is acted on

	// secMu guards noSplit/sections: they're reassigned at scan/reassign start and
	// read concurrently by the inotify watcher's processing path.
	secMu    sync.RWMutex
	noSplit  map[string]bool // artist names never split into multiple (loaded per scan)
	sections []sectionDir    // directory→section assignments (loaded per scan)

	done chan struct{}
}

// NewEngine creates a scanner engine bound to the given DB pool.
func NewEngine(cfg Config, pool *pgxpool.Pool, log *slog.Logger) (*Engine, error) {
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("scanner config: %w", err)
	}
	return &Engine{
		cfg:             cfg,
		pool:            pool,
		log:             log,
		watcherDebounce: 2 * time.Second,
		done:            make(chan struct{}),
	}, nil
}

// SetCoverSink wires the cover store so embedded album art is extracted on scan.
func (e *Engine) SetCoverSink(c CoverSink) { e.covers = c }

// ScanPath indexes a single media file (used by the inotify watcher). It is a
// no-op for non-media files, files under a `.empty` subtree, or paths that no
// longer exist.
func (e *Engine) ScanPath(ctx context.Context, path string) error {
	if !isAudioFile(path) && !isVideoFile(path) {
		return nil
	}
	if hiddenPath(path, e.cfg.AudioRoot, e.cfg.VideoRoot) {
		return nil // ignore dotfiles / hidden directories
	}
	if e.underEmptyMarker(path) {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil
	}
	fi := &FileInfo{Path: path, Size: info.Size(), MTime: info.ModTime()}
	return e.processFile(ctx, fi, true)
}

// markPathDeleted soft-deletes whatever row currently holds the given path.
// A subsequent ScanPath of a moved file matches the soft-deleted row by
// hash_head and is treated as a rename.
func (e *Engine) markPathDeleted(ctx context.Context, path string) error {
	dbPath := filepath.ToSlash(path)
	// Каскад: событие может прийти на КАТАЛОГ (перенос/удаление папки даёт
	// одно inotify-событие на неё, без per-file). Без `LIKE dir/%` вложенные
	// треки/видео оставались «живыми» → дубликаты при реиндексации на новом
	// месте + мёртвые строки (периодического скана-фолбэка нет).
	like := escapeLike(dbPath) + "/%"
	// tracks + video_item are the live catalog tables (movies/episodes are legacy).
	for _, table := range []string{"tracks", "video_item"} {
		if _, err := e.pool.Exec(ctx,
			fmt.Sprintf(`UPDATE %s SET deleted_at=now(), updated_at=now() WHERE (path=$1 OR path LIKE $2 ESCAPE '\') AND deleted_at IS NULL`, table),
			dbPath, like); err != nil {
			return fmt.Errorf("mark deleted in %s: %w", table, err)
		}
	}
	return nil
}

// underEmptyMarker reports whether any ancestor directory (up to the media root)
// contains a `.empty` marker.
func (e *Engine) underEmptyMarker(path string) bool {
	dir := filepath.Dir(path)
	for dir != "." && dir != string(filepath.Separator) {
		if isDirEmpty(dir) {
			return true
		}
		if dir == e.cfg.AudioRoot || dir == e.cfg.VideoRoot {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

// Start begins periodic scanning in a background goroutine.
// Returns immediately; use Stop() to shut down.
func (e *Engine) Start(ctx context.Context) {
	go e.runLoop(ctx)
	e.log.Info("scanner engine started")
}

// Stop signals the engine to finish and exit (called on service shutdown).
func (e *Engine) Stop() {
	e.StopScan()
	close(e.done)
}

// StopScan cancels an in-progress scan without shutting the engine down.
func (e *Engine) StopScan() bool {
	e.mu.Lock()
	cancel := e.scanCancel
	e.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// IsRunning returns whether a scan is currently active.
func (e *Engine) IsRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.isRunning
}

// Status returns a snapshot of the current scan state.
func (e *Engine) Status() ScanStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return ScanStatus{
		IsRunning:             e.isRunning,
		CurrentRoot:           e.currentRoot,
		ProgressPercent:       e.progress,
		LastFullScanAt:        e.lastFullAt,
		LastIncrementalScanAt: e.lastIncAt,
		FailedCount:           e.failedCount,
	}
}

type ScanStatus struct {
	IsRunning             bool      `json:"is_running"`
	CurrentRoot           string    `json:"current_root,omitempty"`
	ProgressPercent       float32   `json:"progress_percent"`
	LastFullScanAt        time.Time `json:"last_full_scan_at"`
	LastIncrementalScanAt time.Time `json:"last_incremental_scan_at"`
	FailedCount           int       `json:"failed_count"`
}

// ──────────────── Background loop ────────────────

func (e *Engine) runLoop(ctx context.Context) {
	// Automatic scanning is disabled: no startup scan and no periodic ticker.
	// The admin adds directories into sections and triggers scans explicitly
	// (POST /api/v1/admin/scan/start), so nothing is indexed without an explicit
	// action. The loop only waits for shutdown.
	e.log.Info("scanner idle (automatic scanning disabled; admin-triggered only)")
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.done:
			return
		}
	}
}

// RunOnce triggers a manual full scan of both roots.
func (e *Engine) RunOnce(ctx context.Context, incremental bool) error {
	return e.runScan(ctx, ScanOpts{Incremental: incremental})
}

// RunScan triggers a manual scan with explicit options (kind/path selection).
func (e *Engine) RunScan(ctx context.Context, opts ScanOpts) error {
	return e.runScan(ctx, opts)
}

// Roots returns the configured media roots (for the directory-picker UI).
func (e *Engine) Roots() []mediaRoot {
	var out []mediaRoot
	if e.cfg.AudioRoot != "" {
		out = append(out, mediaRoot{Name: "audio", Path: e.cfg.AudioRoot})
	}
	if e.cfg.VideoRoot != "" {
		out = append(out, mediaRoot{Name: "video", Path: e.cfg.VideoRoot})
	}
	return out
}

// UnderAnyRoot reports whether path is within a configured media root.
func (e *Engine) UnderAnyRoot(path string) bool {
	return pathUnder(path, e.cfg.AudioRoot) || pathUnder(path, e.cfg.VideoRoot)
}

// BrowseDirs lists immediate subdirectories of dir, restricted to media roots
// (prevents browsing the rest of the container filesystem).
func (e *Engine) BrowseDirs(dir string) ([]string, error) {
	clean := filepath.Clean(dir)
	if !e.UnderAnyRoot(clean) {
		return nil, fmt.Errorf("path outside media roots")
	}
	entries, err := os.ReadDir(clean)
	if err != nil {
		return nil, err
	}
	dirs := []string{}
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") {
			continue
		}
		full := filepath.Join(clean, en.Name())
		if entryIsDir(full, en) {
			dirs = append(dirs, full)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// entryIsDir reports whether a readdir entry is a directory, following one level
// of symlink. os.ReadDir tags a symlinked directory as ModeSymlink, so its
// IsDir() is false — without this a link like "8T -> /mnt/8T/temp" is invisible
// to the browser and never descended into by the scanner. `full` is the entry's
// absolute path (parent joined with name).
func entryIsDir(full string, en os.DirEntry) bool {
	if en.IsDir() {
		return true
	}
	if en.Type()&os.ModeSymlink != 0 {
		if st, err := os.Stat(full); err == nil { // Stat follows the link
			return st.IsDir()
		}
	}
	return false
}

// escapeLike escapes LIKE wildcards so a path is matched literally (ESCAPE '\').
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return s
}

// escapedDirPrefix is the SQL-side equivalent of escapeLike for the column
// sd.path: a LIKE pattern matching rows strictly under that directory, with %, _
// and \ escaped so real folder names (e.g. "Urusei_Yatsura") match literally.
const escapedDirPrefix = `replace(replace(replace(sd.path, '\', '\\'), '%', '\%'), '_', '\_') || '/%' ESCAPE '\'`

// catalogTables holds the path-bearing media tables (all have deleted_at + path).
// Unified model: audio in tracks, all video in video_item (legacy movies/episodes
// were drained by migration 000031 and would only add zeros / miss real rows).
var catalogTables = []string{"tracks", "video_item"}

// CountUnderPath returns how many active catalog rows have a file under dir
// (the dir itself or any nested path). Restricted to media roots.
func (e *Engine) CountUnderPath(ctx context.Context, dir string) (int, error) {
	if !e.UnderAnyRoot(dir) {
		return 0, fmt.Errorf("path outside media roots")
	}
	p := filepath.ToSlash(filepath.Clean(dir))
	like := escapeLike(p) + "/%"
	total := 0
	for _, t := range catalogTables {
		var n int
		if err := e.pool.QueryRow(ctx, fmt.Sprintf(
			`SELECT count(*) FROM %s WHERE deleted_at IS NULL AND (path = $1 OR path LIKE $2 ESCAPE '\')`, t),
			p, like).Scan(&n); err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

// CatalogItem is an editable catalog row under a directory (for the meta editor).
type CatalogItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // track | item
	Path        string `json:"path"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	Genre       string `json:"genre"`
	Year        int    `json:"year"`
	TrackNo     int    `json:"track_no"`
	DiscNo      int    `json:"disc_no"`
	Description string `json:"description"`
}

// ItemsUnderPath returns the editable catalog rows whose file is under dir
// (recursively), with override values already applied for tracks. Media-root only.
func (e *Engine) ItemsUnderPath(ctx context.Context, dir string) ([]CatalogItem, error) {
	if !e.UnderAnyRoot(dir) {
		return nil, fmt.Errorf("path outside media roots")
	}
	p := filepath.ToSlash(filepath.Clean(dir))
	like := escapeLike(p) + "/%"
	out := []CatalogItem{}

	trk, err := e.pool.Query(ctx, `
		SELECT t.id, t.path, COALESCE(o.title,t.title), COALESCE(o.artist,ar.name,''),
			COALESCE(o.album,al.title,''), COALESCE(o.genre,g.name,''),
			COALESCE(o.year,t.year,0), COALESCE(o.track_no,t.track_no,0), COALESCE(o.disc_no,t.disc_no,0)
		FROM tracks t
		LEFT JOIN artists ar ON ar.id=t.artist_id
		LEFT JOIN albums al ON al.id=t.album_id
		LEFT JOIN genres g ON g.id=t.genre_id
		LEFT JOIN track_overrides o ON o.track_id=t.id
		WHERE t.deleted_at IS NULL AND (t.path=$1 OR t.path LIKE $2 ESCAPE '\')
		ORDER BY t.path`, p, like)
	if err != nil {
		return nil, err
	}
	for trk.Next() {
		it := CatalogItem{Kind: "track"}
		if err := trk.Scan(&it.ID, &it.Path, &it.Title, &it.Artist, &it.Album, &it.Genre,
			&it.Year, &it.TrackNo, &it.DiscNo); err != nil {
			trk.Close()
			return nil, err
		}
		out = append(out, it)
	}
	trk.Close()

	vid, err := e.pool.Query(ctx, `
		SELECT id, path, title, COALESCE(year,0), COALESCE(description,'')
		FROM video_item WHERE deleted_at IS NULL AND (path=$1 OR path LIKE $2 ESCAPE '\') ORDER BY path`, p, like)
	if err != nil {
		return nil, err
	}
	for vid.Next() {
		it := CatalogItem{Kind: "item"}
		if err := vid.Scan(&it.ID, &it.Path, &it.Title, &it.Year, &it.Description); err != nil {
			vid.Close()
			return nil, err
		}
		out = append(out, it)
	}
	vid.Close()

	return out, nil
}

// PurgeUnderPath removes catalog rows whose file is under dir (recursively).
// hard=true deletes rows; hard=false soft-deletes (sets deleted_at). Restricted
// to media roots. Returns the number of affected rows.
func (e *Engine) PurgeUnderPath(ctx context.Context, dir string, hard bool) (int64, error) {
	if !e.UnderAnyRoot(dir) {
		return 0, fmt.Errorf("path outside media roots")
	}
	p := filepath.ToSlash(filepath.Clean(dir))
	like := escapeLike(p) + "/%"
	var total int64
	for _, t := range catalogTables {
		var sql string
		if hard {
			sql = fmt.Sprintf(`DELETE FROM %s WHERE path = $1 OR path LIKE $2 ESCAPE '\'`, t)
		} else {
			sql = fmt.Sprintf(`UPDATE %s SET deleted_at=now(), updated_at=now()
				WHERE deleted_at IS NULL AND (path = $1 OR path LIKE $2 ESCAPE '\')`, t)
		}
		tag, err := e.pool.Exec(ctx, sql, p, like)
		if err != nil {
			return total, fmt.Errorf("purge %s: %w", t, err)
		}
		total += tag.RowsAffected()
	}
	// Video containers left empty by removed items would otherwise linger.
	e.cleanOrphanContainers(ctx)
	e.log.Info("purged catalog under path", "path", p, "hard", hard, "rows", total)
	return total, nil
}

// hiddenPath reports whether path or any of its components below a media root
// starts with a dot (hidden file/dir).
func hiddenPath(path string, roots ...string) bool {
	p := filepath.ToSlash(filepath.Clean(path))
	for _, root := range roots {
		if root == "" || !pathUnder(p, root) {
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, filepath.ToSlash(filepath.Clean(root))), "/")
		for _, seg := range strings.Split(rel, "/") {
			if strings.HasPrefix(seg, ".") {
				return true
			}
		}
		return false
	}
	// Not under a known root — be conservative and check the base name.
	return strings.HasPrefix(filepath.Base(p), ".")
}

// pathUnder reports whether p is root or lives inside root (slash-normalised).
func pathUnder(p, root string) bool {
	if root == "" {
		return false
	}
	p = filepath.ToSlash(filepath.Clean(p))
	root = filepath.ToSlash(filepath.Clean(root))
	return p == root || strings.HasPrefix(p, strings.TrimRight(root, "/")+"/")
}

// isCatalogEmpty reports whether there is no indexed media yet.
func (e *Engine) isCatalogEmpty(ctx context.Context) bool {
	var exists bool
	err := e.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM tracks)
		    OR EXISTS(SELECT 1 FROM movies)
		    OR EXISTS(SELECT 1 FROM episodes)`).Scan(&exists)
	if err != nil {
		e.log.Warn("could not determine catalog emptiness, assuming full scan", "error", err)
		return true
	}
	return !exists
}

// ──────────────── Core scanning logic ────────────────

// ScanOpts selects what a scan covers. Zero value = full scan of both roots.
type ScanOpts struct {
	Incremental bool
	Kinds       []string // subset of {"audio","video"}; empty = both
	Path        string   // optional subdirectory; only its subtree is scanned
}

func (e *Engine) wantKind(opts ScanOpts, name string) bool {
	if len(opts.Kinds) == 0 {
		return true
	}
	for _, k := range opts.Kinds {
		if k == name {
			return true
		}
	}
	return false
}

func (e *Engine) runScan(parentCtx context.Context, opts ScanOpts) error {
	incremental := opts.Incremental
	// Per-scan cancellable context so the Stop endpoint can interrupt cleanly.
	ctx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	e.mu.Lock()
	if e.isRunning {
		e.mu.Unlock()
		return fmt.Errorf("scan already in progress")
	}
	e.isRunning = true
	e.progress = 0
	e.failedCount = 0
	e.scanCancel = cancel
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		e.isRunning = false
		e.currentRoot = ""
		e.progress = 100.0
		e.scanCancel = nil
		e.mu.Unlock()
		_ = e.persistScanState(parentCtx, "", false, 100.0)
	}()

	e.setNoSplit(e.loadNoSplit(ctx))      // refresh the artist "do not split" exceptions
	e.setSections(e.loadSectionDirs(ctx)) // refresh directory→section assignments
	e.log.Info("scan started", "incremental", incremental, "kinds", opts.Kinds, "path", opts.Path)

	rootDirs := []mediaRoot{
		{Name: "audio", Path: e.cfg.AudioRoot},
		{Name: "video", Path: e.cfg.VideoRoot},
	}

	for _, root := range rootDirs {
		if root.Path == "" || !e.wantKind(opts, root.Name) {
			continue
		}

		// Optionally limit the scan to a subdirectory (must be under this root).
		walkRoot := root.Path
		subdir := false
		if opts.Path != "" {
			if !pathUnder(opts.Path, root.Path) {
				continue // the chosen path doesn't belong to this root
			}
			walkRoot = opts.Path
			subdir = true
		}

		if _, err := os.Stat(walkRoot); os.IsNotExist(err) {
			e.log.Warn("scan path does not exist, skipping", "root", root.Name, "path", walkRoot)
			continue
		}

		files, err := walkWithEmptyFilter(walkRoot, e.log)
		if err != nil {
			return fmt.Errorf("walk %s: %w", walkRoot, err)
		}

		e.mu.Lock()
		e.currentRoot = root.Name
		e.progress = 0
		e.mu.Unlock()
		_ = e.persistScanState(ctx, root.Name, true, 0)

		// Mark files that vanished from disk as deleted BEFORE processing, so a
		// moved file (seen as new below) can match its now-soft-deleted row by
		// hash_head and be treated as a rename. Skip for subdir scans — they must
		// not soft-delete everything outside the chosen subtree.
		if !subdir {
			e.removeDeletedFiles(ctx, root.Name)
		}

		total := len(files)
		e.log.Info("scanning directory", "root", root.Name, "file_count", total)

		var processed int64
		var pmu sync.Mutex

		pool := newWorkerPool(ctx, e.cfg.Workers, func(fi *FileInfo) {
			defer func() {
				if r := recover(); r != nil {
					e.log.Error("worker panic", "file", fi.Path, "recovered", r)
				}
			}()

			err := e.processFile(ctx, fi, incremental)
			if err != nil && fi.Action != ActionFailed {
				fi.Error = err.Error()
				fi.Action = ActionFailed
				e.log.Warn("file processing error", "file", fi.Path, "error", err)
				// Record the failure so it surfaces in the admin list (the extract
				// helpers record their own; this covers any later error, incl. video).
				if ctx.Err() == nil {
					mt := "audio"
					if isVideoFile(fi.Path) {
						mt = "video"
					}
					_ = e.recordFailedFile(ctx, mt, fi.Path, err)
				}
			}

			pmu.Lock()
			processed++
			cur := processed
			pmu.Unlock()

			e.mu.Lock()
			if total > 0 {
				e.progress = (float32(cur) / float32(total)) * 100.0
			}
			if fi.Action == ActionFailed {
				e.failedCount++
			}
			e.mu.Unlock()
		})

		for _, f := range files {
			if !pool.submit(ctx, f) {
				break // context cancelled
			}
		}
		pool.wait()

		if ctx.Err() != nil {
			e.log.Info("scan cancelled", "root", root.Name)
			return ctx.Err()
		}

		_ = e.persistScanState(ctx, root.Name, true, 100.0)
		e.log.Info("scan complete for root", "root", root.Name, "files_processed", processed)
	}

	// Resolve each movie/clip and track to its assigned custom section (nearest
	// assigned ancestor directory) so freshly scanned files land in the right
	// section.
	// Match only within the matching domain (movies→video, tracks→music) so audio
	// under a video-section folder isn't mis-tagged into it (and vice versa), and
	// escape LIKE so a folder name with "_"/"%" matches literally.
	for _, m := range []struct{ tbl, domain string }{{"movies", "video"}, {"tracks", "music"}} {
		if _, err := e.pool.Exec(parentCtx, `
			UPDATE `+m.tbl+` x SET section_id = (
				SELECT sd.section_id FROM section_dirs sd
				JOIN sections sec ON sec.id = sd.section_id AND sec.domain = $1
				WHERE x.path LIKE `+escapedDirPrefix+`
				ORDER BY length(sd.path) DESC
				LIMIT 1
			)`, m.domain); err != nil {
			e.log.Warn("section assignment recompute failed", "table", m.tbl, "error", err)
		}
	}
	// Series have no path of their own — resolve their section from any episode's
	// path, but only to series-type sections (a series folder assigned to a
	// non-series section keeps the default Сериалы).
	if _, err := e.pool.Exec(parentCtx, `
		UPDATE series s SET section_id = (
			SELECT sd.section_id
			FROM episodes e
			JOIN seasons se ON se.id = e.season_id
			JOIN section_dirs sd ON e.path LIKE `+escapedDirPrefix+`
			JOIN sections sec ON sec.id = sd.section_id AND sec.content_type = 'series'
			WHERE se.series_id = s.id
			ORDER BY length(sd.path) DESC
			LIMIT 1
		)`); err != nil {
		e.log.Warn("series section recompute failed", "error", err)
	}

	// Record completion time once per run, keyed on the scan kind.
	e.mu.Lock()
	if incremental {
		e.lastIncAt = time.Now()
	} else {
		e.lastFullAt = time.Now()
	}
	e.mu.Unlock()

	return nil
}

// ──────────────── Directory walking (custom, .empty-aware) ────────────────

// walkWithEmptyFilter walks rootPath manually (filepath.WalkDir is unsuitable
// per SPEC §4.1) and skips any directory subtree that contains a `.empty`
// marker, checking BEFORE reading the directory's contents.
func walkWithEmptyFilter(rootPath string, log *slog.Logger) ([]*FileInfo, error) {
	var files []*FileInfo

	// seen holds resolved real paths already descended into, so a symlink that
	// points back up its own tree (or two links to the same target) can't send
	// the walk into an infinite loop.
	seen := map[string]bool{}

	var walk func(dir string) error
	walk = func(dir string) error {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			real = dir
		}
		if seen[real] {
			return nil // symlink cycle / already visited
		}
		seen[real] = true
		if isDirEmpty(dir) {
			return nil // `.empty` marker → skip the whole subtree
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			// A single unreadable subdirectory (e.g. host filesystem permissions
			// under rootless containers) must not abort the whole library scan —
			// log it and skip that subtree. Only the root being unreadable is fatal.
			if dir == rootPath {
				return fmt.Errorf("read dir %s: %w", dir, err)
			}
			if log != nil {
				log.Warn("skipping unreadable directory", "dir", dir, "error", err)
			}
			return nil
		}
		for _, ent := range entries {
			// Skip hidden entries (dotfiles / dot-directories) entirely.
			if strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			full := filepath.Join(dir, ent.Name())
			if entryIsDir(full, ent) {
				if err := walk(full); err != nil {
					return err
				}
				continue
			}
			info, err := ent.Info()
			if err != nil {
				continue // file vanished between readdir and stat
			}
			if !info.Mode().IsRegular() {
				continue // FIFO/socket/device: os.Open on a pipe blocks the worker forever
			}
			files = append(files, &FileInfo{
				Path:  full,
				Size:  info.Size(),
				MTime: info.ModTime(),
			})
		}
		return nil
	}

	if err := walk(rootPath); err != nil {
		return nil, err
	}
	return files, nil
}

// ──────────────── Worker pool ────────────────

type workerPool struct {
	jobs chan *FileInfo
	wg   sync.WaitGroup
}

// newWorkerPool starts n workers that drain the jobs channel until it is closed
// or the context is cancelled (so a Stop request unwinds promptly).
func newWorkerPool(ctx context.Context, n int, handler func(*FileInfo)) *workerPool {
	wp := &workerPool{jobs: make(chan *FileInfo, n*4)}

	for i := 0; i < n; i++ {
		wp.wg.Add(1)
		go func() {
			defer wp.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case fi, ok := <-wp.jobs:
					if !ok {
						return
					}
					handler(fi)
				}
			}
		}()
	}

	return wp
}

// submit enqueues a file; returns false if the context was cancelled.
func (wp *workerPool) submit(ctx context.Context, f *FileInfo) bool {
	select {
	case <-ctx.Done():
		return false
	case wp.jobs <- f:
		return true
	}
}

// wait closes the queue and blocks until all workers have exited.
func (wp *workerPool) wait() {
	close(wp.jobs)
	wp.wg.Wait()
}
