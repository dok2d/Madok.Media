//go:build integration

package streaming

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dsn = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"
const secret = "test-secret"

type stubAuth struct{}

func (stubAuth) Authenticate(r *http.Request) (string, bool) {
	return "user-1", r.Header.Get("Authorization") != ""
}

type senv struct {
	srv   *httptest.Server
	store *Store
	pool  *pgxpool.Pool
}

func setupStreaming(t *testing.T) *senv {
	t.Helper()
	if m, err := migrate.New("file://../../migrations", dsn); err != nil {
		t.Fatalf("migrator: %v", err)
	} else if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		t.Skipf("postgres unreachable: %v", err)
	}
	pool.Exec(context.Background(), `TRUNCATE tracks, movies, video_tracks RESTART IDENTITY CASCADE`)

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	store := NewStore(pool, log, stubAuth{}, secret, t.TempDir(), t.TempDir(), time.Minute)

	r := chi.NewRouter()
	store.Routes(r)
	srv := httptest.NewServer(r)
	t.Cleanup(func() { srv.Close(); pool.Close() })
	return &senv{srv: srv, store: store, pool: pool}
}

func ffmpegOK(t *testing.T) {
	if exec.Command("ffmpeg", "-version").Run() != nil {
		t.Skip("ffmpeg not available")
	}
}

func TestAudioRangeAndAuth(t *testing.T) {
	ffmpegOK(t)
	e := setupStreaming(t)
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.mp3")
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libmp3lame", audio).CombinedOutput(); err != nil {
		t.Fatalf("gen audio: %v (%s)", err, out)
	}
	var id string
	e.pool.QueryRow(context.Background(), `INSERT INTO tracks (path, title) VALUES ($1,'Song') RETURNING id`, audio).Scan(&id)

	// Unauthorized: raw id, no token, no session → 401.
	resp, _ := http.Get(e.srv.URL + "/api/v1/audio/stream/" + id)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no auth: got %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	// Signed token + Range → 206 Partial Content.
	tok := signToken(secret, "audio", id, time.Now().Add(time.Minute))
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/audio/stream/"+tok, nil)
	req.Header.Set("Range", "bytes=0-1023")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("range req: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range request: got %d, want 206", resp.StatusCode)
	}
	if resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Error("missing Accept-Ranges: bytes")
	}
}

func TestHLSGenerateAndGC(t *testing.T) {
	ffmpegOK(t)
	e := setupStreaming(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "movie.mkv")
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc=duration=8:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=8", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", video).CombinedOutput(); err != nil {
		t.Fatalf("gen video: %v (%s)", err, out)
	}
	var id string
	e.pool.QueryRow(context.Background(), `INSERT INTO movies (path, title) VALUES ($1,'Movie') RETURNING id`, video).Scan(&id)

	tok := signToken(secret, "video", id, time.Now().Add(time.Minute))
	resp, err := http.Get(e.srv.URL + "/api/v1/video/hls/" + tok + "/index.m3u8")
	if err != nil {
		t.Fatalf("hls index: %v", err)
	}
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(buf[:n]), "seg0.ts") {
		t.Fatalf("hls index: status %d body %q", resp.StatusCode, string(buf[:n]))
	}

	// First segment should be retrievable.
	resp, _ = http.Get(e.srv.URL + "/api/v1/video/hls/" + tok + "/seg0.ts")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("segment: got %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	hlsDir := filepath.Join(e.store.hls.baseDir, id)
	if _, err := os.Stat(hlsDir); err != nil {
		t.Fatalf("hls dir missing: %v", err)
	}

	// GC: age the session and collect.
	e.store.hls.mu.Lock()
	e.store.hls.sessions[id].lastAccess = time.Now().Add(-10 * time.Minute)
	e.store.hls.mu.Unlock()
	e.store.hls.collect()
	if _, err := os.Stat(hlsDir); !os.IsNotExist(err) {
		t.Errorf("hls dir should be garbage-collected after idle timeout")
	}
}

func TestSubtitleSrtToVtt(t *testing.T) {
	ffmpegOK(t)
	e := setupStreaming(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "movie.mkv")
	exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc=duration=2:size=320x240:rate=5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", video).Run()
	srt := filepath.Join(dir, "movie.en.srt")
	os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello world\n"), 0644)

	var id string
	e.pool.QueryRow(context.Background(), `INSERT INTO movies (path, title) VALUES ($1,'Movie') RETURNING id`, video).Scan(&id)

	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/video/subtitles/movie/"+id+"/ext-movie.en.srt.vtt", nil)
	req.Header.Set("Authorization", "Bearer x")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("subtitle req: %v", err)
	}
	body := make([]byte, 4096)
	n, _ := resp.Body.Read(body)
	resp.Body.Close()
	out := string(body[:n])
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(out, "WEBVTT") {
		t.Fatalf("expected WEBVTT, got status %d body %q", resp.StatusCode, out)
	}
	if !strings.Contains(out, "01.000") || !strings.Contains(out, "03.000") || !strings.Contains(out, "Hello world") {
		t.Errorf("srt→vtt lost timing/text: %q", out)
	}
}
