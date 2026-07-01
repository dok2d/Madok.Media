package scanner

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// ID3v2 (mp3) exposes the track number as "track", not "tracknumber" — a real
// library import regression: every mp3 landed with track_no NULL.
func TestExtractAudioTagsMP3TrackTag(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	path := filepath.Join(t.TempDir(), "t.mp3")
	out, err := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-metadata", "title=Тест", "-metadata", "artist=Аквариум",
		"-metadata", "track=11/12", "-metadata", "disc=2",
		"-metadata", "album=ZOOM", "-metadata", "date=2005",
		"-id3v2_version", "3", "-y", path).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg encode failed: %v (%s)", err, out)
	}

	m, err := ExtractAudioTags(path)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if m.TrackNo != 11 {
		t.Errorf("TrackNo = %d, want 11", m.TrackNo)
	}
	if m.DiscNo != 2 {
		t.Errorf("DiscNo = %d, want 2", m.DiscNo)
	}
	if m.Title != "Тест" || m.Artist != "Аквариум" || m.Album != "ZOOM" || m.Year != 2005 {
		t.Errorf("tags = %+v", m)
	}
}

func TestGainFromMicrobels(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"-1680000", -16.8, true},
		{"250000", 2.5, true},
		{"-2147483648", 0, false}, // INT32_MIN = unknown
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := gainFromMicrobels(json.Number(c.in))
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("gainFromMicrobels(%q) = %v,%v; want %v,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}
