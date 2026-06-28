package playlists

import "testing"

func TestParseImportTxt(t *testing.T) {
	content := "Pink Floyd - Time\nLed Zeppelin - IV - Black Dog\n/opt/media/audio/x.flac\n\n   \nJustTitle"
	lines := ParseImport(content, "txt")
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d: %+v", len(lines), lines)
	}
	if lines[0].Artist != "Pink Floyd" || lines[0].Title != "Time" {
		t.Errorf("line0 = %+v", lines[0])
	}
	if lines[1].Artist != "Led Zeppelin" || lines[1].Title != "Black Dog" {
		t.Errorf("3-part line should take artist + last as title: %+v", lines[1])
	}
	if lines[2].Path != "/opt/media/audio/x.flac" {
		t.Errorf("path line = %+v", lines[2])
	}
	if lines[3].Raw != "JustTitle" || lines[3].Artist != "" {
		t.Errorf("bare line should be unmatched raw: %+v", lines[3])
	}
}

func TestParseImportM3U(t *testing.T) {
	content := "#EXTM3U\n#EXTINF:123,Artist - Song\n/music/song.mp3\nhttp://host/stream.mp3"
	lines := ParseImport(content, "m3u")
	if len(lines) != 2 {
		t.Fatalf("expected 2 path lines (directives skipped), got %d: %+v", len(lines), lines)
	}
	if lines[0].Path != "/music/song.mp3" || lines[1].Path != "http://host/stream.mp3" {
		t.Errorf("m3u paths = %+v", lines)
	}
}
