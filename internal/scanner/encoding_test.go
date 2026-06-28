package scanner

import (
	"testing"

	"golang.org/x/text/encoding/charmap"
)

// misdecode simulates ffprobe reading Windows-1251 bytes as ISO-8859-1: encode
// the real Cyrillic string to CP1251 bytes, then reinterpret each byte as a
// Latin-1 code point (1 byte → 1 rune).
func misdecode(t *testing.T, s string) string {
	t.Helper()
	b, err := charmap.Windows1251.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encode cp1251: %v", err)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func TestFixMojibake(t *testing.T) {
	cyr := []string{"Песня", "Гражданская оборона", "Кино — Группа крови"}
	for _, want := range cyr {
		got := fixMojibake(misdecode(t, want))
		if got != want {
			t.Errorf("fixMojibake(misdecoded %q) = %q, want %q", want, got, want)
		}
	}

	// Must NOT touch correct or non-Cyrillic input.
	keep := []string{"", "The Beatles", "Café del Mar", "Песня уже верная", "Mötley Crüe", "12345"}
	for _, s := range keep {
		if got := fixMojibake(s); got != s {
			t.Errorf("fixMojibake(%q) = %q, want unchanged", s, got)
		}
	}
}
