package catalog

import (
	"math"
	"testing"
	"time"
)

// unitVec builds a 3-d unit vector at the given cosine to (1,0,0).
func unitVec(cos float64) []float32 {
	return []float32{float32(cos), float32(math.Sqrt(1 - cos*cos)), 0}
}

func TestNormTitle(t *testing.T) {
	cases := []struct{ in, exact, base string }{
		{"Don't  Ask Me Why ", "don't ask me why", "don't ask me why"},
		{"Red Velvet (Black Sun Empire VIP)", "red velvet (black sun empire vip)", "red velvet"},
		{"Song [Remastered 2011] (Live)", "song [remastered 2011] (live)", "song"},
		{"(Untitled)", "(untitled)", "(untitled)"},
		{"Don\u2019t Ask Me Why", "don't ask me why", "don't ask me why"},
		{"Don\u00b4t Ask Me Why", "don't ask me why", "don't ask me why"},
	}
	for _, c := range cases {
		e, b := normTitle(c.in)
		if e != c.exact || b != c.base {
			t.Errorf("normTitle(%q) = %q/%q, want %q/%q", c.in, e, b, c.exact, c.base)
		}
	}
}

func TestBuildDupGroups(t *testing.T) {
	items := []dupItem{
		{id: "a1", artist: "A", title: "Don't Ask Me Why", bitrate: 320},
		{id: "a2", artist: "A", title: "don't  ask me why", bitrate: 128},
		{id: "a3", artist: "A", title: "Red Velvet", bitrate: 320},
		{id: "a4", artist: "A", title: "Red Velvet (VIP)", bitrate: 320},
		{id: "a5", artist: "A", title: "The One", bitrate: 320},
		{id: "a6", artist: "A", title: "The One (Live)", bitrate: 320},
		{id: "b1", artist: "B", title: "Don't Ask Me Why", bitrate: 320},
		{id: "n1", artist: "", title: "Intro", bitrate: 320},
		{id: "n2", artist: "", title: "Intro", bitrate: 320},
		{id: "a7", artist: "A", title: "Song", bitrate: 320},
		{id: "a8", artist: "A", title: "Song", bitrate: 320},
	}
	vecs := [][]float32{
		unitVec(1), unitVec(1), // identical copies
		unitVec(1), unitVec(0.95), // VIP: remaster-grade sound match, bracketed title
		unitVec(1), unitVec(0.85), // live version: same base title, different sound
		unitVec(1),
		unitVec(1), unitVec(1),
		unitVec(1), unitVec(0.7), // same title: one song whatever the take
	}
	canon, members := buildDupGroups(items, func(i int) []float32 { return vecs[i] })
	same := func(i, j int) bool { return canon[i] == canon[j] }
	if !same(0, 1) {
		t.Error("identical copies must be grouped")
	}
	if canon[0] != 0 {
		t.Errorf("representative must be the best bitrate (a1), got row %d", canon[0])
	}
	if !same(2, 3) {
		t.Error("VIP with near-identical sound must be grouped")
	}
	if same(4, 5) {
		t.Error("live version with different sound must stay apart")
	}
	if same(0, 6) {
		t.Error("different artists never group")
	}
	if same(7, 8) {
		t.Error("tracks without an artist never group")
	}
	if !same(9, 10) {
		t.Error("identical title of one artist is one song, whatever the sound")
	}
	if len(members) != 3 {
		t.Errorf("want 3 groups of 2+, got %d", len(members))
	}
}

// testIndex builds an in-memory index straight from rows (no DB).
func testIndex(items []dupItem, vecs [][]float32) *embIndex {
	dim := len(vecs[0])
	idx := &embIndex{dim: dim, byID: map[string]int{}, loadedAt: time.Now()}
	for i, it := range items {
		idx.ids = append(idx.ids, it.id)
		idx.art = append(idx.art, it.artist)
		idx.byID[it.id] = i
		idx.vecs = append(idx.vecs, vecs[i]...)
	}
	idx.canon, idx.members = buildDupGroups(items, func(i int) []float32 { return vecs[i] })
	return idx
}

func TestNeighborsCollapseDuplicates(t *testing.T) {
	items := []dupItem{
		{id: "seed", artist: "A", title: "Seed"},
		{id: "seed-copy", artist: "A", title: "Seed", bitrate: 320},
		{id: "x1", artist: "B", title: "X", bitrate: 320},
		{id: "x2", artist: "B", title: "X", bitrate: 128}, // copy of x1
		{id: "y", artist: "C", title: "Y"},
		{id: "far", artist: "D", title: "Far"},
	}
	vecs := [][]float32{unitVec(1), unitVec(1), unitVec(0.98), unitVec(0.98), unitVec(0.9), unitVec(-0.5)}
	idx := testIndex(items, vecs)
	hits := idx.neighbors("seed", 3)
	if len(hits) != 3 {
		t.Fatalf("want 3 hits, got %d: %+v", len(hits), hits)
	}
	if hits[0].ID != "x1" || hits[1].ID != "y" || hits[2].ID != "far" {
		t.Errorf("want x1,y,far (copies collapsed, own copy excluded), got %s,%s,%s", hits[0].ID, hits[1].ID, hits[2].ID)
	}
	if idx.neighbors("unknown", 3) != nil {
		t.Error("unknown id must give no hits")
	}
	got := idx.expandGroups([]string{"x2", "y"})
	if len(got) != 3 {
		t.Errorf("expandGroups must add the other copy: %v", got)
	}
}

func TestExploreSkipsKnownArtistsAndAnchors(t *testing.T) {
	items := []dupItem{
		{id: "anchor", artist: "A", title: "Anchor"},
		{id: "anchor-copy", artist: "A", title: "Anchor"},
		{id: "known", artist: "K", title: "Known"},
		{id: "novel1", artist: "N1", title: "One"},
		{id: "novel2", artist: "N2", title: "Two"},
		{id: "noartist", artist: "", title: "Zero"},
	}
	vecs := [][]float32{unitVec(1), unitVec(1), unitVec(0.99), unitVec(0.97), unitVec(0.8), unitVec(0.99)}
	idx := testIndex(items, vecs)
	novel := func(a string) bool { return a != "" && a != "K" }
	hits := idx.explore([]string{"anchor", "missing"}, 10, novel)
	if len(hits) != 2 || hits[0].ID != "novel1" || hits[1].ID != "novel2" {
		t.Fatalf("want novel1,novel2 got %+v", hits)
	}
	if idx.explore([]string{"missing"}, 10, novel) != nil {
		t.Error("no anchors in the index → no exploration")
	}
	aff := idx.affinity([]string{"known", "novel2", "missing"}, []string{"anchor"})
	if math.Abs(float64(aff["known"])-0.99) > 1e-3 || math.Abs(float64(aff["novel2"])-0.8) > 1e-3 {
		t.Errorf("affinity: %v", aff)
	}
	if _, ok := aff["missing"]; ok {
		t.Error("tracks outside the index must be absent")
	}
}
