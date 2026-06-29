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

func TestParseSeriesPathUnderscoreNormalization(t *testing.T) {
	// SPEC §16.1 example uses underscores in the series directory name.
	info, ok := ParseSeriesPath("/opt/media/video/Adventure_Time/s03/10.mp4", "/opt/media/video")
	if !ok {
		t.Fatal("expected Adventure_Time/s03/10.mp4 to parse as a series episode")
	}
	if info.Title != "Adventure Time" {
		t.Errorf("title = %q, want %q", info.Title, "Adventure Time")
	}
	if info.SeasonNum != 3 || info.EpisodeNum != 10 {
		t.Errorf("season/episode = %d/%d, want 3/10", info.SeasonNum, info.EpisodeNum)
	}
}

func TestParseSeriesPathSxxEyyAndContainer(t *testing.T) {
	// SxxEyy in the filename is a strong signal even without a season dir.
	if info, ok := ParseSeriesPath("/v/Dark/Dark - S02E05 - Title.mkv", "/v"); !ok ||
		info.Title != "Dark" || info.SeasonNum != 2 || info.EpisodeNum != 5 {
		t.Errorf("SxxEyy: got %+v ok=%v", info, ok)
	}
	// A "serials" container set as media root must NOT leak into the title.
	if info, ok := ParseSeriesPath("/v/serials/Adventure Time/s03/10.mp4", "/v/serials"); !ok ||
		info.Title != "Adventure Time" {
		t.Errorf("container prefix: got title %q ok=%v", info.Title, ok)
	}
	// "Season 3" worded directory + leading episode number.
	if info, ok := ParseSeriesPath("/v/Show/Season 3/07 - Ep.mkv", "/v"); !ok ||
		info.SeasonNum != 3 || info.EpisodeNum != 7 {
		t.Errorf("worded season: got %+v ok=%v", info, ok)
	}
}

func TestParseSeriesPathStrictRejectsNumberedMovies(t *testing.T) {
	// A movie whose name starts with a number, no season dir → not a series.
	if info, ok := ParseSeriesPath("/v/10 Cloverfield Lane (2016)/10 Cloverfield Lane.mkv", "/v"); ok {
		t.Errorf("numbered movie misclassified as series: %+v", info)
	}
	// Lenient mode (assigned series section) accepts a bare episode number.
	if info, ok := ParseSeriesLenient("/sec/MyShow/01.mkv", "/sec"); !ok ||
		info.Title != "MyShow" || info.SeasonNum != 1 || info.EpisodeNum != 1 {
		t.Errorf("lenient bare episode: got %+v ok=%v", info, ok)
	}
}

func TestMovieTitleFromPath(t *testing.T) {
	tests := []struct {
		path      string
		root      string
		wantTitle string
		wantYear  int
	}{
		{"/opt/media/video/Blade Runner (1982)/movie.mkv", "/opt/media/video", "Blade Runner", 1982},
		{"/opt/media/video/The_Matrix_(1999)/film.mp4", "/opt/media/video", "The Matrix", 1999},
		{"/opt/media/video/Some Movie/x.mkv", "/opt/media/video", "Some Movie", 0},
		{"/opt/media/video/loose.mkv", "/opt/media/video", "loose", 0}, // directly under root → filename
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			gotTitle, gotYear := MovieTitleFromPath(tt.path, tt.root)
			if gotTitle != tt.wantTitle || gotYear != tt.wantYear {
				t.Errorf("MovieTitleFromPath(%q) = (%q,%d), want (%q,%d)", tt.path, gotTitle, gotYear, tt.wantTitle, tt.wantYear)
			}
		})
	}
}

func TestWalkWithEmptyFilterSkipsSubtree(t *testing.T) {
	root := t.TempDir()

	// normal/track.flac — should be found
	os.MkdirAll(filepath.Join(root, "normal"), 0755)
	os.WriteFile(filepath.Join(root, "normal", "track.flac"), []byte("a"), 0644)

	// skipme/.empty + skipme/deep/song.mp3 — entire subtree must be skipped
	os.MkdirAll(filepath.Join(root, "skipme", "deep"), 0755)
	os.WriteFile(filepath.Join(root, "skipme", ".empty"), []byte{}, 0644)
	os.WriteFile(filepath.Join(root, "skipme", "deep", "song.mp3"), []byte("b"), 0644)

	files, err := walkWithEmptyFilter(root, nil)
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	for _, f := range files {
		if filepath.Base(f.Path) == "song.mp3" {
			t.Errorf("file under a .empty subtree was not skipped: %s", f.Path)
		}
	}
	var foundNormal bool
	for _, f := range files {
		if filepath.Base(f.Path) == "track.flac" {
			foundNormal = true
		}
	}
	if !foundNormal {
		t.Error("expected track.flac under normal/ to be discovered")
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
