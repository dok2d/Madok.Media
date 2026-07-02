package scanner

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// fixMojibake repairs the common case of Cyrillic ID3 tags that ffprobe decoded
// as ISO-8859-1 (its fallback for legacy ID3v1 / non-UTF-8 ID3v2 frames), which
// turns Windows-1251 bytes into Latin-1 characters (e.g. "Песня" → "Ïåñíÿ").
//
// It is a heuristic, deliberately conservative to avoid corrupting genuine
// Latin-1 text: it only rewrites a string when re-decoding its bytes as
// Windows-1251 yields a result that is *predominantly* Cyrillic. Strings that
// already contain real Cyrillic, that are pure ASCII, or that contain genuine
// multibyte UTF-8 are returned unchanged.
func fixMojibake(s string) string {
	if s == "" {
		return s
	}

	high := 0
	for _, r := range s {
		if r >= 0x0400 && r <= 0x04FF {
			return s // already real Cyrillic — trust it
		}
		if r > 0xFF {
			return s // genuine multibyte UTF-8 (non-Latin1) — leave alone
		}
		if r >= 0x80 {
			high++
		}
	}
	if high == 0 {
		return s // pure ASCII — nothing to fix
	}

	// Every rune is ≤ 0xFF, so it maps back to a single original byte.
	buf := make([]byte, 0, len(s))
	for _, r := range s {
		buf = append(buf, byte(r))
	}
	dec, err := charmap.Windows1251.NewDecoder().Bytes(buf)
	if err != nil || !utf8.Valid(dec) {
		return s
	}
	cand := string(dec)

	cyr, other, run, maxRun := 0, 0, 0, 0
	for _, r := range cand {
		switch {
		case r >= 0x0400 && r <= 0x04FF:
			cyr++
			run++
			if run > maxRun {
				maxRun = run
			}
		default:
			run = 0
			if r >= 0x80 {
				other++
			}
		}
	}
	// Require a real run of Cyrillic (≥3 — a word, not an accidental pair) that
	// dominates the non-ASCII content. maxRun>=2 wrongly fired on Latin-1 words
	// with two adjacent accents ("Grüße": ü,ß → cyr run 2), mangling German/
	// French/Portuguese titles; isolated accents ("Mötley Crüe") were already safe.
	if maxRun >= 3 && cyr >= other {
		return strings.TrimSpace(cand)
	}
	return s
}
