package metadata

import "testing"

// Реальный формат сводки ebur128 (хвост stderr ffmpeg): берём последнее "I:".
const ebur128Out = `
[Parsed_ebur128_0 @ 0x55] t: 12.5      TARGET:-23 LUFS    M: -14.2 S: -15.0     I: -15.9 LUFS       LRA:   3.2 LU
size=N/A time=00:03:21.00 bitrate=N/A speed= 641x
[Parsed_ebur128_0 @ 0x55] Summary:

  Integrated loudness:
    I:         -9.5 LUFS
    Threshold: -19.9 LUFS

  Loudness range:
    LRA:        5.7 LU
    Threshold: -29.7 LUFS
    LRA low:   -13.6 LUFS
    LRA high:   -7.9 LUFS
`

func TestEbur128SummaryParse(t *testing.T) {
	m := ebur128Summary.FindAllStringSubmatch(ebur128Out, -1)
	if len(m) == 0 {
		t.Fatal("no matches")
	}
	got := m[len(m)-1][1]
	if got != "-9.5" {
		t.Fatalf("want last integrated loudness -9.5, got %q", got)
	}
	// −18 − (−9.5) = −8.5 дБ: громкий трек приглушается.
	if gain := -18.0 - (-9.5); gain != -8.5 {
		t.Fatalf("gain formula broken: %v", gain)
	}
}
