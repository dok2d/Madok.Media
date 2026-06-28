//go:build integration

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/dok/streaming-media-service/internal/auth"
	"github.com/dok/streaming-media-service/internal/config"
	"github.com/dok/streaming-media-service/internal/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dsn = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

type env struct {
	srv                *httptest.Server
	pool               *pgxpool.Pool
	adminTok, userTok  string
	trackID            string
}

func setup(t *testing.T) *env {
	t.Helper()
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
	pool.Exec(ctx, `TRUNCATE failed_files, tracks, artists, sessions, users RESTART IDENTITY CASCADE`)

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ss := auth.NewSessionStore(pool, log, time.Hour)
	e := &env{pool: pool}
	mk := func(name, role string) string {
		var id string
		pool.QueryRow(ctx, `INSERT INTO users (username,password_hash,role,is_active) VALUES ($1,'h',$2,true) RETURNING id`, name, role).Scan(&id)
		tok, _ := ss.Create(ctx, id, "t", "127.0.0.1")
		return tok
	}
	e.adminTok = mk("admin", "admin")
	e.userTok = mk("bob", "user")

	pool.QueryRow(ctx, `INSERT INTO tracks (path,title,is_identified) VALUES ('/m/x.flac','Untitled',false) RETURNING id`).Scan(&e.trackID)
	pool.Exec(ctx, `INSERT INTO failed_files (path, media_type, error) VALUES ('/m/bad.flac','audio','corrupt')`)

	h := auth.NewHandler(auth.NewUserStore(pool, log), ss, auth.NewInviteStore(pool, log, time.Hour),
		auth.NewSettingsStore(pool, log), middleware.NewRateLimiter(log, 100, 100, 1000, 5, time.Minute), log, &config.Config{})
	store := NewStore(pool, log, "")
	r := chi.NewRouter()
	r.Group(func(ar chi.Router) {
		ar.Use(h.RequireAuth)
		ar.Use(h.RequireAdmin)
		store.Routes(ar)
	})
	e.srv = httptest.NewServer(r)
	t.Cleanup(func() { e.srv.Close(); pool.Close() })
	return e
}

func (e *env) req(t *testing.T, method, path, tok string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	r.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	var m map[string]any
	json.NewDecoder(resp.Body).Decode(&m)
	resp.Body.Close()
	return resp, m
}

func TestAdminAccessControl(t *testing.T) {
	e := setup(t)
	resp, _ := e.req(t, "GET", "/api/v1/admin/dashboard", e.userTok, nil)
	if resp.StatusCode != 403 {
		t.Fatalf("non-admin should get 403, got %d", resp.StatusCode)
	}
	resp, _ = e.req(t, "GET", "/api/v1/admin/dashboard", e.adminTok, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("admin dashboard: %d", resp.StatusCode)
	}
}

func TestDashboardAndFailedFiles(t *testing.T) {
	e := setup(t)
	_, d := e.req(t, "GET", "/api/v1/admin/dashboard", e.adminTok, nil)
	if int(d["users"].(float64)) != 2 {
		t.Errorf("users = %v, want 2", d["users"])
	}
	if int(d["failed_files"].(float64)) != 1 {
		t.Errorf("failed_files = %v, want 1", d["failed_files"])
	}
	if int(d["unidentified"].(float64)) != 1 {
		t.Errorf("unidentified = %v, want 1", d["unidentified"])
	}

	_, ff := e.req(t, "GET", "/api/v1/admin/failed-files", e.adminTok, nil)
	list, _ := ff["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("failed list = %d, want 1", len(list))
	}
	id := list[0].(map[string]any)["id"].(string)

	e.req(t, "POST", "/api/v1/admin/failed-files/"+id+"/ignore", e.adminTok, nil)
	_, ff2 := e.req(t, "GET", "/api/v1/admin/failed-files", e.adminTok, nil)
	if l, _ := ff2["data"].([]any); len(l) != 0 {
		t.Errorf("ignored file should drop from active list, got %d", len(l))
	}
	_, ffAll := e.req(t, "GET", "/api/v1/admin/failed-files?all=true", e.adminTok, nil)
	if l, _ := ffAll["data"].([]any); len(l) != 1 {
		t.Errorf("?all=true should include ignored, got %d", len(l))
	}
}

func TestPatchUnidentifiedTrack(t *testing.T) {
	e := setup(t)
	resp, _ := e.req(t, "PATCH", "/api/v1/admin/tracks/"+e.trackID, e.adminTok, map[string]any{
		"title": "Real Title", "artist": "Real Artist", "album": "Real Album", "year": 2001,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("patch track: %d", resp.StatusCode)
	}
	var title string
	var identified bool
	e.pool.QueryRow(context.Background(), `SELECT title, is_identified FROM tracks WHERE id=$1`, e.trackID).Scan(&title, &identified)
	if title != "Real Title" || !identified {
		t.Errorf("after patch: title=%q identified=%v", title, identified)
	}
	// Unidentified list should now be empty.
	_, u := e.req(t, "GET", "/api/v1/admin/unidentified", e.adminTok, nil)
	if l, _ := u["data"].([]any); len(l) != 0 {
		t.Errorf("track should no longer be unidentified, got %d", len(l))
	}
}
