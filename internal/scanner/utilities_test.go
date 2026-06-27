package scanner

import (
	"testing"
)

func TestIsAudioFile(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/opt/media/audio/artist/album/track.mp3", true},
		{"/opt/media/audio/artist/album/song.flac", true},
		{"/opt/media/audio/artist/album/file.ogg", true},
		{"/opt/media/audio/artist/album/m4a.m4a", true},
		{"/opt/media/audio/artist/album/opus.opus", true},
		{"/opt/media/audio/artist/album/wav.wav", true},
		// Not audio
		{"/opt/media/video/movie.mkv", false},
		{"/opt/media/video/show/s01/e01.mp4", false},
		{"/opt/media/audio/playlist.m3u", false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got := isAudioFile(tt.path)
			if got != tt.want {
				t.Errorf("isAudioFile(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestIsVideoFile(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/opt/media/video/movie.mkv", true},
		{"/opt/media/video/film.mp4", true},
		{"/opt/media/video/episode.webm", true},
		{"/opt/media/video/show.avi", true},
		{"/opt/media/video/file.mov", true},
		{"/opt/media/video/file.ts", true},
		// Not video
		{"/opt/media/audio/artist/track.flac", false},
		{"/opt/media/audio/mix.m3u", false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got := isVideoFile(tt.path)
			if got != tt.want {
				t.Errorf("isVideoFile(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestSanitize(t *testing.T) {
	tests := []struct {
		input  string
		expect string
	}{
		{"Hello World", "Hello World"},
		{"  trimmed  ", "trimmed"},
		{"line1\nline2\ttab", "line1 line2 tab"}, // normalize whitespace
		{"\x00\x01bad chars", "bad chars"},       // control chars stripped from output
		{"日本語テスト", "日本語テスト"},                     // printable non-ASCII preserved
		{"Виктор Цой", "Виктор Цой"},             // Cyrillic preserved
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := sanitize(tt.input)
			if got != tt.expect {
				t.Errorf("sanitize(%q) = %q, want %q", tt.input, got, tt.expect)
			}
		})
	}
}
