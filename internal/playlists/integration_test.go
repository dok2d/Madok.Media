//go:build integration

package playlists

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
	srv          *httptest.Server
	pool         *pgxpool.Pool
	tok1, tok2   string
	uid1, uid2   string
	trackID      string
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
	pool.Exec(ctx, `TRUNCATE playlists, playlist_tracks, playlist_shares, tracks, artists, sessions, users RESTART IDENTITY CASCADE`)

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ss := auth.NewSessionStore(pool, log, time.Hour)
	mkUser := func(name string) (string, string) {
		hash, _ := auth.Hash("password1234")
		var id string
		pool.QueryRow(ctx, `INSERT INTO users (username,password_hash,role,is_active) VALUES ($1,$2,'user',true) RETURNING id`, name, hash).Scan(&id)
		tok, _ := ss.Create(ctx, id, "t", "127.0.0.1")
		return id, tok
	}
	e := &env{pool: pool}
	e.uid1, e.tok1 = mkUser("owner")
	e.uid2, e.tok2 = mkUser("other")

	var aid string
	pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Pink Floyd') RETURNING id`).Scan(&aid)
	pool.QueryRow(ctx, `INSERT INTO tracks (path,title,artist_id) VALUES ('/m/time.flac','Time',$1) RETURNING id`, aid).Scan(&e.trackID)

	h := auth.NewHandler(auth.NewUserStore(pool, log), ss, auth.NewInviteStore(pool, log, time.Hour),
		auth.NewSettingsStore(pool, log), middleware.NewRateLimiter(log, 100, 100, 1000, 5, time.Minute), log, &config.Config{})
	store := NewStore(pool, log, nil)
	r := chi.NewRouter()
	r.Group(func(pr chi.Router) {
		pr.Use(h.RequireAuth)
		store.Routes(pr)
	})
	e.srv = httptest.NewServer(r)
	t.Cleanup(func() { e.srv.Close(); pool.Close() })
	return e
}

func (e *env) req(t *testing.T, method, path, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	var m map[string]any
	json.NewDecoder(resp.Body).Decode(&m)
	resp.Body.Close()
	return resp, m
}

func TestPlaylistCRUDAndSharing(t *testing.T) {
	e := setup(t)

	// Create + add track.
	_, m := e.req(t, "POST", "/api/v1/playlists", e.tok1, map[string]any{"name": "Mix"})
	plID, _ := m["id"].(string)
	if plID == "" {
		t.Fatal("create returned no id")
	}
	e.req(t, "POST", "/api/v1/playlists/"+plID+"/tracks", e.tok1, map[string]any{"track_id": e.trackID})

	resp, det := e.req(t, "GET", "/api/v1/playlists/"+plID, e.tok1, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("owner get: %d", resp.StatusCode)
	}
	if tracks, _ := det["tracks"].([]any); len(tracks) != 1 {
		t.Errorf("expected 1 track, got %v", det["tracks"])
	}

	// Non-owner cannot see it yet.
	resp, _ = e.req(t, "GET", "/api/v1/playlists/"+plID, e.tok2, nil)
	if resp.StatusCode != 404 {
		t.Errorf("unshared playlist visible to other user: %d", resp.StatusCode)
	}

	// Share with user2.
	e.req(t, "POST", "/api/v1/playlists/"+plID+"/share", e.tok1, map[string]any{"user_ids": []string{e.uid2}})
	_, list2 := e.req(t, "GET", "/api/v1/playlists", e.tok2, nil)
	data, _ := list2["data"].([]any)
	if len(data) != 1 {
		t.Errorf("shared playlist not visible to recipient: %v", list2["data"])
	}
	// Recipient cannot delete.
	resp, _ = e.req(t, "DELETE", "/api/v1/playlists/"+plID, e.tok2, nil)
	if resp.StatusCode != 403 {
		t.Errorf("recipient delete should be 403, got %d", resp.StatusCode)
	}

	// Dislike-from-playlist analogue: remove track from playlist.
	e.req(t, "DELETE", "/api/v1/playlists/"+plID+"/tracks/"+e.trackID, e.tok1, nil)
	_, det2 := e.req(t, "GET", "/api/v1/playlists/"+plID, e.tok1, nil)
	if tracks, _ := det2["tracks"].([]any); len(tracks) != 0 {
		t.Errorf("track not removed from playlist: %v", det2["tracks"])
	}

	// Owner deletes.
	resp, _ = e.req(t, "DELETE", "/api/v1/playlists/"+plID, e.tok1, nil)
	if resp.StatusCode != 200 {
		t.Errorf("owner delete: %d", resp.StatusCode)
	}
}

func TestImportExport(t *testing.T) {
	e := setup(t)
	_, m := e.req(t, "POST", "/api/v1/playlists/import", e.tok1, map[string]any{
		"name": "Imported", "format": "txt", "content": "Pink Floyd - Time\nUnknown - Nope",
	})
	if int(m["matched"].(float64)) != 1 {
		t.Errorf("expected 1 matched, got %v", m["matched"])
	}
	if un, _ := m["unmatched"].([]any); len(un) != 1 {
		t.Errorf("expected 1 unmatched, got %v", m["unmatched"])
	}
	plID, _ := m["playlist_id"].(string)

	// Export round-trip contains the matched line.
	r, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/playlists/"+plID+"/export?format=txt", nil)
	r.Header.Set("Authorization", "Bearer "+e.tok1)
	resp, _ := http.DefaultClient.Do(r)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("export content-type = %q", resp.Header.Get("Content-Type"))
	}
	if !bytes.Contains(body, []byte("Pink Floyd - Time")) {
		t.Errorf("export missing matched line: %q", body)
	}
}
