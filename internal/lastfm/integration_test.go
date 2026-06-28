//go:build integration

package lastfm

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dsn = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

func TestScrobbleOfflineQueueAndFlush(t *testing.T) {
	if m, err := migrate.New("file://../../migrations", dsn); err != nil {
		t.Fatalf("migrator: %v", err)
	} else if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("migrate: %v", err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Skipf("postgres unreachable: %v", err)
	}
	defer pool.Close()
	pool.Exec(ctx, `TRUNCATE lastfm_pending_scrobbles, tracks, artists, users RESTART IDENTITY CASCADE`)

	var uid, aid, trackID string
	pool.QueryRow(ctx, `INSERT INTO users (username,password_hash,role,is_active) VALUES ('u','h','user',true) RETURNING id`).Scan(&uid)
	pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Pink Floyd') RETURNING id`).Scan(&aid)
	pool.QueryRow(ctx, `INSERT INTO tracks (path,title,artist_id,duration_seconds) VALUES ('/m/time.flac','Time',$1,400) RETURNING id`, aid).Scan(&trackID)

	// Mock Last.fm: scrobble fails (500) until `up` flips to true.
	var up atomic.Bool
	var scrobbleCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("method") == "track.scrobble" {
			scrobbleCalls.Add(1)
			if !up.Load() {
				w.WriteHeader(500)
				return
			}
		}
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	client := NewClient("k", "s")
	client.baseURL = srv.URL
	svc := NewService(pool, log, client, "app-secret")
	if err := svc.saveToken(ctx, uid, "SESSION"); err != nil {
		t.Fatal(err)
	}

	// Played 300s of a 400s track → should scrobble; server is down → queued.
	svc.MaybeScrobble(ctx, uid, trackID, 300, time.Now().Add(-5*time.Minute))

	var pending int
	pool.QueryRow(ctx, `SELECT count(*) FROM lastfm_pending_scrobbles WHERE failed=false`).Scan(&pending)
	if pending != 1 {
		t.Fatalf("expected 1 queued scrobble after failure, got %d", pending)
	}

	// Server recovers → flush clears the queue.
	up.Store(true)
	svc.flushPending(ctx)
	pool.QueryRow(ctx, `SELECT count(*) FROM lastfm_pending_scrobbles`).Scan(&pending)
	if pending != 0 {
		t.Errorf("expected queue drained after recovery, got %d", pending)
	}
	if scrobbleCalls.Load() < 2 {
		t.Errorf("expected at least 2 scrobble attempts (fail + flush), got %d", scrobbleCalls.Load())
	}
}

func TestGetSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"session":{"name":"u","key":"SK-123"}}`))
	}))
	defer srv.Close()
	c := NewClient("k", "s")
	c.baseURL = srv.URL
	sk, err := c.GetSession(context.Background(), "req-token")
	if err != nil || sk != "SK-123" {
		t.Fatalf("GetSession = %q, %v", sk, err)
	}
}
