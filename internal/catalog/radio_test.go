package catalog

import "testing"

func TestParseStreamTitle(t *testing.T) {
	cases := []struct{ in, want string }{
		{"StreamTitle='Daft Punk - Around the World';StreamUrl='http://x';", "Daft Punk - Around the World"},
		{"StreamTitle='Just a title';", "Just a title"},
		{"StreamTitle='Padded';\x00\x00\x00", "Padded"},
		{"StreamUrl='http://x';", ""},
		{"", ""},
		{"StreamTitle='';", ""},
	}
	for _, c := range cases {
		if got := parseStreamTitle(c.in); got != c.want {
			t.Errorf("parseStreamTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
