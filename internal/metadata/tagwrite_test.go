package metadata

import (
	"bytes"
	"crypto/sha256"
	"os/exec"
	"path/filepath"
	"testing"
)

func ffmpegAvailable() bool {
	return exec.Command("ffmpeg", "-version").Run() == nil
}

// audioStreamHash decodes only the audio stream to raw PCM and hashes it, so the
// result depends solely on the audio data — not on the tag/container metadata.
func audioStreamHash(t *testing.T, path string) [32]byte {
	t.Helper()
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a", "-f", "s16le", "-")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("decode audio %s: %v", path, err)
	}
	return sha256.Sum256(out.Bytes())
}

func genAudio(t *testing.T, path, codec string) {
	t.Helper()
	args := []string{"-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=2"}
	if codec != "" {
		args = append(args, "-c:a", codec)
	}
	args = append(args, path)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("generate %s: %v (%s)", path, err, out)
	}
}

func TestWriteTagsPreservesAudio(t *testing.T) {
	if !ffmpegAvailable() {
		t.Skip("ffmpeg not available")
	}

	cases := []struct {
		ext   string
		codec string
	}{
		{"mp3", "libmp3lame"},
		{"flac", "flac"},
	}

	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "track."+tc.ext)
			genAudio(t, path, tc.codec)

			before := audioStreamHash(t, path)

			tags := Tags{
				Title:  "Тестовый трек",
				Artist: "Виктор Цой",
				Album:  "Группа крови",
				Genre:  "Rock",
				Year:   1988,
				Track:  3,
				BPM:    128,
				Lyrics: "line one\nline two",
			}
			if err := WriteTags(path, tags, filepath.Join(dir, "backup")); err != nil {
				t.Fatalf("WriteTags: %v", err)
			}

			after := audioStreamHash(t, path)
			if before != after {
				t.Errorf("%s: audio stream changed after tag-write (before %x != after %x)", tc.ext, before[:4], after[:4])
			}

			// Backup must exist.
			if _, err := exec.Command("test", "-f", filepath.Join(dir, "backup", "track."+tc.ext)).Output(); err != nil {
				t.Errorf("%s: backup file not created", tc.ext)
			}
		})
	}
}

func TestWriteTagsUnsupported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.wav")
	if err := exec.Command("touch", path).Run(); err != nil {
		t.Skip("cannot create temp file")
	}
	err := WriteTags(path, Tags{Title: "x"}, "")
	if err == nil {
		t.Error("expected ErrUnsupportedFormat for .wav")
	}
}
