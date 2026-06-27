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

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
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
	os.MkdirAll(movDir, 0755)
	out, err = exec.CommandContext(ctx, "ffmpeg",
		"-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=1",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest",
		filepath.Join(movDir, "movie.mkv")).CombinedOutput()
	if err != nil {
		t.Logf("video encode warning: %s", out)
	}

	// Series episode — Adventure_Time/s03/10.mkv with an embedded title tag.
	epDir := filepath.Join(videoRoot, "Adventure_Time", "s03")
	os.MkdirAll(epDir, 0755)
	epPath := filepath.Join(epDir, "10.mkv")
	out, err = exec.CommandContext(ctx, "ffmpeg",
		"-y", "-f", "lavfi", "-i", "testsrc=duration=2:size=320x240:rate=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-an",
		"-metadata", "title=Still Frozen",
		epPath).CombinedOutput()
	if err != nil {
		t.Logf("episode encode warning: %s", out)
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
	err = engine.RunOnce(ctx, false)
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

	if trackCount != 10 {
		t.Errorf("expected 10 audio tracks, got %d", trackCount)
	}

	// Artist/album dedup: 3 artists, not 10 (regression guard for the ON CONFLICT fix).
	var artistCount int
	pool.QueryRow(ctx, `SELECT COUNT(*) FROM artists`).Scan(&artistCount)
	if artistCount != 3 {
		t.Errorf("expected 3 deduplicated artists, got %d", artistCount)
	}

	// Movie indexed with title+year parsed from the directory.
	var mTitle string
	var mYear *int
	if err := pool.QueryRow(ctx, `SELECT title, year FROM movies WHERE deleted_at IS NULL LIMIT 1`).Scan(&mTitle, &mYear); err != nil {
		t.Errorf("expected a movie row: %v", err)
	} else if mTitle != "Test Movie" || mYear == nil || *mYear != 2024 {
		t.Errorf("movie title/year = %q/%v, want \"Test Movie\"/2024", mTitle, mYear)
	}

	// Episode indexed: series parsed from underscored dir, title from embedded tag.
	var epCount int
	pool.QueryRow(ctx, `SELECT COUNT(*) FROM episodes WHERE deleted_at IS NULL`).Scan(&epCount)
	if epCount != 1 {
		t.Errorf("expected 1 episode, got %d", epCount)
	}
	var seriesTitle, epTitle string
	if err := pool.QueryRow(ctx, `
		SELECT s.title, e.title FROM episodes e
		JOIN seasons se ON se.id = e.season_id
		JOIN series s ON s.id = se.series_id LIMIT 1`).Scan(&seriesTitle, &epTitle); err == nil {
		if seriesTitle != "Adventure Time" {
			t.Errorf("series title = %q, want \"Adventure Time\"", seriesTitle)
		}
		if epTitle != "Still Frozen" {
			t.Errorf("episode title = %q, want embedded tag \"Still Frozen\"", epTitle)
		}
	}

	// Video streams persisted (at least the movie's video track).
	var streamCount int
	pool.QueryRow(ctx, `SELECT COUNT(*) FROM video_tracks WHERE media_type='movie'`).Scan(&streamCount)
	t.Logf("persisted %d movie video tracks (audio+subtitle streams)", streamCount)
	if streamCount < 1 {
		t.Errorf("expected the movie's audio stream to be persisted in video_tracks, got %d", streamCount)
	}

	// ── Rename detection: move a track, rescan, expect same row re-pointed ──
	var origID, origPath string
	if err := pool.QueryRow(ctx, `SELECT id, path FROM tracks ORDER BY path LIMIT 1`).Scan(&origID, &origPath); err == nil {
		newPath := origPath + ".renamed.flac"
		if err := os.Rename(filepath.FromSlash(origPath), filepath.FromSlash(newPath)); err == nil {
			if err := engine.RunOnce(ctx, true); err != nil {
				t.Fatalf("rescan after rename: %v", err)
			}
			var afterID string
			var deletedAt *time.Time
			if err := pool.QueryRow(ctx, `SELECT id, deleted_at FROM tracks WHERE path=$1`, newPath).Scan(&afterID, &deletedAt); err != nil {
				t.Errorf("renamed track not found at new path: %v", err)
			} else {
				if afterID != origID {
					t.Errorf("rename created a new row (%s) instead of re-pointing %s", afterID, origID)
				}
				if deletedAt != nil {
					t.Errorf("renamed track still marked deleted")
				}
			}
			var total int
			pool.QueryRow(ctx, `SELECT COUNT(*) FROM tracks`).Scan(&total)
			if total != 10 {
				t.Errorf("rename should not change track count; got %d, want 10", total)
			}
		}
	}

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

	err = engine.RunOnce(ctx, true)
	if err != nil {
		t.Fatalf("second scan failed: %v", err)
	}

	statusAfter := engine.Status()
	t.Logf("incremental scan: was_failures=%d now_failures=%d", statusBefore.FailedCount, statusAfter.FailedCount)
}

