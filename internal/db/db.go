package db

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultMigrationsPath = "./migrations"

// DB wraps a pgx connection pool and provides migration support.
type DB struct {
	pool *pgxpool.Pool
	m    *migrate.Migrate
	log  *slog.Logger
}

// New creates a new database instance, initializes the connection pool,
// and applies pending migrations automatically on startup.
func New(ctx context.Context, dsn string, logger *slog.Logger) (*DB, error) {
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}

	// Build connection pool config
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	// Pool sizing — defaults match PostgreSQL recommended values for small/medium deployments
	cfg.MaxConns = int32(envInt("DB_POOL_MAX_CONNS", 25))
	cfg.MinConns = int32(envInt("DB_POOL_MIN_CONNS", 2))
	cfg.MaxConnIdleTime = time.Duration(envInt("DB_POOL_MAX_IDLE_TIME_SEC", 300)) * time.Second
	cfg.MaxConnLifetime = time.Duration(envInt("DB_POOL_MAX_LIFETIME_MIN", 30)) * time.Minute
	cfg.HealthCheckPeriod = time.Duration(envInt("DB_POOL_HEALTH_CHECK_PERIOD_SEC", 30)) * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}

	// Wait for PostgreSQL to accept connections before opening the migrator.
	// With no compose depends_on (podman --requires graph bug), the app can
	// start before postgres finishes its first-boot initdb; retry with backoff
	// instead of crash-looping the container on each restart.
	if err := waitForDB(ctx, pool, logger); err != nil {
		pool.Close()
		return nil, err
	}

	migrationsPath := envOr("MIGRATIONS_PATH", defaultMigrationsPath)
	m, err := migrate.New("file://"+migrationsPath, dsn)
	if err != nil {
		return nil, fmt.Errorf("init migrator: %w", err)
	}

	d := &DB{pool: pool, m: m, log: logger}

	// Apply pending migrations
	if err := d.migrateUp(); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	logger.Info("database connected and migrated", "max_conns", cfg.MaxConns)
	return d, nil
}

// waitForDB blocks until the pool can ping the database or DB_CONNECT_TIMEOUT_SEC
// (default 120s) elapses, retrying every 2s with a per-attempt 5s ping timeout.
func waitForDB(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	timeout := time.Duration(envInt("DB_CONNECT_TIMEOUT_SEC", 120)) * time.Second
	deadline := time.Now().Add(timeout)
	var lastErr error
	for attempt := 1; ; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := pool.Ping(pingCtx)
		cancel()
		if err == nil {
			if attempt > 1 {
				log.Info("database reachable", "attempts", attempt)
			}
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return fmt.Errorf("database unreachable after %s: %w", timeout, lastErr)
		}
		log.Warn("waiting for database", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// Pool returns the underlying pgxpool.Pool.
func (d *DB) Pool() *pgxpool.Pool {
	return d.pool
}

// Ready checks that the database is reachable by performing a lightweight ping.
func (d *DB) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return d.pool.Ping(ctx)
}

// Close shuts down the connection pool gracefully.
func (d *DB) Close() {
	d.pool.Close()
}

// migrateUp applies all pending up-migrations.
func (d *DB) migrateUp() error {
	version, dirty, err := d.m.Version()
	// ErrNoChange means DB is already at the latest version.
	// Any other error on Version() during initial setup may be benign (e.g., no schema_migrations table yet).
	if err != nil && err != migrate.ErrNoChange {
		// If we haven't applied any migrations yet and there's an error,
		// try applying them anyway — golang-migrate creates schema_migrations on first run.
		if version == 0 {
			d.log.Warn("migration version check failed, proceeding with migration attempt",
				"error", err, "current_version", version)
			goto APPLY_UP
		}
		return fmt.Errorf("check migration version: %w", err)
	}

	if dirty {
		return fmt.Errorf("migration %d marked as dirty — manual intervention required", version)
	}

APPLY_UP:
	if err := d.m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("migrate up: %w", err)
	}

	newVer, _, _ := d.m.Version()
	if newVer > 0 {
		d.log.Info("applied migrations", "from", version, "to", newVer)
	} else {
		d.log.Info("no migrations to apply")
	}

	return nil
}

// envOr returns os.Getenv(key) or fallback if empty/missing.
func envOr(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

// envInt returns os.Getenv(key) parsed as int, or fallback.
func envInt(key string, fallback int) int {
	s := os.Getenv(key)
	if s == "" {
		return fallback
	}
	var n int
	fmt.Sscanf(s, "%d", &n)
	if n <= 0 {
		return fallback
	}
	return n
}
