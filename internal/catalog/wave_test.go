package catalog

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func day(n float64) time.Duration { return time.Duration(n * 24 * float64(time.Hour)) }

func TestEventWeight(t *testing.T) {
	cases := []struct {
		name string
		e    tasteEvent
		w    float64
		skip bool
	}{
		{"completed flag", tasteEvent{Completed: true, Duration: 0}, wCompleted, false},
		{"heard 95%", tasteEvent{Played: 190, Duration: 200}, wCompleted, false},
		{"wave skip", tasteEvent{Context: "wave", Played: 10, Duration: 200}, wWaveSkip, true},
		{"wave half", tasteEvent{Context: "wave", Played: 120, Duration: 200}, wPartial, false},
		{"wave grey zone", tasteEvent{Context: "wave", Played: 80, Duration: 200}, 0, false},
		{"album quick exit is noise", tasteEvent{Context: "album", Played: 10, Duration: 200}, 0, false},
		{"album partial", tasteEvent{Context: "", Played: 80, Duration: 200}, wPartial, false},
		{"unknown duration", tasteEvent{Context: "wave", Played: 0, Duration: 0}, 0, false},
	}
	for _, c := range cases {
		w, skip := eventWeight(c.e)
		if w != c.w || skip != c.skip {
			t.Errorf("%s: got %.1f/%v want %.1f/%v", c.name, w, skip, c.w, c.skip)
		}
	}
}

func TestPlaylistWeight(t *testing.T) {
	if playlistWeight(5) != wPlaylistMax || playlistWeight(10) != wPlaylistMax {
		t.Error("small playlists get full weight")
	}
	if w := playlistWeight(234); math.Abs(w-0.413) > 0.01 {
		t.Errorf("234 tracks → %.3f, want ≈0.41", w)
	}
	if playlistWeight(100000) != wPlaylistMin {
		t.Error("floor")
	}
}

func TestBuildTaste(t *testing.T) {
	now := time.Now()
	var in tasteInput
	// A: three full listens. B: one full listen, five wave skips → net negative.
	for i := 0; i < 3; i++ {
		in.Events = append(in.Events, tasteEvent{TrackID: "a-track", ArtistID: "A", GenreID: "g1", Genre: "rusrock", Year: 1996, BPM: 120, Completed: true, Age: day(1)})
	}
	in.Events = append(in.Events, tasteEvent{TrackID: "b-good", ArtistID: "B", GenreID: "g2", Completed: true, Age: day(1)})
	for i := 0; i < 5; i++ {
		in.Events = append(in.Events, tasteEvent{TrackID: "b-skip", ArtistID: "B", GenreID: "g2", Context: "wave", Played: 3, Duration: 240, Age: day(float64(i * 10))})
	}
	// an old skip outside the memory window still counts against the artist but is not excluded
	in.Events = append(in.Events, tasteEvent{TrackID: "b-old-skip", ArtistID: "B", Context: "wave", Played: 0, Duration: 240, Age: day(40)})
	in.Curated = append(in.Curated, curatedTrack{TrackID: "c-fav", ArtistID: "C", GenreID: "g3", Genre: "dnb", BPM: 174})
	for i := 0; i < 100; i++ {
		in.Curated = append(in.Curated, curatedTrack{TrackID: "d" + string(rune('a'+i%26)) + string(rune('a'+i/26)), ArtistID: "D", PlaylistID: "big"})
	}
	in.Dislikes = map[string]int{"E": 3}
	p := buildTaste(in, now)

	if p.artist["A"] <= 0 || p.artist["C"] <= 0 || p.artist["D"] <= 0 {
		t.Errorf("positive artists must have affinity: %v", p.artist)
	}
	if _, ok := p.artist["B"]; ok || p.known["B"] {
		t.Errorf("artist with net-negative signal must drop out: %v known=%v", p.artist["B"], p.known["B"])
	}
	if !p.skipped["b-skip"] {
		t.Error("recently skipped wave track must be remembered")
	}
	if p.skipped["b-old-skip"] {
		t.Error("skip older than the memory window must not be excluded")
	}
	if p.badArt["E"] != 1 {
		t.Errorf("single disliked artist normalises to 1, got %v", p.badArt["E"])
	}
	if len(p.anchors) == 0 || (p.anchors[0].ID != "a-track" && p.anchors[0].ID != "c-fav") {
		t.Errorf("strongest anchors are the favourite and the thrice-heard track, got %+v", p.anchors[:1])
	}
	for _, a := range p.anchors {
		if a.ID == "b-skip" {
			t.Error("skipped tracks are not anchors")
		}
	}
	// 100-track playlist: 100 × 0.63 = 63 → still below the explicit favourite+listens? No —
	// but bounded: ln scale keeps the gap small.
	if p.artist["D"] > 1 || p.artist["A"] < 0.4 {
		t.Errorf("normalisation: A=%.2f D=%.2f", p.artist["A"], p.artist["D"])
	}
	if top := topKeys(p.artist, 2); len(top) != 2 {
		t.Errorf("topKeys: %v", top)
	}
}

