package scanner

import (
	"context"
	"path/filepath"
	"strings"
)

// sectionDir is a directory → section assignment, with the section's behaviour
// the scanner needs to classify files under it.
type sectionDir struct {
	path        string // absolute directory path (slash form)
	sectionID   string
	contentType string // generic | series | clips (legacy; dropped in phase G)
	domain      string // music | video
	parser      string // flat | movie | series | channel
}

// loadSectionDirs reads the directory→section assignments, longest path first so
// sectionFor can do a nearest-ancestor match.
func (e *Engine) loadSectionDirs(ctx context.Context) []sectionDir {
	rows, err := e.pool.Query(ctx, `
		SELECT sd.path, sd.section_id, se.content_type, se.domain, se.parser
		FROM section_dirs sd JOIN sections se ON se.id = sd.section_id
		ORDER BY length(sd.path) DESC`)
	if err != nil {
		e.log.Warn("load section dirs failed", "error", err)
		return nil
	}
	defer rows.Close()
	var out []sectionDir
	for rows.Next() {
		var d sectionDir
		if err := rows.Scan(&d.path, &d.sectionID, &d.contentType, &d.domain, &d.parser); err != nil {
			continue
		}
		d.path = filepath.ToSlash(d.path)
		out = append(out, d)
	}
	return out
}

// setSections / setNoSplit atomically swap the per-scan caches (held under
// secMu); sectionFor and noSplitMap read them under an RLock so the inotify
// watcher can process files concurrently with a scan/reassign refresh.
func (e *Engine) setSections(s []sectionDir) {
	e.secMu.Lock()
	e.sections = s
	e.secMu.Unlock()
}

func (e *Engine) setNoSplit(m map[string]bool) {
	e.secMu.Lock()
	e.noSplit = m
	e.secMu.Unlock()
}

// noSplitMap returns the "do not split" set, lazily loading it (under the write
// lock) the first time the watcher needs it before any scan has populated it.
func (e *Engine) noSplitMap(ctx context.Context) map[string]bool {
	e.secMu.RLock()
	m := e.noSplit
	e.secMu.RUnlock()
	if m != nil {
		return m
	}
	e.secMu.Lock()
	defer e.secMu.Unlock()
	if e.noSplit == nil {
		e.noSplit = e.loadNoSplit(ctx)
	}
	return e.noSplit
}

// sectionFor returns the nearest assigned section directory for a file path
// (longest matching ancestor), or nil if none. The returned pointer is into a
// snapshot backing array that setSections never mutates in place, so it stays
// valid after the lock is released.
func (e *Engine) sectionFor(path string) *sectionDir {
	p := filepath.ToSlash(path)
	e.secMu.RLock()
	defer e.secMu.RUnlock()
	for i := range e.sections {
		base := strings.TrimRight(e.sections[i].path, "/")
		if p == base || strings.HasPrefix(p, base+"/") {
			return &e.sections[i]
		}
	}
	return nil
}

// musicSectionFor returns the id of the music section owning this path, or "" if
// the path is unassigned or belongs to a video section. Used to tag tracks into
// custom music sections (audiobooks/podcasts/clips) so they stay out of the
// catalog; catalog tracks keep section_id NULL.
func (e *Engine) musicSectionFor(path string) string {
	if sec := e.sectionFor(path); sec != nil && sec.domain == "music" {
		return sec.sectionID
	}
	return ""
}
