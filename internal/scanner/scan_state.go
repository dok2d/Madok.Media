package scanner

import (
	"context"
	"database/sql"
)

// persistScanState saves the current scan progress to the DB so that a restart can resume.
func (e *Engine) persistScanState(ctx context.Context, rootName string, running bool, pct float32) error {
	if !running && e.lastIncAt.IsZero() && e.lastFullAt.IsZero() {
		return nil // nothing meaningful to save
	}

	var lastFull sql.NullTime
	if e.lastFullAt.IsZero() {
		lastFull = sql.NullTime{Valid: false}
	} else {
		lastFull = sql.NullTime{Time: e.lastFullAt, Valid: true}
	}
	var lastInc sql.NullTime
	if e.lastIncAt.IsZero() {
		lastInc = sql.NullTime{Valid: false}
	} else {
		lastInc = sql.NullTime{Time: e.lastIncAt, Valid: true}
	}

	_, err := e.pool.Exec(ctx, `
		INSERT INTO scan_state (id, current_root, is_running, progress_percent, 
			last_full_scan_at, last_incremental_scan_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET
			current_root        = EXCLUDED.current_root,
			is_running          = EXCLUDED.is_running,
			progress_percent    = EXCLUDED.progress_percent,
			last_full_scan_at   = COALESCE(EXCLUDED.last_full_scan_at, scan_state.last_full_scan_at),
			last_incremental_scan_at = COALESCE(EXCLUDED.last_incremental_scan_at, scan_state.last_incremental_scan_at),
			updated_at = now()`,
		rootName, running, pct, lastFull, lastInc,
	)
	return err
}

// loadResumedState checks if there's a pending scan from a previous run and returns the root to resume.
func (e *Engine) loadResumedState(ctx context.Context) (string, bool) {
	var root string
	var running bool
	err := e.pool.QueryRow(ctx, `SELECT current_root, is_running FROM scan_state WHERE id = 1`).Scan(&root, &running)
	if err != nil || !running {
		return "", false
	}
	e.log.Info("found resumed scan state", "root", root, "is_running", running)
	return root, true
}
