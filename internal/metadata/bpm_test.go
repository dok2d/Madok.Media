package metadata

import "testing"

func TestParseEssentiaBPM(t *testing.T) {
	valid := []byte(`{"rhythm":{"bpm":128.4,"beats_count":420},"tonal":{"key":"A"}}`)
	got, err := parseEssentiaBPM(valid)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 128.4 {
		t.Errorf("bpm = %v, want 128.4", got)
	}

	for name, data := range map[string]string{
		"no rhythm": `{"tonal":{"key":"A"}}`,
		"zero bpm":  `{"rhythm":{"bpm":0}}`,
		"malformed": `{not json`,
		"empty":     ``,
	} {
		if _, err := parseEssentiaBPM([]byte(data)); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}
