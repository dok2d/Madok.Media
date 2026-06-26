package scanner

import (
	"path/filepath"
	"strings"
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

// sanitize removes or replaces characters that could break SQL queries.
// In practice we use prepared statements everywhere so this is mainly for display/caching.
func sanitize(s string) string {
	if s == "" {
		return ""
	}
	// Strip control characters except tab/newline
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= ' ' && r < 0x7f:
			b.WriteRune(r)
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteRune(' ') // normalize whitespace
		default:
			_ = r // skip non-printable unicode (shouldn't happen in well-formed text)
		}
	}
	return strings.TrimSpace(b.String())
}
