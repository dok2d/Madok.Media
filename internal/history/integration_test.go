//go:build integration

package history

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
	appdb "github.com/dok/streaming-media-service/internal/db"
	"github.com/dok/streaming-media-service/internal/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dsn = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

type env struct {
	srv     *httptest.Server
	pool    *pgxpool.Pool
	tok     string
	uid     string
	trackID string
	epID    string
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
	pool.Exec(ctx, `TRUNCATE listening_events, resume_positions, video_resume_positions, watched_episodes,
		episodes, seasons, series, tracks, artists, sessions, users RESTART IDENTITY CASCADE`)

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ss := auth.NewSessionStore(pool, log, time.Hour)
	e := &env{pool: pool}
	hash, _ := auth.Hash("password1234")
	pool.QueryRow(ctx, `INSERT INTO users (username,password_hash,role,is_active) VALUES ('u',$1,'user',true) RETURNING id`, hash).Scan(&e.uid)
	e.tok, _ = ss.Create(ctx, e.uid, "t", "127.0.0.1")
	pool.QueryRow(ctx, `INSERT INTO tracks (path,title,duration_seconds) VALUES ('/m/a.flac','A',100) RETURNING id`).Scan(&e.trackID)

	var serID, seaID string
	pool.QueryRow(ctx, `INSERT INTO series (title) VALUES ('S') RETURNING id`).Scan(&serID)
	pool.QueryRow(ctx, `INSERT INTO seasons (series_id, number) VALUES ($1,1) RETURNING id`, serID).Scan(&seaID)
	pool.QueryRow(ctx, `INSERT INTO episodes (season_id,number,path,title) VALUES ($1,1,'/v/e.mkv','E') RETURNING id`, seaID).Scan(&e.epID)

	h := auth.NewHandler(auth.NewUserStore(pool, log), ss, auth.NewInviteStore(pool, log, time.Hour),
		auth.NewSettingsStore(pool, log), middleware.NewRateLimiter(log, 100, 100, 1000, 5, time.Minute), log, &config.Config{})
	store := NewStore(pool, log)
	r := chi.NewRouter()
	r.Group(func(hr chi.Router) {
		hr.Use(h.RequireAuth)
		store.Routes(hr)
	})
	e.srv = httptest.NewServer(r)
	t.Cleanup(func() { e.srv.Close(); pool.Close() })
	return e
}

func (e *env) req(t *testing.T, method, path string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	r.Header.Set("Authorization", "Bearer "+e.tok)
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

func TestListeningLifecycle(t *testing.T) {
	e := setup(t)
	_, m := e.req(t, "POST", "/api/v1/events/listening/start", map[string]any{"track_id": e.trackID, "context_type": "album"})
	eid, _ := m["event_id"].(string)
	if eid == "" {
		t.Fatal("no event id")
	}
	e.req(t, "PATCH", "/api/v1/events/listening/"+eid, map[string]any{"played_seconds": 50})
	e.req(t, "PATCH", "/api/v1/events/listening/"+eid+"/complete", map[string]any{"played_seconds": 95})

	var played float64
	var completed bool
	e.pool.QueryRow(context.Background(), `SELECT played_seconds, completed FROM listening_events WHERE id=$1`, eid).Scan(&played, &completed)
	if played != 95 || !completed {
		t.Errorf("after complete: played=%v completed=%v (want 95/true)", played, completed)
	}
}

func TestAudioResumeRoundTrip(t *testing.T) {
	e := setup(t)
	e.req(t, "PUT", "/api/v1/users/me/resume/audio", map[string]any{
		"queue": []map[string]string{{"track_id": e.trackID}}, "active_index": 0, "position_seconds": 42,
	})
	_, m := e.req(t, "GET", "/api/v1/users/me/resume/audio", nil)
	if int(m["active_index"].(float64)) != 0 || m["position_seconds"].(float64) != 42 {
		t.Errorf("resume audio mismatch: %v", m)
	}
}

func TestVideoResumeAndWatched(t *testing.T) {
	e := setup(t)
	e.req(t, "PUT", "/api/v1/users/me/resume/video/episode/"+e.epID, map[string]any{"position_seconds": 120})
	_, m := e.req(t, "GET", "/api/v1/users/me/resume/video/episode/"+e.epID, nil)
	if m["position_seconds"].(float64) != 120 {
		t.Errorf("video resume = %v, want 120", m["position_seconds"])
	}
	resp, _ := e.req(t, "POST", "/api/v1/episodes/"+e.epID+"/watched", map[string]any{"position_seconds": 1400})
	if resp.StatusCode != 200 {
		t.Fatalf("watched: %d", resp.StatusCode)
	}
	var n int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM watched_episodes WHERE user_id=$1 AND episode_id=$2`, e.uid, e.epID).Scan(&n)
	if n != 1 {
		t.Errorf("episode not marked watched")
	}
}

func TestEnsurePartitionsIdempotent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := appdb.EnsureListeningPartitions(ctx, e.pool, time.Now().UTC()); err != nil {
			t.Fatalf("ensure partitions (run %d): %v", i, err)
		}
	}
}
