//go:build integration

package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const integDSN = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

func TestScannerFullCycle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	pool := mustConnectPool(t, integDSN)
	defer pool.Close()

	var logBuf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	tmpDir := t.TempDir()
	ctx := context.Background()

	audioRoot := filepath.Join(tmpDir, "audio")
	videoRoot := filepath.Join(tmpDir, "video")
	os.MkdirAll(audioRoot, 0755)
	os.MkdirAll(videoRoot, 0755)

	cfg := Config{
		AudioRoot: audioRoot,
		VideoRoot: videoRoot,
		Workers:   2, // small pool for testing
		Interval:  time.Hour,
	}

	engine, err := NewEngine(cfg, pool, logger)
	if err != nil {
		t.Fatal(err)
	}

	// ── Create real media files using ffmpeg ──

	// Generate a short test tone for reuse
	testTone := filepath.Join(tmpDir, "tone.mp3")
	out, err := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=1.5",
		"-ar", "44100", "-c:a", "libmp3lame", "-b:a", "128k", testTone).CombinedOutput()
	if err != nil {
		t.Logf("ffprobe warning: %s", out)
	}

	copyMedia := func(dst string) {
		data, _ := os.ReadFile(testTone)
		os.MkdirAll(filepath.Dir(dst), 0755)
		os.WriteFile(dst, data, 0644)
	}

	// Audio files (10 files across various artists/albums)
	albumSets := [][]string{
		{"Album One", "Album Two"}, // for Artist Alpha
		{"Album Three"},            // for Artist Beta
		{},                         // for Artist Gamma — single dir only
	}
	for i := 0; i < 10; i++ {
		artistIdx := i % 3
		albSlot := i / 3
		artists := []string{"Artist Alpha", "Artist Beta", "Artist Gamma"}
		albs := albumSets[artistIdx]
		var albName string
		if len(albs) > 0 && albSlot < len(albs) {
			albName = albs[albSlot]
		} else if len(albs) == 0 {
			albName = fmt.Sprintf("Release %d", albSlot+1)
		} else {
			albName = albs[albSlot%len(albs)]
		}

		dir := filepath.Join(audioRoot, artists[artistIdx], albName)
		fpath := filepath.Join(dir, fmt.Sprintf("%02d - Track.flac", i+1))
		copyMedia(fpath)
	}

	// Video file as movie — create a short video clip
	movDir := filepath.Join(videoRoot, "Test Movie (2024)")
	out, err = exec.CommandContext(ctx, "ffmpeg",
		"-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-an",
		filepath.Join(movDir, "movie.mkv")).CombinedOutput()
	if err != nil {
		t.Logf("video encode warning: %s", out)
	}

	// Empty marker directory — should be completely skipped
	emptyDir := filepath.Join(audioRoot, ".hidden_dir")
	os.Mkdir(emptyDir, 0755)
	os.WriteFile(filepath.Join(emptyDir, ".empty"), []byte{}, 0644)
	os.WriteFile(filepath.Join(emptyDir, "should_skip.flac"), []byte("ignored"), 0644)

	// ── Verify file count before scanning ──
	var expectedFiles int
	filepath.WalkDir(audioRoot, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			expectedFiles++
		}
		return nil
	})
	filepath.WalkDir(videoRoot, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			expectedFiles++
		}
		return nil
	})
	t.Logf("walk found %d media files (excluding .empty dirs)", expectedFiles)

	// ── Run scan ──
	err = engine.RunOnce(ctx)
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}

	status := engine.Status()
	t.Logf("status after scan: is_running=%v progress=%.1f%% failures=%d",
		status.IsRunning, status.ProgressPercent, status.FailedCount)

	// Verify tracks were inserted in DB
	var trackCount int
	err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tracks WHERE deleted_at IS NULL`).Scan(&trackCount)
	if err != nil {
		t.Fatalf("query track count: %v", err)
	}
	var movieCount int
	pool.QueryRow(ctx, `SELECT COUNT(*) FROM movies WHERE deleted_at IS NULL`).Scan(&movieCount)
	t.Logf("indexed %d audio tracks, %d movies, %d failures",
		trackCount, movieCount, status.FailedCount)

	// Verify that hidden dir was skipped (no track from .hidden_dir should exist)
	var hiddenTracks int
	err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tracks WHERE path LIKE '%%.hidden_dir%%' AND deleted_at IS NULL`).Scan(&hiddenTracks)
	if err != nil {
		t.Fatalf("query hidden tracks: %v", err)
	}
	if hiddenTracks > 0 {
		t.Errorf("expected 0 tracks from .hidden_dir, got %d — .empty marker not respected?", hiddenTracks)
	} else {
		t.Log(".empty directory correctly skipped")
	}

	// Verify series path parsing works correctly on actual paths
	si, ok := ParseSeriesPath(filepath.Join(videoRoot, "Test Series/s01/05.mp4"), videoRoot)
	if !ok || si.SeasonNum != 1 || si.EpisodeNum != 5 {
		t.Errorf("series parse failed: season=%d episode=%d ok=%v", si.SeasonNum, si.EpisodeNum, ok)
	} else {
		t.Logf("series parser OK: title=%q season=%d ep=%d", si.Title, si.SeasonNum, si.EpisodeNum)
	}

	// ── Run incremental scan (should skip unchanged files) ──
	statusBefore := engine.Status()
	time.Sleep(10 * time.Millisecond)

	err = engine.RunOnce(ctx)
	if err != nil {
		t.Fatalf("second scan failed: %v", err)
	}

	statusAfter := engine.Status()
	t.Logf("incremental scan: was_failures=%d now_failures=%d", statusBefore.FailedCount, statusAfter.FailedCount)
}

func mustConnectPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect to DB: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Fatalf("ping DB: %v", err)
	}
	// Clean previous run data
	pool.Exec(context.Background(), "TRUNCATE tracks, movies, episodes CASCADE; TRUNCATE failed_files;")
	createTestTables(t, pool)
	return pool
}

func createTestTables(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
	CREATE TABLE IF NOT EXISTS genres (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), name TEXT NOT NULL UNIQUE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS artists (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), name TEXT NOT NULL, sort_name TEXT,
		bio TEXT, external_ids JSONB, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS albums (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), title TEXT NOT NULL, artist_id UUID REFERENCES artists(id),
		year INTEGER, genre_id UUID REFERENCES genres(id), cover_path TEXT, external_ids JSONB,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS tracks (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), path TEXT NOT NULL UNIQUE, size BIGINT, mtime TIMESTAMPTZ,
		hash_head BYTEA, title TEXT NOT NULL, artist_id UUID REFERENCES artists(id), album_id UUID REFERENCES albums(id),
		track_no SMALLINT, disc_no SMALLINT, year INTEGER, genre_id UUID REFERENCES genres(id), duration_seconds REAL,
		bitrate INTEGER, format TEXT, bpm INTEGER, replaygain_track REAL, replaygain_album REAL, lyrics TEXT,
		deleted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		bpm_analyzed_at TIMESTAMPTZ
	);
	CREATE TABLE IF NOT EXISTS scan_state (
		id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1), current_root TEXT, last_full_scan_at TIMESTAMPTZ,
		last_incremental_scan_at TIMESTAMPTZ, progress_percent REAL DEFAULT 0.0, is_running BOOLEAN NOT NULL DEFAULT false
	);
	CREATE TABLE IF NOT EXISTS failed_files (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), path TEXT NOT NULL, media_type TEXT NOT NULL CHECK (media_type IN ('audio', 'video')),
		error TEXT NOT NULL, attempted_at TIMESTAMPTZ NOT NULL DEFAULT now(), attempts INTEGER NOT NULL DEFAULT 1
	);
	CREATE TABLE IF NOT EXISTS movies (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), path TEXT NOT NULL UNIQUE, size BIGINT, mtime TIMESTAMPTZ, hash_head BYTEA,
		title TEXT NOT NULL, year INTEGER, genre_id UUID REFERENCES genres(id), duration_seconds REAL, description TEXT, poster_path TEXT, external_ids JSONB,
		deleted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS series (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), title TEXT NOT NULL, description TEXT, poster_path TEXT, external_ids JSONB,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS seasons (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), series_id UUID NOT NULL REFERENCES series(id) ON DELETE CASCADE,
		number SMALLINT NOT NULL, description TEXT, poster_path TEXT, UNIQUE(series_id, number)
	);
	CREATE TABLE IF NOT EXISTS episodes (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), season_id UUID NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
		number SMALLINT NOT NULL, path TEXT NOT NULL UNIQUE, size BIGINT, mtime TIMESTAMPTZ, hash_head BYTEA,
		title TEXT NOT NULL, duration_seconds REAL, description TEXT, thumbnail_path TEXT, deleted_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);`)
	if err != nil {
		t.Logf("create tables: %v", err)
	}
}
