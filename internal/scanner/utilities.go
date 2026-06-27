package scanner

import (
	"path/filepath"
	"strings"
	"unicode"
)

// ──────────────── File classification ────────────────

var audioExtensions = map[string]bool{
	".flac": true, ".mp3": true, ".ogg": true, ".oga": true,
	".m4a": true, ".aac": true, ".opus": true, ".wav": true,
	".wma": true, ".ape": true, ".alac": true, ".webma": true,
}

var videoExtensions = map[string]bool{
	".mp4": true, ".mkv": true, ".avi": true, ".mov": true,
	".webm": true, ".wmv": true, ".m4v": true, ".ogv": true,
	".ts": true, ".mts": true, ".m2ts": true, ".vob": true,
	".flv": true,
}

func isAudioFile(path string) bool {
	return audioExtensions[strings.ToLower(filepath.Ext(path))]
}

func isVideoFile(path string) bool {
	return videoExtensions[strings.ToLower(filepath.Ext(path))]
}

// sanitize normalises metadata text: it collapses control/whitespace characters
// to spaces but PRESERVES all printable Unicode (Cyrillic, CJK, etc.) — a media
// library must keep non-Latin titles intact. SQL safety comes from prepared
// statements everywhere, not from stripping characters.
func sanitize(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteRune(' ') // normalize whitespace
		case unicode.IsControl(r):
			// drop other control characters
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