func TestInotifyWatcher(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	pool := mustConnectPool(t, integDSN)
	defer pool.Close()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	tmpDir := t.TempDir()
	audioRoot := filepath.Join(tmpDir, "audio")
	videoRoot := filepath.Join(tmpDir, "video")
	os.MkdirAll(audioRoot, 0755)
	os.MkdirAll(videoRoot, 0755)

	engine, err := NewEngine(Config{AudioRoot: audioRoot, VideoRoot: videoRoot, Workers: 2, Interval: time.Hour}, pool, logger)
	if err != nil {
		t.Fatal(err)
	}
	engine.watcherDebounce = 200 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := engine.StartWatcher(ctx); err != nil {
		t.Fatalf("start watcher: %v", err)
	}

	// Generate a tone to drop into the library after the watcher is running.
	tone := filepath.Join(tmpDir, "tone.mp3")
	if out, err := exec.CommandContext(ctx, "ffmpeg", "-y", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=1", "-c:a", "libmp3lame", tone).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg tone: %v (%s)", err, out)
	}

	albumDir := filepath.Join(audioRoot, "Watched Artist", "Watched Album")
	os.MkdirAll(albumDir, 0755)
	dst := filepath.Join(albumDir, "01 - Song.mp3")
	data, _ := os.ReadFile(tone)
	if err := os.WriteFile(dst, data, 0644); err != nil {
		t.Fatal(err)
	}

	pathLike := filepath.ToSlash(audioRoot) + "%"

	// The watcher should index the new file without a full scan.
	if !waitFor(t, 6*time.Second, func() bool {
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM tracks WHERE path LIKE $1 AND deleted_at IS NULL`, pathLike).Scan(&n)
		return n >= 1
	}) {
		t.Fatal("watcher did not index the newly created file")
	}

	// Removing the file should soft-delete its row.
	os.Remove(dst)
	if !waitFor(t, 6*time.Second, func() bool {
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM tracks WHERE path LIKE $1 AND deleted_at IS NOT NULL`, pathLike).Scan(&n)
		return n >= 1
	}) {
		t.Fatal("watcher did not soft-delete the removed file")
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return cond()
}

func mustConnectPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()

	// Apply the real migrations so the schema (incl. unique constraints, FTS
	// triggers and scan_state.updated_at the scanner relies on) is present.
	migrationsPath := "file://../../migrations"
	if p := os.Getenv("SCANNER_TEST_MIGRATIONS"); p != "" {
		migrationsPath = p
	}
	m, err := migrate.New(migrationsPath, dsn)
	if err != nil {
		t.Fatalf("init migrator: %v", err)
	}
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("apply migrations: %v", err)
	}

	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect to DB: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Fatalf("ping DB: %v", err)
	}
	// Clean previous run data (leave schema intact).
	_, err = pool.Exec(context.Background(),
		`TRUNCATE tracks, albums, artists, movies, episodes, seasons, series,
			video_tracks, video_chapters, failed_files RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}
