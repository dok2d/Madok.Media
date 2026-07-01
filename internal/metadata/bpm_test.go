package metadata

import "testing"

func TestParseAubioBPM(t *testing.T) {
	// `aubio tempo` prints a line like "120.16 bpm".
	if got, err := parseAubioBPM("120.16 bpm\n"); err != nil || got != 120.16 {
		t.Fatalf("parseAubioBPM = %v, %v; want 120.16, nil", got, err)
	}
	// Verbose output with trailing bpm line — take the last match.
	if got, err := parseAubioBPM("something\n94.50 bpm\n"); err != nil || got != 94.50 {
		t.Fatalf("parseAubioBPM(verbose) = %v, %v; want 94.50, nil", got, err)
	}
	for name, data := range map[string]string{
		"no bpm":  "no tempo here",
		"zero":    "0 bpm",
		"empty":   "",
		"garbage": "abc bpm",
	} {
		if _, err := parseAubioBPM(data); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}
