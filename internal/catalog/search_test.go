package catalog

import "testing"

// Any double quotes — straight, typographic (phones/macOS) or mixed — must put
// the search into exact-phrase mode; the old code knew only three fixed pairs,
// so a “quoted” query from a phone silently ran as ordinary FTS.
func TestExactQuery(t *testing.T) {
	cases := []struct {
		in    string
		want  string
		exact bool
	}{
		{`"Скажи"`, "Скажи", true},
		{"«Скажи»", "Скажи", true},
		{"„Скажи“", "Скажи", true},
		{"“Сплин - Скажи”", "Сплин - Скажи", true},
		{"„Скажи”", "Скажи", true},
		{"\"  время   года \"", "время года", true},
		{"Скажи", "Скажи", false},
		{`""`, `""`, false},
		{`"Скажи`, `"Скажи`, false},
	}
	for _, c := range cases {
		got, exact := exactQuery(c.in)
		if got != c.want || exact != c.exact {
			t.Errorf("exactQuery(%q) = %q,%v; want %q,%v", c.in, got, exact, c.want, c.exact)
		}
	}
}

// The phrase is a literal for ILIKE: wildcard characters inside it are escaped.
func TestLikePattern(t *testing.T) {
	if got := likePattern(`100% _pure_ \ phrase`); got != `%100\% \_pure\_ \\ phrase%` {
		t.Fatalf("likePattern = %q", got)
	}
	if got := searchArg("words", false); got != "words" {
		t.Fatalf("searchArg(non-exact) = %q, want the words untouched", got)
	}
	if got := searchArg("a_b", true); got != `%a\_b%` {
		t.Fatalf("searchArg(exact) = %q", got)
	}
}