func TestKeyAffinity(t *testing.T) {
	cases := []struct {
		k1, s1, k2, s2 string
		want           float64
	}{
		{"C", "major", "C", "major", 1},
		{"C", "major", "A", "minor", 0.75},
		{"A", "minor", "C", "major", 0.75},
		{"C", "major", "G", "major", 0.5},
		{"C", "major", "F", "major", 0.5},
		{"C", "major", "C", "minor", 0.25},
		{"C", "major", "F#", "major", 0},
		{"C", "", "C", "major", 0.75},
		{"", "", "C", "major", 0},
		{"Db", "minor", "C#", "minor", 1},
	}
	for _, c := range cases {
		if got := keyAffinity(c.k1, c.s1, c.k2, c.s2); got != c.want {
			t.Errorf("keyAffinity(%s %s, %s %s) = %v want %v", c.k1, c.s1, c.k2, c.s2, got, c.want)
		}
	}
}

func TestMoodTagsAndGenres(t *testing.T) {
	relax := waveMoods["relax"]
	if s := moodTagScore(map[string]float64{"ambient": 0.6, "chillout": 0.3}, relax); math.Abs(s-0.9) > 1e-9 {
		t.Errorf("relax boost: %v", s)
	}
	if s := moodTagScore(map[string]float64{"metal": 0.7, "punk": 0.5}, relax); s != -1 {
		t.Errorf("relax avoid clamps at -1: %v", s)
	}
	if moodTagScore(nil, relax) != 0 {
		t.Error("no tags → neutral")
	}
	if !matchAny("rusrock", waveMoods["drive"].boost) || matchAny("tradjazz", waveMoods["drive"].boost) {
		t.Error("genre substrings")
	}
	if !matchAny("tradjazz", waveMoods["drive"].avoid) {
		t.Error("jazz is avoided in drive")
	}
	if moodByName("nope").name != "work" {
		t.Error("unknown mood falls back to work")
	}
}

func fixedRnd(v float64) func() float64 { return func() float64 { return v } }

func baseCtx(prof *tasteProfile) *scoreCtx {
	return &scoreCtx{mood: waveMoods["work"], prof: prof, sessArt: map[string]int{},
		recentArt: map[string]bool{}, recentGen: map[string]int{}, rnd: fixedRnd(0)}
}

func TestScoreMoodNovelSoundAlikeBeatsFatiguedFavourite(t *testing.T) {
	prof := buildTaste(tasteInput{}, time.Now())
	prof.artist["A"] = 1
	prof.known["A"] = true
	x := baseCtx(prof)
	fav := &waveCand{id: "1", artist: "A", bpm: 112, source: srcExploit}
	novel := &waveCand{id: "2", artist: "N", bpm: 112, mlSim: 0.95, source: srcExplore}
	if scoreMood(fav, x) <= scoreMood(novel, x) {
		t.Fatal("fresh session: the favourite artist must still win")
	}
	x.sessArt["A"] = 6
	x.recentArt["A"] = true
	if scoreMood(fav, x) >= scoreMood(novel, x) {
		t.Errorf("after six plays the fatigued favourite (%.2f) must lose to a novel sound-alike (%.2f)",
			scoreMood(fav, x), scoreMood(novel, x))
	}
}

func TestScoreMoodSkipSteersAwayFromArtist(t *testing.T) {
	prof := buildTaste(tasteInput{}, time.Now())
	x := baseCtx(prof)
	x.last = &waveCand{id: "last", artist: "A", genre: "g", bpm: 112}
	x.artistShift, x.genreShift = -3.0, -1.0 // what a skip sets
	same := &waveCand{id: "1", artist: "A", genre: "g", bpm: 112}
	other := &waveCand{id: "2", artist: "B", genre: "h", bpm: 112}
	if scoreMood(same, x) >= scoreMood(other, x) {
		t.Error("after a skip the same artist/genre must rank below a neutral alternative")
	}
	x.artistShift, x.genreShift = 0.5, 1.8 // full listen
	if scoreMood(same, x) <= scoreMood(other, x) {
		t.Error("after a full listen the same genre must rank above")
	}
}

func TestScoreMoodRespectsMoodColouring(t *testing.T) {
	prof := buildTaste(tasteInput{}, time.Now())
	x := baseCtx(prof)
	x.mood = waveMoods["relax"]
	amb := &waveCand{id: "1", artist: "A", genreName: "ambientgenre", bpm: 70, tags: map[string]float64{"ambient": 0.5}}
	metal := &waveCand{id: "2", artist: "B", genreName: "thrashmetal", bpm: 70, tags: map[string]float64{"metal": 0.6}}
	if scoreMood(amb, x)-scoreMood(metal, x) < 3 {
		t.Errorf("relax must strongly prefer ambient (%.2f) over metal (%.2f)", scoreMood(amb, x), scoreMood(metal, x))
	}
}

