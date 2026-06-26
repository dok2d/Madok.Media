package scanner

import (
	"os"
	"path/filepath"
	"testing"
)

// ──────────────── Series parser tests ────────────────

func TestParseSeriesPath(t *testing.T) {
	tests := []struct {
		name        string
		baseDir     string
		mediaRoot   string
		wantTitle   string
		wantSeason  int
		wantEpisode int
		wantOk      bool
	}{
		{
			name:        "standard sNN/EE pattern",
			baseDir:     "/opt/media/video/Adventure Time/s03/10.mp4",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "Adventure Time",
			wantSeason:  3,
			wantEpisode: 10,
			wantOk:      true,
		},
		{
			name:        "single-digit season and episode",
			baseDir:     "/opt/media/video/Brooklyn Nine-Nine/s01/02.mkv",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "Brooklyn Nine-Nine",
			wantSeason:  1,
			wantEpisode: 2,
			wantOk:      true,
		},
		{
			name:        "multi-word series name with deep path",
			baseDir:     "/opt/media/video/The Big Bang Theory/s12/23.flac",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "The Big Bang Theory",
			wantSeason:  12,
			wantEpisode: 23,
			wantOk:      true,
		},
		{
			name:        "episode number without extension",
			baseDir:     "/opt/media/video/Futurama/s05/48",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "Futurama",
			wantSeason:  5,
			wantEpisode: 48,
			wantOk:      true,
		},
		{
			name:        "not a series pattern — no season dir",
			baseDir:     "/opt/media/video/Movie Title/movie.mkv",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "",
			wantSeason:  0,
			wantEpisode: 0,
			wantOk:      false,
		},
		{
			name:        "not a series pattern — only one level",
			baseDir:     "/opt/media/video/SeriesName/file.mp4",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "",
			wantSeason:  0,
			wantEpisode: 0,
			wantOk:      false,
		},
		{
			name:        "invalid season format (s13 is two digits but valid)",
			baseDir:     "/opt/media/video/Test/s99/123.mp4",
			mediaRoot:   "/opt/media/video",
			wantTitle:   "Test",
			wantSeason:  99,
			wantEpisode: 123,
			wantOk:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, ok := ParseSeriesPath(tt.baseDir, tt.mediaRoot)
			if ok != tt.wantOk {
				t.Errorf("ParseSeriesPath(%q, %q) ok = %v, want %v", tt.baseDir, tt.mediaRoot, ok, tt.wantOk)
				return
			}
			if !ok {
				return
			}
			if info.Title != tt.wantTitle {
				t.Errorf("title = %q, want %q", info.Title, tt.wantTitle)
			}
			if info.SeasonNum != tt.wantSeason {
				t.Errorf("season = %d, want %d", info.SeasonNum, tt.wantSeason)
			}
			if info.EpisodeNum != tt.wantEpisode {
				t.Errorf("episode = %d, want %d", info.EpisodeNum, tt.wantEpisode)
			}
		})
	}
}

// ──────────────── Audio path parser tests ────────────────

func TestParseAudioPath(t *testing.T) {
	tests := []struct {
		name    string
		baseDir string
		root    string
		wantA   string
		wantB   string
	}{
		{
			name:    "standard artist/album structure",
			baseDir: "/opt/media/audio/Radiohead/Okidron/01 - Creep.mp3",
			root:    "/opt/media/audio",
			wantA:   "Radiohead",
			wantB:   "Okidron",
		},
		{
			name:    "single-level — artist only",
			baseDir: "/opt/media/audio/Various Artists/",
			root:    "/opt/media/audio",
			wantA:   "Various Artists",
			wantB:   "",
		},
		{
			name:    "multi-word names",
			baseDir: "/opt/media/audio/The Beatles/Sgt Pepper's Lonely Hearts Club Band/track.flac",
			root:    "/opt/media/audio",
			wantA:   "The Beatles",
			wantB:   "Sgt Pepper's Lonely Hearts Club Band",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotA, gotB := ParseAudioPath(tt.baseDir, tt.root)
			if gotA != tt.wantA {
				t.Errorf("artist = %q, want %q", gotA, tt.wantA)
			}
			if gotB != tt.wantB {
				t.Errorf("album = %q, want %q", gotB, tt.wantB)
			}
		})
	}
}

// ──────────────── .empty marker test (real filesystem) ────────────────

func TestIsDirEmpty(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a directory with .empty marker
	emptyDir := filepath.Join(tmpDir, ".hidden")
	os.Mkdir(emptyDir, 0755)
	os.WriteFile(filepath.Join(emptyDir, ".empty"), []byte{}, 0644)

	// Create subdirectory inside empty dir
	subDir := filepath.Join(emptyDir, "subdir")
	os.Mkdir(subDir, 0755)
	os.WriteFile(filepath.Join(subDir, "file.mp3"), []byte("test"), 0644)

	// Create a normal directory
	normDir := filepath.Join(tmpDir, "normal")
	os.Mkdir(normDir, 0755)
	os.WriteFile(filepath.Join(normDir, "track.flac"), []byte("music"), 0644)

	if !isDirEmpty(emptyDir) {
		t.Error("expected isDirEmpty to return true for dir with .empty marker")
	}
	if isDirEmpty(normDir) {
		t.Error("expected isDirEmpty to return false for normal dir")
	}
}
