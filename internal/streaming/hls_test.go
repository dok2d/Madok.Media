package streaming

import (
	"context"
	"strings"
	"testing"
)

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