func TestScoreSeededGradedByRank(t *testing.T) {
	prof := buildTaste(tasteInput{}, time.Now())
	x := baseCtx(prof)
	x.seed = &waveCand{id: "seed", artist: "S", genre: "g", bpm: 174, year: 2007}
	x.knnSize = 1000
	mk := func(rank int) *waveCand { return &waveCand{id: "c", artist: "X", bpm: 174, mlRank: rank} }
	s1, s500, s0 := scoreSeeded(mk(1), x), scoreSeeded(mk(500), x), scoreSeeded(mk(0), x)
	far := &waveCand{id: "far", artist: "X", bpm: 174, mlSim: 0.5}
	near := &waveCand{id: "near", artist: "X", bpm: 174, mlSim: 0.97}
	if scoreSeeded(near, x) <= scoreSeeded(far, x) {
		t.Error("outside the KNN the raw cosine to the seed still grades candidates")
	}
	if !(s1 > s500 && s500 > s0) {
		t.Errorf("rank must grade smoothly: r1=%.2f r500=%.2f out=%.2f", s1, s500, s0)
	}
	if s1-s0 < 2 || s1-s500 > 1.5 {
		t.Errorf("gradient: r1-out=%.2f r1-r500=%.2f", s1-s0, s1-s500)
	}
	own := &waveCand{id: "o", artist: "S", genre: "g", bpm: 174, mlRank: 1}
	other := &waveCand{id: "p", artist: "X", genre: "g", bpm: 174, mlRank: 1}
	if scoreSeeded(own, x) <= scoreSeeded(other, x) {
		t.Error("the seed artist gets a small bonus")
	}
	x.recentArt["S"] = true
	if scoreSeeded(own, x) >= scoreSeeded(other, x) {
		t.Error("…but is capped while it is among the recent picks")
	}
}

func TestDrawIndexDistribution(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	counts := make([]int, drawTop)
	const n = 20000
	for i := 0; i < n; i++ {
		counts[drawIndex(100, r.Float64)]++
	}
	top := float64(counts[0]) / n
	if top < 0.25 || top > 0.33 {
		t.Errorf("top pick share %.3f, want ≈0.29", top)
	}
	if counts[drawTop-1] == 0 {
		t.Error("the last of the top candidates must still be reachable")
	}
	if drawIndex(0, r.Float64) != -1 || drawIndex(1, r.Float64) != 0 {
		t.Error("edge cases")
	}
}

func TestExploreShare(t *testing.T) {
	if exploreShare(false, 0) != 0.35 || exploreShare(true, 0.1) != 0.5 || exploreShare(true, 0.95) != 0.3 || exploreShare(true, 0.6) != 0.35 {
		t.Error("explore share schedule")
	}
}

func TestMoodAnchors(t *testing.T) {
	p := &tasteProfile{anchors: []tasteAnchor{
		{ID: "slow-jazz", W: 9, BPM: 70, Genre: "tradjazz"},
		{ID: "halftime-dnb", W: 8.5, BPM: 87, Genre: "electronics", Tags: map[string]float64{"electronic": 0.5, "dance": 0.15, "electro": 0.15}},
		{ID: "fast-rock", W: 8, BPM: 150, Genre: "rusrock"},
		{ID: "mid-elec", W: 7, BPM: 120, Genre: "electronics"},
		{ID: "no-bpm", W: 6, BPM: 0, Genre: "indie"},
		{ID: "x1", W: 5, BPM: 130, Genre: "rock"},
		{ID: "x2", W: 4, BPM: 130, Genre: "rock"},
	}}
	got := moodAnchors(p, waveMoods["drive"], 16)
	want := map[string]bool{"fast-rock": true, "mid-elec": true, "no-bpm": true, "x1": true, "x2": true}
	if len(got) != len(want) {
		t.Fatalf("drive anchors: %v", got)
	}
	for _, id := range got {
		if !want[id] {
			t.Errorf("drive must skip slow jazz (BPM window + avoided genre): %v", got)
		}
	}
	// relax: only slow-jazz and no-bpm fit (the half-tempo dnb is rejected by its sound tags)
	// → fewer than the minimum → fall back to the strongest overall
	if got := moodAnchors(p, waveMoods["relax"], 3); len(got) != 3 || got[0] != "slow-jazz" {
		t.Errorf("fallback to strongest overall: %v", got)
	}
	// calm fits only slow-jazz and no-bpm → below the minimum → strongest overall again
	if got := moodAnchors(p, waveMoods["calm"], 2); len(got) != 2 || got[1] != "halftime-dnb" {
		t.Errorf("fallback keeps the raw strength order: %v", got)
	}
	if got := moodAnchors(p, waveMoods["work"], 16); len(got) != 5 {
		t.Errorf("work: halftime dnb (87) fits the window and its tags do not argue against work: %v", got)
	}
}
