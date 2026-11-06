package scanner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// ReassignPath re-parses the catalog rows under a directory IN PLACE after its
// section assignment changed — no rescan, no ffprobe, no cross-table moves. For
// each video_item it re-resolves the section and re-runs that section's parser
// (recomputing container/ordinal); audio tracks just get their section_id
// retagged. Items that fall out of every section are soft-deleted. Scoped to the
// folder, so a video move never touches unrelated audio and vice-versa.
func (e *Engine) ReassignPath(ctx context.Context, dir string) error {
	e.setSections(e.loadSectionDirs(ctx))
	like := escapeLike(dir) + "/%"

	// ── Video items ──
	rows, err := e.pool.Query(ctx, `SELECT id, path FROM video_item WHERE path = $1 OR path LIKE $2 ESCAPE '\'`, dir, like)
	if err != nil {
		return fmt.Errorf("reassign: load video items: %w", err)
	}
	type vi struct{ id, path string }
	var items []vi
	for rows.Next() {
		var v vi
		if err := rows.Scan(&v.id, &v.path); err == nil {
			items = append(items, v)
		}
	}
	rows.Close()

	for i, v := range items {
		sec := e.sectionFor(v.path)
		if sec == nil || sec.domain != "video" {
			// No longer in a video section → hide it.
			_, _ = e.pool.Exec(ctx, `UPDATE video_item SET deleted_at = now(), updated_at = now() WHERE id = $1`, v.id)
			continue
		}
		// The query includes soft-deleted rows so an item hidden by a previous
		// section change can come back — but never one whose FILE is gone: that
		// row was hidden by the scanner and would reappear as a dead entry.
		if _, serr := os.Stat(filepath.FromSlash(v.path)); serr != nil {
			continue
		}
		pv := ParseVideo(sec.parser, v.path, sec.path)
		containerID, cerr := e.upsertContainers(ctx, sec.sectionID, pv.Containers)
		if cerr != nil {
			e.log.Warn("reassign: container upsert failed", "path", v.path, "error", cerr)
			continue
		}
		if _, err := e.pool.Exec(ctx, `
			UPDATE video_item SET section_id = $2, container_id = $3, ordinal = $4,
				deleted_at = NULL, updated_at = now() WHERE id = $1`,
			v.id, sec.sectionID, containerID, pv.Ordinal); err != nil {
			e.log.Warn("reassign: item update failed", "path", v.path, "error", err)
		}
		if len(items) > 0 {
			e.mu.Lock()
			e.progress = float32(i+1) / float32(len(items)) * 100.0
			e.mu.Unlock()
		}
	}

	// ── Audio tracks: retag section_id scoped to this folder ── only to MUSIC
	// sections (a video folder must not pull audio out of the catalog), with the
	// nested dir LIKE escaped.
	if _, err := e.pool.Exec(ctx, `
		UPDATE tracks t SET section_id = (
			SELECT sd.section_id FROM section_dirs sd
			JOIN sections sec ON sec.id = sd.section_id AND sec.domain = 'music'
			WHERE t.path LIKE `+escapedDirPrefix+`
			ORDER BY length(sd.path) DESC LIMIT 1
		) WHERE t.path = $1 OR t.path LIKE $2 ESCAPE '\'`, dir, like); err != nil {
		e.log.Warn("reassign: track retag failed", "error", err)
	}

	e.cleanOrphanContainers(ctx)
	return nil
}

// cleanOrphanContainers removes containers that hold neither items nor child
// containers (left behind after a re-parse moved items elsewhere).
func (e *Engine) cleanOrphanContainers(ctx context.Context) {
	// Iterate bottom-up a few times so multi-level orphans collapse.
	for i := 0; i < 4; i++ {
		tag, err := e.pool.Exec(ctx, `
			DELETE FROM video_container c
			WHERE NOT EXISTS (SELECT 1 FROM video_item vi WHERE vi.container_id = c.id AND vi.deleted_at IS NULL)
			  AND NOT EXISTS (SELECT 1 FROM video_container ch WHERE ch.parent_id = c.id)`)
		if err != nil || tag.RowsAffected() == 0 {
			return
		}
	}
}

