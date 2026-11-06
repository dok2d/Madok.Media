package catalog

import (
	"testing"
	"time"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 12, 0, 0, 0, time.UTC)
}

// The «Итоги» page always offers the latest completed season; the home banner
// (activeWrappedWindows) stays limited to the announcement windows.
func TestLatestSeasonWindow(t *testing.T) {
	cases := []struct {
		at         time.Time
		label      string
		start, end time.Time
	}{
		{date(2026, time.November, 5), "Итоги лета 2026", date(2026, time.June, 1), date(2026, time.September, 1)},
		{date(2027, time.January, 15), "Итоги осени 2026", date(2026, time.September, 1), date(2026, time.December, 1)},
		{date(2026, time.December, 3), "Итоги осени 2026", date(2026, time.September, 1), date(2026, time.December, 1)},
		{date(2026, time.March, 1), "Итоги зимы 2026", date(2025, time.December, 1), date(2026, time.March, 1)},
	}
	for _, c := range cases {
		w := latestSeasonWindow(c.at)
		if w.kind != "season" || w.label != c.label {
			t.Errorf("latestSeasonWindow(%s) = %q, want %q", c.at.Format("2006-01-02"), w.label, c.label)
		}
		if !w.start.Equal(c.start.Truncate(24*time.Hour)) || !w.end.Equal(c.end.Truncate(24*time.Hour)) {
			t.Errorf("latestSeasonWindow(%s) = [%s, %s), want [%s, %s)", c.at.Format("2006-01-02"),
				w.start.Format("2006-01-02"), w.end.Format("2006-01-02"),
				c.start.Format("2006-01-02"), c.end.Format("2006-01-02"))
		}
	}
}

func TestPageWindows(t *testing.T) {
	// Outside an announcement window: only the latest completed season.
	w := pageWindows(date(2026, time.November, 5))
	if len(w) != 1 || w[0].kind != "season" || w[0].label != "Итоги лета 2026" {
		t.Fatalf("pageWindows(Nov 5) = %+v, want just the summer recap", w)
	}
	// December 15: the year recap plus the active autumn window, nothing extra.
	w = pageWindows(date(2026, time.December, 15))
	if len(w) != 2 || w[0].kind != "year" || w[1].kind != "season" || w[1].label != "Итоги осени 2026" {
		t.Fatalf("pageWindows(Dec 15) = %+v, want year + autumn", w)
	}
	// The banner logic is unchanged: nothing is announced in November.
	if a := activeWrappedWindows(date(2026, time.November, 5)); len(a) != 0 {
		t.Fatalf("activeWrappedWindows(Nov 5) = %+v, want none", a)
	}
}
