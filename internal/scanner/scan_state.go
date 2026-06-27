package scanner

import (
	"context"
	"database/sql"
)

// persistScanState saves the current scan progress to the singleton scan_state
// row so a restart can tell whether a scan was interrupted.
func (e *Engine) persistScanState(ctx context.Context, rootName string, running bool, pct float32) error {
	e.mu.Lock()
	lastFull := sql.NullTime{Time: e.lastFullAt, Valid: !e.lastFullAt.IsZero()}
	lastInc := sql.NullTime{Time: e.lastIncAt, Valid: !e.lastIncAt.IsZero()}
	e.mu.Unlock()

	var root interface{}
	if rootName != "" {
		root = rootName
	}

	_, err := e.pool.Exec(ctx, `
		INSERT INTO scan_state (id, current_root, is_running, progress_percent,
			last_full_scan_at, last_incremental_scan_at, updated_at)
		VALUES (1, $1, $2, $3, $4, $5, now())
		ON CONFLICT (id) DO UPDATE SET
			current_root             = EXCLUDED.current_root,
			is_running               = EXCLUDED.is_running,
			progress_percent         = EXCLUDED.progress_percent,
			last_full_scan_at        = COALESCE(EXCLUDED.last_full_scan_at, scan_state.last_full_scan_at),
			last_incremental_scan_at = COALESCE(EXCLUDED.last_incremental_scan_at, scan_state.last_incremental_scan_at),
			updated_at               = now()`,
		root, running, pct, lastFull, lastInc,
	)
	return err
}

// loadResumedState reports whether a scan was running when the service last
// stopped, returning the root it was processing.
func (e *Engine) loadResumedState(ctx context.Context) (string, bool) {
	var root sql.NullString
	var running bool
	err := e.pool.QueryRow(ctx, `SELECT current_root, is_running FROM scan_state WHERE id = 1`).Scan(&root, &running)
	if err != nil || !running {
		return "", false
	}
	return root.String, true
}