// DirInfo summarises a directory for the admin tree's info panel: how many
// audio/video files are on disk under it (recursively, honouring .empty/hidden)
// and how many are already indexed in the DB, plus its current section.
type DirInfo struct {
	AudioFiles   int     `json:"audio_files"`
	AudioIndexed int     `json:"audio_indexed"`
	VideoFiles   int     `json:"video_files"`
	VideoIndexed int     `json:"video_indexed"`
	SectionID    *string `json:"section_id"`
}

func (e *Engine) DirInfo(ctx context.Context, dir string) (DirInfo, error) {
	var di DirInfo
	if !e.UnderAnyRoot(dir) {
		return di, fmt.Errorf("path outside media roots")
	}
	// On-disk counts (reuses the .empty/hidden-aware walker).
	files, err := walkWithEmptyFilter(dir, e.log)
	if err != nil {
		return di, err
	}
	for _, f := range files {
		if isAudioFile(f.Path) {
			di.AudioFiles++
		} else if isVideoFile(f.Path) {
			di.VideoFiles++
		}
	}
	// Indexed counts. Clean to slash form (no trailing slash) so it matches the
	// normalized section_dirs.path written by adminSetSectionDir.
	p := filepath.ToSlash(filepath.Clean(dir))
	like := escapeLike(p) + "/%"
	_ = e.pool.QueryRow(ctx,
		`SELECT count(*) FROM tracks WHERE deleted_at IS NULL AND (path=$1 OR path LIKE $2 ESCAPE '\')`,
		p, like).Scan(&di.AudioIndexed)
	_ = e.pool.QueryRow(ctx,
		`SELECT count(*) FROM video_item WHERE deleted_at IS NULL AND (path=$1 OR path LIKE $2 ESCAPE '\')`,
		p, like).Scan(&di.VideoIndexed)
	// Current section assignment (exact dir).
	var sid string
	if err := e.pool.QueryRow(ctx, `SELECT section_id::text FROM section_dirs WHERE path=$1`, p).Scan(&sid); err == nil {
		di.SectionID = &sid
	}
	return di, nil
}

// ReindexSectionAsync re-parses every directory assigned to a section in the
// background — used when a section's parser changes so already-indexed items get
// regrouped under the new structure. No-op if a scan/move is running.
func (e *Engine) ReindexSectionAsync(parent context.Context, sectionID string) bool {
	e.mu.Lock()
	if e.isRunning {
		e.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	e.isRunning = true
	e.currentRoot = "перенос"
	e.progress = 0
	e.scanCancel = cancel
	e.mu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			e.mu.Lock()
			e.isRunning = false
			e.currentRoot = ""
			e.progress = 100.0
			e.scanCancel = nil
			e.mu.Unlock()
			_ = e.persistScanState(context.WithoutCancel(ctx), "", false, 100.0)
		}()
		rows, err := e.pool.Query(ctx, `SELECT path FROM section_dirs WHERE section_id=$1`, sectionID)
		if err != nil {
			e.log.Error("reindex section: load dirs", "error", err)
			return
		}
		var dirs []string
		for rows.Next() {
			var p string
			if rows.Scan(&p) == nil {
				dirs = append(dirs, p)
			}
		}
		rows.Close()
		for _, d := range dirs {
			if err := e.ReassignPath(ctx, d); err != nil {
				e.log.Error("reindex section: reassign", "dir", d, "error", err)
			}
		}
	}()
	return true
}

// ReassignPathAsync runs ReassignPath as a background job, surfacing progress via
// the scan status so the admin UI can show it. No-op if a scan/move is running.
func (e *Engine) ReassignPathAsync(parent context.Context, dir string) bool {
	e.mu.Lock()
	if e.isRunning {
		e.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	e.isRunning = true
	e.currentRoot = "перенос"
	e.progress = 0
	e.scanCancel = cancel
	e.mu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			e.mu.Lock()
			e.isRunning = false
			e.currentRoot = ""
			e.progress = 100.0
			e.scanCancel = nil
			e.mu.Unlock()
			_ = e.persistScanState(context.WithoutCancel(ctx), "", false, 100.0)
		}()
		if err := e.ReassignPath(ctx, dir); err != nil {
			e.log.Error("reassign failed", "dir", dir, "error", err)
		}
	}()
	return true
}
