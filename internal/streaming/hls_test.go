package streaming

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Реальный вывод ffprobe 5.1 для DV-файла: за кодеком — пустые поля side data.
func TestParseCodecCSV(t *testing.T) {
	for in, want := range map[string]string{"hevc,\n\n": "hevc", "h264\n": "h264", "": "", "hevc": "hevc"} {
		if got := parseCodecCSV([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// Остатки прошлого процесса удаляются, чужие файлы и каталоги — нет.
func TestRemoveStaleSessions(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "1143983f-dd91-480d-af22-fc33bd98a9fd", "a-1-vod")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "seg0.ts"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	keepDir := filepath.Join(dir, "not-a-session")
	keepFile := filepath.Join(dir, "README")
	_ = os.MkdirAll(keepDir, 0o755)
	_ = os.WriteFile(keepFile, []byte("x"), 0o644)

	removeStaleSessions(dir, nil)

	if _, err := os.Stat(filepath.Dir(stale)); !os.IsNotExist(err) {
		t.Fatal("каталог сессии прошлого запуска должен быть удалён")
	}
	for _, p := range []string{keepDir, keepFile} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s не должен удаляться: %v", p, err)
		}
	}
}

// Видео без звука не должно ронять упаковщик: аудио мапится опционально.
// Для не-HEVC (здесь: несуществующий файл, ffprobe → "") DV-фильтр не ставится.
func TestHLSFFmpegArgs(t *testing.T) {
	cmd := hlsFFmpegSeg(context.Background(), "/nonexistent.mp4", t.TempDir(), "a-1-vod/", -1, 0, 3, true)
	args := strings.Join(cmd.Args, " ")
	if !strings.Contains(args, "-map 0:v:0 -map 0:a? ") {
		t.Fatalf("audio map must be optional: %s", args)
	}
	if strings.Contains(args, "filter_units") {
		t.Fatalf("DV NAL filter only for HEVC: %s", args)
	}
	if !strings.Contains(args, "-ss 18 ") || !strings.Contains(args, "-start_number 3 ") {
		t.Fatalf("vod restart must seek to segment 3 (18s): %s", args)
	}
}
