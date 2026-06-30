package scanner

import "testing"

func TestParseVideo(t *testing.T) {
	root := "/sec"
	tests := []struct {
		name      string
		parser    string
		path      string
		wantTitle string
		wantYear  int
		wantOrd   int
		wantConts []string // container titles top→leaf
	}{
		{"flat", "flat", "/sec/clip01.mkv", "clip01", 0, 0, nil},
		{"movie with year", "movie", "/sec/Blade Runner (1982)/film.mkv", "Blade Runner", 1982, 0, nil},
		{"movie flat name", "movie", "/sec/loose.mkv", "loose", 0, 0, nil},
		{"series sNN/EE", "series", "/sec/Dark/s02/05.mkv", "05", 0, 5, []string{"Dark", "Сезон 2"}},
		{"series SxxEyy file", "series", "/sec/Show/Show - S01E03 - Pilot.mkv", "Show - S01E03 - Pilot", 0, 3, []string{"Show", "Сезон 1"}},
		{"series no episode num", "series", "/sec/MyShow/intro.mkv", "intro", 0, 0, []string{"MyShow"}},
		{"channel", "channel", "/sec/SomeChannel/video1.mkv", "video1", 0, 0, []string{"SomeChannel"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pv := ParseVideo(tt.parser, tt.path, root)
			if pv.Title != tt.wantTitle {
				t.Errorf("title = %q, want %q", pv.Title, tt.wantTitle)
			}
			if pv.Year != tt.wantYear {
				t.Errorf("year = %d, want %d", pv.Year, tt.wantYear)
			}
			if pv.Ordinal != tt.wantOrd {
				t.Errorf("ordinal = %d, want %d", pv.Ordinal, tt.wantOrd)
			}
			if len(pv.Containers) != len(tt.wantConts) {
				t.Fatalf("containers = %d, want %d (%v)", len(pv.Containers), len(tt.wantConts), pv.Containers)
			}
			for i, c := range tt.wantConts {
				if pv.Containers[i].Title != c {
					t.Errorf("container[%d] = %q, want %q", i, pv.Containers[i].Title, c)
				}
			}
		})
	}
}
