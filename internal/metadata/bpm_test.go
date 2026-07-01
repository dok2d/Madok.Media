package metadata

import (
	"math"
	"testing"
)

func TestBeatsToBPM(t *testing.T) {
	// 120 BPM → a beat every 0.5s.
	got, err := beatsToBPM("1.0\n1.5\n2.0\n2.5\n3.0\n")
	if err != nil || math.Abs(got-120) > 0.5 {
		t.Fatalf("beatsToBPM(120) = %v, %v; want ~120", got, err)
	}
	// Median ignores one outlier interval.
	got, err = beatsToBPM("0.0\n0.5\n1.0\n3.0\n3.5\n4.0\n")
	if err != nil || math.Abs(got-120) > 1 {
		t.Fatalf("beatsToBPM(outlier) = %v, %v; want ~120", got, err)
	}
	for name, in := range map[string]string{
		"too few": "1.0\n2.0\n",
		"empty":   "",
		"garbage": "abc\ndef\nghi\n",
	} {
		if _, err := beatsToBPM(in); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}
