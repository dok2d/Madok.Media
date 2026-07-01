package catalog

import "testing"

func TestGroupNameForPath(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		bases []string
		want  string
	}{
		// Parent collection assigned as the section dir.
		{"parent-assigned", "/audiobooks/War and Peace/ch01.mp3", []string{"/audiobooks"}, "War and Peace"},
		// The book's OWN folder assigned as the section dir (the "каша" case).
		{"leaf-assigned", "/audiobooks/War and Peace/ch01.mp3", []string{"/audiobooks/War and Peace"}, "War and Peace"},
		// Two books each in their folder → two distinct groups.
		{"other-book", "/audiobooks/Dune/ch01.mp3", []string{"/audiobooks"}, "Dune"},
		// A file sitting directly in the section dir groups under that folder's name.
		{"flat", "/podcasts/single.mp3", []string{"/podcasts"}, "podcasts"},
		// Windows separators normalize.
		{"windows", `C:\Media\Audiobooks\Dune\ch1.mp3`, []string{"C:/Media/Audiobooks"}, "Dune"},
		// Not under any base → ungrouped.
		{"outside", "/elsewhere/x.mp3", []string{"/audiobooks"}, ""},
	}
	for _, c := range cases {
		if got := groupNameForPath(c.path, c.bases); got != c.want {
			t.Errorf("%s: groupNameForPath(%q,%v) = %q, want %q", c.name, c.path, c.bases, got, c.want)
		}
	}
}
