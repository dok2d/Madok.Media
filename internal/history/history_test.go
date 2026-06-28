package history

import "testing"

func TestCompleted(t *testing.T) {
	cases := []struct {
		played, dur float64
		want        bool
	}{
		{90, 100, true},   // exactly 90%
		{95, 100, true},   // above
		{89, 100, false},  // below
		{0, 100, false},   // none
		{50, 0, false},    // unknown duration → never completed
		{200, 180, true},  // overshoot
	}
	for _, c := range cases {
		if got := Completed(c.played, c.dur); got != c.want {
			t.Errorf("Completed(%v, %v) = %v, want %v", c.played, c.dur, got, c.want)
		}
	}
}
