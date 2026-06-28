package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnsureListeningPartitions creates the current and next month partitions for
// listening_events if they don't exist (idempotent). A DEFAULT partition created
// in migration 000009 catches anything outside the pre-created range.
func EnsureListeningPartitions(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	months := []time.Time{
		time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC),
	}
	months = append(months, months[0].AddDate(0, 1, 0)) // next month

	for _, start := range months {
		end := start.AddDate(0, 1, 0)
		name := fmt.Sprintf("listening_events_%04d_%02d", start.Year(), int(start.Month()))
		// Skip if a partition for this range already exists (covers the manually
		// created 2025–2029 partitions and earlier runs).
		stmt := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS %s PARTITION OF listening_events FOR VALUES FROM ('%s') TO ('%s')`,
			name, start.Format("2006-01-02"), end.Format("2006-01-02"))
		if _, err := pool.Exec(ctx, stmt); err != nil {
			// A range already covered by the DEFAULT partition or an existing one
			// raises an error; treat "already exists/overlaps" as benign.
			return fmt.Errorf("create partition %s: %w", name, err)
		}
	}
	return nil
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
