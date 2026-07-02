package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnsureListeningPartitions creates monthly partitions for listening_events for
// the current month and the next 12 (idempotent). Creating a year ahead means
// rows normally NEVER land in the DEFAULT partition — once they do, creating
// that month's partition errors ("would be violated by some row") forever and
// everything keeps accumulating unpruned in DEFAULT. If that has already
// happened (e.g. the service was down past a year), adoptFromDefault repairs it
// by moving the rows into a fresh table and attaching it as the partition.
func EnsureListeningPartitions(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= 12; i++ {
		start := first.AddDate(0, i, 0)
		end := start.AddDate(0, 1, 0)
		name := fmt.Sprintf("listening_events_%04d_%02d", start.Year(), int(start.Month()))
		stmt := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS %s PARTITION OF listening_events FOR VALUES FROM ('%s') TO ('%s')`,
			name, start.Format("2006-01-02"), end.Format("2006-01-02"))
		_, err := pool.Exec(ctx, stmt)
		if err == nil {
			continue
		}
		// Rows for this month already sit in the DEFAULT partition — repair.
		if strings.Contains(err.Error(), "default partition") {
			if rerr := adoptFromDefault(ctx, pool, name, start, end); rerr != nil {
				return fmt.Errorf("adopt %s from default partition: %w", name, rerr)
			}
			continue
		}
		return fmt.Errorf("create partition %s: %w", name, err)
	}
	return nil
}

// adoptFromDefault moves one month's rows out of listening_events_default into
// a standalone table and attaches it as the month's partition — all in one
// transaction, so ATTACH's "default must not contain matching rows" check sees
// the already-cleaned default. Postgres creates any missing partition indexes
// on ATTACH automatically.
func adoptFromDefault(ctx context.Context, pool *pgxpool.Pool, name string, start, end time.Time) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	from, to := start.Format("2006-01-02"), end.Format("2006-01-02")
	if _, err := tx.Exec(ctx, fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS %s (LIKE listening_events INCLUDING DEFAULTS INCLUDING CONSTRAINTS)`, name)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(
		`INSERT INTO %s SELECT * FROM listening_events_default
		 WHERE started_at >= '%s' AND started_at < '%s'`, name, from, to)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(
		`DELETE FROM listening_events_default WHERE started_at >= '%s' AND started_at < '%s'`, from, to)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(
		`ALTER TABLE listening_events ATTACH PARTITION %s FOR VALUES FROM ('%s') TO ('%s')`, name, from, to)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RunPartitionMaintenance ensures partitions now and then daily until ctx ends.
func RunPartitionMaintenance(ctx context.Context, pool *pgxpool.Pool, log interface{ Warn(string, ...any) }) {
	if err := EnsureListeningPartitions(ctx, pool, time.Now().UTC()); err != nil {
		log.Warn("partition maintenance failed", "error", err)
	}
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := EnsureListeningPartitions(ctx, pool, time.Now().UTC()); err != nil {
				log.Warn("partition maintenance failed", "error", err)
			}
		}
	}
}
