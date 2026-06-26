package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ──────────────── Configuration ────────────────

type mediaRoot struct {
	Name  string
	Path  string
}

type Config struct {
	AudioRoot string
	VideoRoot string
	Workers   int           // goroutines for parallel file processing; 0 = runtime.NumCPU()
	Interval  time.Duration // period between full scans (note: field name corrected from Inteval)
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
	ActionNew       FileAction = iota // brand-new file on disk
	ActionUpdated                     // mtime changed, re-indexed
	ActionSkipped                     // unchanged since last scan
	ActionRenamed                     // matched deleted entry by hash_head
	ActionFailed                      // couldn't read tags/ffprobe data
)

// FileInfo holds metadata about a single scanned file.
type FileInfo struct {
	Path     string
	Size     int64
	MTime    time.Time
	HashHead []byte      // SHA-256 of first ~1 MB, used for rename detection
	Action   FileAction
	Error    string              // non-empty if ActionFailed
	AudioTags *AudioMetadata     // populated for audio files
	VideoInfo *VideoInfo         // populated for video files
	Series   *SeriesInfo        // set when path matches series pattern
}

// ──────────────── Engine ────────────────

// Engine orchestrates media scanning: periodic full scans, incremental updates,
// rename detection, and progress tracking.
type Engine struct {
	cfg  Config
	pool *pgxpool.Pool
	log  *slog.Logger

	mu          sync.Mutex
	isRunning   bool
	currentRoot string // "audio" | "video" or "" when idle
	progress    float32
	lastFullAt  time.Time
	lastIncAt   time.Time
	failedCount int

	done chan struct{}
}

// NewEngine creates a scanner engine bound to the given DB pool.
func NewEngine(cfg Config, pool *pgxpool.Pool, log *slog.Logger) (*Engine, error) {
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("scanner config: %w", err)
	}
	return &Engine{
		cfg:  cfg,
		pool: pool,
		log:  log,
		done: make(chan struct{}),
	}, nil
}

// Start begins periodic scanning in a background goroutine.
// Returns immediately; use Stop() to shut down.
func (e *Engine) Start(ctx context.Context) {
	go e.runLoop(ctx)
	e.log.Info("scanner engine started")
}

// Stop signals the engine to finish its current work and exit.
func (e *Engine) Stop() {
	close(e.done)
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
	ticker := time.NewTicker(e.cfg.Interval)
	defer ticker.Stop()

	// Initial scan on startup
	if err := e.runScan(ctx, false); err != nil {
		e.log.Error("initial scan failed", "error", err)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.done:
			return
		case t := <-ticker.C:
			e.log.Info("periodic scan triggered", "time", t.Format(time.RFC3339))
			if err := e.runScan(ctx, true); err != nil {
				e.log.Error("periodic scan failed", "error", err)
			}
		}
	}
}

// RunOnce triggers a manual full scan. Used by admin endpoint POST /scan/start.
func (e *Engine) RunOnce(ctx context.Context) error {
	return e.runScan(ctx, false)
}

// ──────────────── Core scanning logic ────────────────

func (e *Engine) runScan(ctx context.Context, incremental bool) error {
	rootDirs := []mediaRoot{
		{Name: "audio", Path: e.cfg.AudioRoot},
		{Name: "video", Path: e.cfg.VideoRoot},
	}

	var allFiles int64

	for _, root := range rootDirs {
		if _, err := os.Stat(root.Path); os.IsNotExist(err) {
			e.log.Warn("media root does not exist, skipping", "root", root.Name)
			continue
		}

		files, err := walkWithEmptyFilter(root.Path)
		if err != nil {
			return fmt.Errorf("walk %s: %w", root.Path, err)
		}

		e.mu.Lock()
		e.isRunning = true
		e.currentRoot = root.Name
		e.progress = 0
		e.failedCount = 0
		e.mu.Unlock()

		total := len(files)
		e.log.Info("scanning directory", "root", root.Name, "file_count", total)

		var processed int64
		mu := sync.Mutex{}

		pool := newWorkerPool(e.cfg.Workers, func(fi *FileInfo) error {
			defer func() {
				if r := recover(); r != nil {
					e.log.Error("worker panic", "file", fi.Path, "recovered", r)
				}
			}()

			err := e.processFile(ctx, fi, incremental)
			if err != nil && (fi.Action == ActionNew || fi.Action == ActionUpdated) {
				fi.Error = err.Error()
				fi.Action = ActionFailed
			}

			mu.Lock()
			processed++
			mu.Unlock()

			e.mu.Lock()
			e.progress = (float32(processed) / float32(total)) * 100.0
			if fi.Action == ActionFailed {
				e.failedCount++
			}
			e.mu.Unlock()

			return err
		})

		for _, f := range files {
			select {
			case <-ctx.Done():
				pool.stop()
				return ctx.Err()
			default:
			}
			pool.submit(f)
		}

		pool.wait()

		e.removeDeletedFiles(ctx, root.Name)

		switch root.Name {
		case "audio":
			e.lastFullAt = time.Now()
		case "video":
			e.lastIncAt = time.Now()
		}

		allFiles += processed

		e.log.Info("scan complete for root", "root", root.Name, "files_processed", allFiles)
	}

	e.mu.Lock()
	e.isRunning = false
	e.currentRoot = ""
	e.progress = 100.0
	e.mu.Unlock()

	return nil
}

// ──────────────── Directory walking (custom, .empty-aware) ────────────────

type walkEntry struct {
	Path string
	IsDir bool
}

func walkWithEmptyFilter(rootPath string) ([]*FileInfo, error) {
	var entries []walkEntry

	err := filepath.WalkDir(rootPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Check parent dirs for `.empty` markers
		dir := filepath.Dir(path)
		for dir != rootPath && dir != "." && dir != "/" {
			if isDirEmpty(dir) {
				return filepath.SkipDir
			}
			parent := filepath.Dir(dir)
			if parent == dir { // reached filesystem root
				break
			}
			dir = parent
		}

		entry := walkEntry{Path: path, IsDir: d.IsDir()}
		entries = append(entries, entry)

		if d.IsDir() {
			return nil // continue walking subdirs
		}
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", rootPath, err)
	}

	files := make([]*FileInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir {
			info, statErr := os.Stat(e.Path)
			if statErr != nil {
				continue // race condition — file disappeared between walk and stat
			}
			files = append(files, &FileInfo{
				Path:  e.Path,
				Size:  info.Size(),
				MTime: info.ModTime(),
			})
		}
	}

	return files, nil
}

// ──────────────── Worker pool ────────────────

type workerPool struct {
	jobs   chan *FileInfo
	wg     sync.WaitGroup
	stopCh chan struct{}
}

func newWorkerPool(n int, handler func(*FileInfo) error) *workerPool {
	wp := &workerPool{
		jobs:   make(chan *FileInfo, n*4),
		stopCh: make(chan struct{}),
	}

	for i := 0; i < n; i++ {
		wp.wg.Add(1)
		go func() {
			defer wp.wg.Done()
			for fi := range wp.jobs {
				handler(fi)
			}
		}()
	}

	return wp
}

func (wp *workerPool) submit(f *FileInfo) {
	select {
	case wp.jobs <- f:
	default:
		// buffer full — block until space available
		wp.jobs <- f
	}
}

func (wp *workerPool) wait() {
	close(wp.jobs)
	wp.wg.Wait()
}

func (wp *workerPool) stop() {
	close(wp.stopCh)
}
