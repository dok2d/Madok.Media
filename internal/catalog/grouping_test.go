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
		// Podcast with season subfolders groups by the PODCAST, not the season.
		{"nested", "/podcasts/МойПодкаст/Сезон 1/ep01.mp3", []string{"/podcasts"}, "МойПодкаст"},
	}
	for _, c := range cases {
		if got := groupNameForPath(c.path, c.bases); got != c.want {
			t.Errorf("%s: groupNameForPath(%q,%v) = %q, want %q", c.name, c.path, c.bases, got, c.want)
		}
	}
}

func TestGroupSegmentsForPath(t *testing.T) {
	cases := []struct {
		path       string
		bases      []string
		group, sub string
	}{
		{"/podcasts/Пилигрим/ep1.mp3", []string{"/podcasts"}, "Пилигрим", ""},
		{"/podcasts/Пилигрим/Сезон 1/ep1.mp3", []string{"/podcasts"}, "Пилигрим", "Сезон 1"},
		// Deeper levels fold into the second-level subgroup.
		{"/podcasts/Пилигрим/Сезон 1/бонусы/ep9.mp3", []string{"/podcasts"}, "Пилигрим", "Сезон 1"},
		// Season dirs of DIFFERENT podcasts must not collapse into one bucket.
		{"/podcasts/Другой/Сезон 1/ep1.mp3", []string{"/podcasts"}, "Другой", "Сезон 1"},
		{"/podcasts/loose.mp3", []string{"/podcasts"}, "podcasts", ""},
		// Podcast folders assigned ONE BY ONE (no common assigned parent): each
		// base is a card; season dirs stay INSIDE their podcast instead of
		// leaking to the top level next to other podcasts' names.
		{"/pods/Foo/Сезон 1/ep1.mp3", []string{"/pods/Foo", "/pods/Bar"}, "Foo", "Сезон 1"},
		{"/pods/Foo/ep0.mp3", []string{"/pods/Foo", "/pods/Bar"}, "Foo", ""},
		{"/pods/Bar/ep1.mp3", []string{"/pods/Foo", "/pods/Bar"}, "Bar", ""},
		// A base assigned INSIDE a broader assigned base is a deliberate card;
		// the outer base keeps collection semantics for everything else.
		// (Longest base first — mirrors sectionDirBases ordering.)
		{"/podcasts/Особый/Сезон 2/ep1.mp3", []string{"/podcasts/Особый", "/podcasts"}, "Особый", "Сезон 2"},
		{"/podcasts/Обычный/Сезон 1/ep1.mp3", []string{"/podcasts/Особый", "/podcasts"}, "Обычный", "Сезон 1"},
	}
	for _, c := range cases {
		g, sub := groupSegmentsForPath(c.path, c.bases, basesAsCards(c.bases))
		if g != c.group || sub != c.sub {
			t.Errorf("groupSegmentsForPath(%q) = (%q,%q), want (%q,%q)", c.path, g, sub, c.group, c.sub)
		}
	}
}
