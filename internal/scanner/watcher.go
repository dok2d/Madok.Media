package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watcher watches the media roots with inotify (via fsnotify) and applies
// point updates to individual files, avoiding a full rescan. The periodic scan
// in the engine remains the fallback for missed events / network filesystems
// (SPEC §4, scanner task 11).
type Watcher struct {
	engine   *Engine
	fsw      *fsnotify.Watcher
	log      *slog.Logger
	debounce time.Duration

	mu     sync.Mutex
	timers map[string]*time.Timer
	// sem bounds concurrent per-file indexing (one ffprobe each): a bulk copy
	// fires one debounce timer per file and used to spawn them all at once.
	sem chan struct{}
}

const watcherConcurrency = 4

// StartWatcher initialises inotify watches on the media roots and processes
// events in the background until ctx is cancelled or the engine stops.
func (e *Engine) StartWatcher(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create fs watcher: %w", err)
	}

	debounce := e.watcherDebounce
	if debounce <= 0 {
		debounce = 2 * time.Second
	}

	w := &Watcher{
		engine:   e,
		fsw:      fsw,
		log:      e.log,
		debounce: debounce,
		timers:   make(map[string]*time.Timer),
		sem:      make(chan struct{}, watcherConcurrency),
	}

	for _, root := range []string{e.cfg.AudioRoot, e.cfg.VideoRoot} {
		if root == "" {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			continue
		}
		// Watch only; existing files are handled by the initial/periodic scan.
		w.addTree(ctx, root, false)
	}

	go w.loop(ctx)
	e.log.Info("inotify watcher started", "debounce", debounce.String())
	return nil
}

// loop dispatches filesystem events.
func (w *Watcher) loop(ctx context.Context) {
	defer w.fsw.Close()
	for {
		select {
		case <-ctx.Done():
			w.cancelTimers()
			return
		case <-w.engine.done:
			w.cancelTimers()
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			w.handle(ctx, ev)
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
			w.log.Warn("inotify error", "error", err)
		}
	}
}

func (w *Watcher) handle(ctx context.Context, ev fsnotify.Event) {
	switch {
	case ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0:
		// File/dir removed or moved away — soft-delete it. fsnotify drops the
		// watch on a removed directory automatically.
		if err := w.engine.markPathDeleted(ctx, ev.Name); err != nil {
			w.log.Warn("inotify mark-deleted failed", "path", ev.Name, "error", err)
		}

	case ev.Op&fsnotify.Create != 0:
		info, err := os.Stat(ev.Name)
		if err != nil {
			return // vanished again already
		}
		if info.IsDir() {
			// New directory (e.g. an album/series folder): watch it and index
			// any files it already contains.
			w.addTree(ctx, ev.Name, true)
			return
		}
		w.schedule(ctx, ev.Name)

	case ev.Op&fsnotify.Write != 0:
		w.schedule(ctx, ev.Name)
	}
}

// schedule debounces processing of a path so a large file copy (many Write
// events) is only indexed once it settles.
func (w *Watcher) schedule(ctx context.Context, path string) {
	if !isAudioFile(path) && !isVideoFile(path) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.timers[path]; ok {
		t.Stop()
	}
	w.timers[path] = time.AfterFunc(w.debounce, func() {
		w.mu.Lock()
		delete(w.timers, path)
		w.mu.Unlock()
		select {
		case w.sem <- struct{}{}:
			defer func() { <-w.sem }()
		case <-ctx.Done():
			return
		}
		if err := w.engine.ScanPath(ctx, path); err != nil {
			w.log.Warn("inotify process failed", "path", path, "error", err)
		}
	})
}

func (w *Watcher) cancelTimers() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range w.timers {
		t.Stop()
	}
	w.timers = make(map[string]*time.Timer)
}

// addTree adds inotify watches to dir and its subdirectories (skipping `.empty`
// subtrees). When processExisting is true, files already present are queued for
// indexing — used when a brand-new directory appears.
func (w *Watcher) addTree(ctx context.Context, root string, processExisting bool) {
	var walk func(dir string)
	walk = func(dir string) {
		if isDirEmpty(dir) {
			return
		}
		if err := w.fsw.Add(dir); err != nil {
			w.log.Warn("inotify add watch failed", "dir", dir, "error", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			full := filepath.Join(dir, ent.Name())
			if ent.IsDir() {
				walk(full)
				continue
			}
			if processExisting {
				w.schedule(ctx, full)
			}
		}
	}
	walk(root)
}
