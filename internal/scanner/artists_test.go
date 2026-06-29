package scanner

import (
	"reflect"
	"testing"
)

func TestSplitArtists(t *testing.T) {
	noSplit := map[string]bool{
		"earth, wind & fire":     true,
		"ac/dc":                  true,
		"florence + the machine": true,
	}
	cases := []struct {
		in   string
		want []string
	}{
		{"Drake", []string{"Drake"}},
		{"A & B", []string{"A", "B"}},
		{"A, B, C", []string{"A", "B", "C"}},
		{"Drake feat. Future", []string{"Drake", "Future"}},
		{"Drake ft. Future & Metro", []string{"Drake", "Future", "Metro"}},
		{"MØ x Diplo", []string{"MØ", "Diplo"}},
		{"A vs. B", []string{"A", "B"}},
		{"Song (feat. Guest)", []string{"Song", "Guest"}},
		{"A; B", []string{"A", "B"}},
		// exceptions are never split
		{"Earth, Wind & Fire", []string{"Earth, Wind & Fire"}},
		{"AC/DC", []string{"AC/DC"}},
		{"Florence + the Machine", []string{"Florence + the Machine"}},
		// slash / plus not split for non-exceptions either (too risky)
		{"A/B", []string{"A/B"}},
		{"A + B", []string{"A + B"}},
		// dedupe
		{"A & A", []string{"A"}},
	}
	for _, c := range cases {
		got := splitArtists(c.in, noSplit)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitArtists(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
