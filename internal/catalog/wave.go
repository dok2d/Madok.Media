package catalog

// «Моя волна» — personal infinite radio. One request = one next track:
//
//	taste profile (taste.go) → candidate pools → scoring in Go → weighted draw
//
// Candidate pools are a few thousand tracks, not the whole library:
//   - exploit — tracks of the listener's top artists (SQL sample within the
//     mood's BPM window);
//   - explore — tracks that SOUND like what the listener loves (MusiCNN
//     embeddings: best cosine to the mood's anchor tracks) by artists never
//     played — the discovery source; a fixed share of picks (exploreShare) is
//     drawn from here, because in practice such picks were finished more often
//     than the «safe» ones;
//   - genre — a small random sample of the favourite genres: variety that
//     survives without ML; cold start falls back to a library-wide sample;
//   - seeded wave («волна по треку») — the seed's nearest neighbours graded by
//     rank, plus the seed artist (capped), Deezer-similar artists and
//     same-genre tracks of top artists.
//
// Scoring is plain Go (scoreMood / scoreSeeded) so every rule is unit-testable;
// SQL only fetches rows. Copies of one recording (embIndex duplicate groups)
// are one entry: «played», «skipped» and the seed itself cover all copies.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

var uuidLikeRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// ── moods ─────────────────────────────────────────────────────────────

type waveMood struct {
	name   string
	lo, hi int     // hard BPM window (NULL bpm always allowed, with a small penalty)
	center float64 // soft target: score decays with distance from it
	dc     float64 // danceability target (Essentia ~0..3); NULL descriptor = neutral
	// Жанровая окраска: подстроки имени жанра (яндексовые слаги: rusrock,
	// estrada, phonkgenre, vgm, naturesounds…) — работает и без анализа.
	// «hard» сознательно широкий: hardcore + hard rock + hardrock.
	boost, avoid []string
	// Авто-теги MusiCNN (MSD-50) — независимое от тегов файла мнение о
	// настроении самого звука. Имена — как в msd-musicnn-1.json; теги вроде
	// party/happy/sad в реальной библиотеке почти не превышают порог 0.1,
	// поэтому опираемся на жанровые и характерные (ambient, chillout, dance…).
	mlBoost, mlAvoid []string
}

// Mood presets. BPM windows overlap on purpose — the center steers the feel,
// the window only cuts obvious outliers.
var waveMoods = map[string]waveMood{
	"relax": {name: "relax", lo: 0, hi: 95, center: 68, dc: 0.7, // сон, чтение, фон без ритма
		boost:   []string{"ambient", "classical", "instrumental", "jazz", "lounge", "meditat", "relax", "nature", "new age", "newage", "downtempo", "soundtrack", "score", "piano"},
		avoid:   []string{"metal", "punk", "hard", "drum", "dnb", "dance", "techno", "rap", "hip", "edm", "step", "phonk", "trance", "electro", "podcast"},
		mlBoost: []string{"ambient", "chillout", "instrumental", "acoustic", "easy listening", "Mellow", "jazz"},
		mlAvoid: []string{"metal", "heavy metal", "hard rock", "punk", "dance", "electro", "Hip-Hop", "House"}},
	"calm": {name: "calm", lo: 0, hi: 115, center: 82, dc: 0.9, // спокойное
		boost:   []string{"indie", "folk", "soul", "blues", "jazz", "downtempo", "bard", "country", "gospel", "celtic", "estrada", "vocal"},
		avoid:   []string{"metal", "hard", "techno", "punk", "edm", "dnb", "drum", "phonk", "step", "electro", "podcast"},
		mlBoost: []string{"folk", "acoustic", "soul", "blues", "indie", "chillout", "easy listening", "country", "oldies", "Mellow"},
		mlAvoid: []string{"metal", "heavy metal", "hard rock", "punk", "dance", "electro", "House", "Hip-Hop"}},
	"work": {name: "work", lo: 85, hi: 140, center: 112, dc: 1.1, // рабочее — ровный фон
		boost:   []string{"electro", "synth", "indie", "instrumental", "house", "idm", "triphop", "newwave", "soundtrack", "score", "vgm", "videogame", "downtempo"},
		avoid:   []string{"meditat", "nature", "hardcor", "deathmetal", "death metal", "blackmetal", "extrememetal", "fairytal", "children", "podcast"},
		mlBoost: []string{"electronic", "electronica", "instrumental", "ambient", "chillout", "indie", "experimental", "House"},
		mlAvoid: []string{"heavy metal", "hard rock", "punk", "country"}},
	"party": {name: "party", lo: 95, hi: 135, center: 122, dc: 1.5, // танцевальный пульс
		boost:   []string{"dance", "disco", "house", "pop", "funk", "edm", "electro", "rnb", "reggaeton", "ska"},
		avoid:   []string{"ambient", "classical", "folk", "meditat", "nature", "relax", "bard", "shanson", "fairytal", "children", "podcast"},
		mlBoost: []string{"dance", "House", "electro", "pop", "funk", "rnb", "Hip-Hop", "electronic"},
		mlAvoid: []string{"ambient", "instrumental", "folk", "acoustic", "classic rock", "easy listening", "blues", "jazz"}},
	"drive": {name: "drive", lo: 110, hi: 1000, center: 142, dc: 1.3,
		boost:   []string{"rock", "metal", "punk", "alternative", "industrial", "rnr", "grunge"},
		avoid:   []string{"ambient", "classical", "jazz", "meditat", "nature", "relax", "lounge", "estrada", "bard", "shanson", "newage", "new age", "fairytal", "children", "podcast"},
		mlBoost: []string{"rock", "hard rock", "metal", "heavy metal", "punk", "alternative", "alternative rock", "classic rock", "indie rock", "guitar"},
		mlAvoid: []string{"ambient", "chillout", "easy listening", "acoustic", "jazz", "folk"}},
	"sport": {name: "sport", lo: 125, hi: 1000, center: 165, dc: 1.4, // бег/тренировка
		boost:   []string{"edm", "trance", "techno", "dnb", "drum", "neurofunk", "liquid", "electro", "hip", "rap", "phonk", "breakbeat", "step", "bass", "halftime", "garage"},
		avoid:   []string{"ambient", "classical", "jazz", "folk", "meditat", "nature", "relax", "lounge", "bard", "shanson", "estrada", "newage", "new age", "fairytal", "children", "podcast"},
		mlBoost: []string{"dance", "electro", "electronic", "House", "Hip-Hop", "metal", "punk", "hard rock"},
		mlAvoid: []string{"ambient", "chillout", "acoustic", "easy listening", "folk", "jazz", "blues", "oldies", "country"}},
}

func moodByName(name string) waveMood {
	if m, ok := waveMoods[name]; ok {
		return m
	}
	return waveMoods["work"]
}

// ── tunables ──────────────────────────────────────────────────────────

const (
	explorePool    = 1500 // ML sound-alikes of unknown artists per mood
	exploitPool    = 1200 // random tracks of the top artists
	exploitArtists = 60
	genrePool      = 400 // random tracks of the top genres
	genreTop       = 4
	coldPool       = 400 // library-wide sample when nothing else is known
	moodAnchorsN   = 16  // anchor tracks per mood for the explore scan
	seedKNN        = 1000
	seedArtistPool = 40
	simArtistPool  = 150
	seedGenrePool  = 120
	drawTop        = 12 // weighted draw among the top candidates (drawDecay^rank)
	drawDecay      = 0.72
	exploreMinPool = 4

	// mood wave weights
	wArtAff         = 3.0
	wGenAff         = 2.0
	wDecAff         = 0.6
	wML             = 2.2 // normalised best cosine to the mood anchors
	wNovel          = 0.6 // artist never played: discovery is worth a nudge
	wFav            = 0.35
	wDislike        = 1.5
	wMoodGenreBoost = 1.0
	wMoodGenreAvoid = 1.8
	wMoodTags       = 2.5 // auto-tag probabilities are small (0.1–0.5), hence the scale
	wKey            = 0.4
	wRecentArtist   = 2.0 // artist among the last few picks
	wSessionArtist  = 1.2 // × ln(1+plays of the artist this session)
	wRecentGenre    = 0.3 // × genre count among the last few picks
	jitter          = 0.5

	// seeded wave weights
	wSeedML        = 2.6 // × (1 − rank/K): graded, not a cliff
	wSeedCos       = 0.8 // × normalised cosine to the seed, for EVERY candidate
	wSeedGenre     = 0.6
	wSeedArtist    = 0.5
	wSeedArtistCap = 2.0 // extra penalty while the seed artist is among recent picks
	wSimArtist     = 0.6
	wSeedYear      = 0.5
	wSeedArtAff    = 0.6
	wSeedGenAff    = 0.3
	wSeedFav       = 0.3
)

// exploreShare is the probability that a mood-wave pick comes from the
// explore pool: more after a skip (the safe choice just failed), a bit less
// after a full listen (the listener is in a groove).
func exploreShare(hasLast bool, lastCompletion float64) float64 {
	switch {
	case hasLast && lastCompletion < 0.4:
		return 0.5
	case hasLast && lastCompletion >= 0.85:
		return 0.3
	default:
		return 0.35
	}
}

// ── request / candidates ──────────────────────────────────────────────

type waveNextReq struct {
	Mood           string   `json:"mood"`
	SeedTrackID    string   `json:"seed_track_id"` // non-empty → track-seeded wave (similar-to-this)
	LastTrackID    string   `json:"last_track_id"`
	LastCompletion float64  `json:"last_completion"` // 0..1 of the previous wave track
	Exclude        []string `json:"exclude"`         // already played in this wave session
}

// Pick sources — reported as "reason" in the response and in debug logs.
const (
	srcExplore = "explore"
	srcExploit = "exploit"
	srcGenre   = "genre"
	srcCold    = "cold"
	srcKNN     = "seed-knn"
	srcSeedArt = "seed-artist"
	srcSimArt  = "similar-artist"
	srcSeedGen = "seed-genre"
)

type waveCand struct {
	id, artist, genre string // ids
	genreName         string // lower-case
	year, bpm         int    // 0 = unknown
	dance             *float64
	key, scale        string
	tags              map[string]float64
	dur               float64
	fav               bool
	source            string
	mlSim             float64 // best cosine to the mood anchors (0 = unknown)
	mlRank            int     // seeded: 1-based rank among the seed's neighbours (0 = outside)
	score             float64
}

type wavePick struct {
	id, source string
	score      float64
}

// scoreCtx is everything scoring needs besides the candidate; built by the
// picker, constructed by hand in tests.
type scoreCtx struct {
	mood                    waveMood
	prof                    *tasteProfile
	last, seed              *waveCand
	seedSimArt              map[string]bool
	knnSize                 int
	artistShift, genreShift float64
	sessArt                 map[string]int
	recentArt               map[string]bool
	recentGen               map[string]int
	rnd                     func() float64
}

// ── scoring ───────────────────────────────────────────────────────────

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// mlNorm rescales a cosine to 0..1: random pairs sit around 0.3, the 200th
// neighbour of a track around 0.94, so 0.75 is «not alike» and 1 «the same».
func mlNorm(sim float64) float64 { return clamp((sim-0.75)/0.25, 0, 1) }

func matchAny(name string, subs []string) bool {
	if name == "" {
		return false
	}
	for _, s := range subs {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

// moodTagScore is −1..1: boost-tag probabilities minus avoid-tag probabilities.
func moodTagScore(tags map[string]float64, m waveMood) float64 {
	if len(tags) == 0 {
		return 0
	}
	var b, a float64
	for _, t := range m.mlBoost {
		b += tags[t]
	}
	for _, t := range m.mlAvoid {
		a += tags[t]
	}
	return clamp(b-a, -1, 1)
}

var pitchClass = map[string]int{
	"c": 0, "c#": 1, "db": 1, "d": 2, "d#": 3, "eb": 3, "e": 4, "f": 5, "f#": 6, "gb": 6,
	"g": 7, "g#": 8, "ab": 8, "a": 9, "a#": 10, "bb": 10, "b": 11, "cb": 11, "e#": 5, "b#": 0, "fb": 4,
}

// keyAffinity grades how smoothly two keys follow each other (Camelot-style):
// 1 same key and scale, 0.75 relative major/minor (C major ↔ A minor),
// 0.5 a fifth apart in the same scale, 0.25 parallel (same tonic, other
// scale), 0 otherwise or unknown.
func keyAffinity(k1, s1, k2, s2 string) float64 {
	p1, ok1 := pitchClass[strings.ToLower(strings.TrimSpace(k1))]
	p2, ok2 := pitchClass[strings.ToLower(strings.TrimSpace(k2))]
	if !ok1 || !ok2 {
		return 0
	}
	s1, s2 = strings.ToLower(s1), strings.ToLower(s2)
	if s1 == "" || s2 == "" {
		if p1 == p2 {
			return 0.75
		}
		return 0
	}
	m1, m2 := s1 == "minor", s2 == "minor"
	if m1 == m2 {
		switch {
		case p1 == p2:
			return 1
		case (p1-p2+12)%12 == 7 || (p2-p1+12)%12 == 7:
			return 0.5
		}
		return 0
	}
	maj, min := p1, p2
	if m1 {
		maj, min = p2, p1
	}
	switch {
	case (min-maj+12)%12 == 9:
		return 0.75
	case p1 == p2:
		return 0.25
	}
	return 0
}

// continuity rewards a smooth hand-off from the previous track and applies
// the client's skip/full-listen steering (artistShift/genreShift).
func continuity(c *waveCand, x *scoreCtx) float64 {
	if x.last == nil {
		return 0
	}
	s := 0.0
	if c.bpm > 0 && x.last.bpm > 0 {
		s -= math.Abs(float64(c.bpm-x.last.bpm)) / 45
	}
	s += wKey * keyAffinity(c.key, c.scale, x.last.key, x.last.scale)
	if c.artist != "" && c.artist == x.last.artist {
		s += x.artistShift
	}
	if c.genre != "" && c.genre == x.last.genre {
		s += x.genreShift
	}
	return s
}

// fatigue keeps one artist or genre from owning the session.
func fatigue(c *waveCand, x *scoreCtx) float64 {
	s := 0.0
	if c.artist != "" {
		if x.recentArt[c.artist] {
			s -= wRecentArtist
		}
		if n := x.sessArt[c.artist]; n > 0 {
			s -= wSessionArtist * math.Log1p(float64(n))
		}
	}
	if c.genre != "" {
		s -= wRecentGenre * float64(x.recentGen[c.genre])
	}
	return s
}

func scoreMood(c *waveCand, x *scoreCtx) float64 {
	p := x.prof
	s := wArtAff*p.artist[c.artist] + wGenAff*p.genre[c.genre]
	if c.year > 1900 {
		s += wDecAff * p.decade[c.year/10*10]
	}
	s += wML * mlNorm(c.mlSim)
	if c.artist != "" && !p.known[c.artist] {
		s += wNovel
	}
	if c.fav {
		s += wFav
	}
	s -= wDislike * p.badArt[c.artist]

	if c.bpm == 0 {
		s -= 0.3
	} else {
		s -= math.Abs(float64(c.bpm)-x.mood.center) / 40
	}
	if c.dance != nil {
		s -= math.Abs(*c.dance-x.mood.dc) / 1.5
	}
	if matchAny(c.genreName, x.mood.boost) {
		s += wMoodGenreBoost
	}
	if matchAny(c.genreName, x.mood.avoid) {
		s -= wMoodGenreAvoid
	}
	s += wMoodTags * moodTagScore(c.tags, x.mood)
	s += continuity(c, x) + fatigue(c, x)
	return s + x.rnd()*jitter
}

func scoreSeeded(c *waveCand, x *scoreCtx) float64 {
	p, seed := x.prof, x.seed
	s := 0.0
	if c.mlRank > 0 && x.knnSize > 0 {
		s += wSeedML * (1 - float64(c.mlRank-1)/float64(x.knnSize))
	}
	s += wSeedCos * mlNorm(c.mlSim)
	if c.genre != "" && c.genre == seed.genre {
		s += wSeedGenre
	}
	if c.artist != "" && c.artist == seed.artist {
		s += wSeedArtist
		if x.recentArt[c.artist] {
			s -= wSeedArtistCap
		}
	}
	if x.seedSimArt[c.artist] {
		s += wSimArtist
	}
	if c.year > 0 && seed.year > 0 {
		d := math.Min(math.Abs(float64(c.year-seed.year)), 20)
		s += wSeedYear * (1 - d/20)
	}
	if c.bpm > 0 && seed.bpm > 0 {
		s -= math.Abs(float64(c.bpm-seed.bpm)) / 40
	} else {
		s -= 0.2
	}
	if c.dance != nil && seed.dance != nil {
		s -= math.Abs(*c.dance-*seed.dance) / 1.5
	}
	s += wKey * keyAffinity(c.key, c.scale, seed.key, seed.scale)
	s += wSeedArtAff*p.artist[c.artist] + wSeedGenAff*p.genre[c.genre]
	if c.fav {
		s += wSeedFav
	}
	s -= wDislike * p.badArt[c.artist]
	s += continuity(c, x) + fatigue(c, x)
	return s + x.rnd()*jitter
}

// drawIndex picks among the top candidates instead of a hard argmax: rank i
// gets weight drawDecay^i (top ~29%, #2 ~21%, …). Even when score gaps are
// large the wave keeps sampling beyond the single best row.
func drawIndex(n int, rnd func() float64) int {
	if n <= 0 {
		return -1
	}
	if n > drawTop {
		n = drawTop
	}
	total, w := 0.0, 1.0
	weights := make([]float64, n)
	for i := range weights {
		weights[i] = w
		total += w
		w *= drawDecay
	}
	pick := rnd() * total
	for i, wi := range weights {
		if pick < wi {
			return i
		}
		pick -= wi
	}
	return n - 1
}

// ── HTTP ──────────────────────────────────────────────────────────────

func (s *Store) waveNext(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req waveNextReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid json")
		return
	}
	if req.Exclude == nil {
		req.Exclude = []string{}
	}
	// Ids go into SQL as ::uuid[] — one bad id from a client would fail every
	// request of the session (exclude accumulates on the client). Drop them.
	if req.SeedTrackID != "" && !uuidLikeRe.MatchString(req.SeedTrackID) {
		req.SeedTrackID = ""
	}
	if req.LastTrackID != "" && !uuidLikeRe.MatchString(req.LastTrackID) {
		req.LastTrackID = ""
	}
	valid := req.Exclude[:0]
	for _, id := range req.Exclude {
		if uuidLikeRe.MatchString(id) {
			valid = append(valid, id)
		}
	}
	req.Exclude = valid
	if len(req.Exclude) > 500 {
		req.Exclude = req.Exclude[len(req.Exclude)-500:]
	}

	ctx := r.Context()
	started := time.Now()
	fresh := req.LastTrackID == "" && len(req.Exclude) == 0
	prof, err := s.taste(ctx, uid, fresh)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	wp := &wavePicker{s: s, uid: uid, req: req, mood: moodByName(req.Mood), prof: prof,
		idx: s.ensureEmbeddings(ctx), rnd: rand.Float64}
	if err := wp.init(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// First pass avoids anything heard in the last 12h; a small library can
	// exhaust that, so the fallback only blocks the last 15 minutes.
	pick, err := wp.pick(ctx, 12)
	if err == nil && pick == nil {
		pick, err = wp.pick(ctx, 0.25)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if pick == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"track": nil})
		return
	}
	tracks, err := s.tracksByIDs(ctx, []string{pick.id})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if len(tracks) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"track": nil})
		return
	}
	s.markFavorites(ctx, uid, tracks)
	s.log.Debug("wave pick", "mood", wp.mood.name, "seeded", wp.seed != nil, "source", pick.source,
		"score", fmt.Sprintf("%.2f", pick.score), "anchors", len(wp.anchors),
		"took", time.Since(started).Round(time.Millisecond))
	writeJSON(w, http.StatusOK, map[string]interface{}{"track": &tracks[0], "reason": pick.source})
}

// ── picker ────────────────────────────────────────────────────────────

type wavePicker struct {
	s    *Store
	uid  string
	req  waveNextReq
	mood waveMood
	prof *tasteProfile
	idx  *embIndex
	rnd  func() float64

	artistShift, genreShift float64
	last, seed              *waveCand
	seedSimArt              map[string]bool
	sessArt                 map[string]int
	recentArt               map[string]bool
	recentGen               map[string]int
	anchors                 []string
}

// init derives per-session state: skip/full-listen steering, fatigue
// counters over the session, the previous track and the seed.
func (wp *wavePicker) init(ctx context.Context) error {
	// Связность радио: по умолчанию МЕНЯЕМ артиста (−1.0), но ДЕРЖИМ жанр
	// предыдущего трека (+1.2) — волна идёт связными блоками одного вайба.
	// Скип → уходим и от артиста, и от жанра. Полное прослушивание → держим
	// жанр крепче и позволяем артисту повториться.
	wp.artistShift, wp.genreShift = -1.0, 1.2
	switch {
	case wp.req.LastTrackID == "":
		wp.artistShift, wp.genreShift = 0, 0
	case wp.req.LastCompletion < 0.4:
		wp.artistShift, wp.genreShift = -3.0, -1.0
	case wp.req.LastCompletion >= 0.85:
		wp.artistShift, wp.genreShift = 0.5, 1.8
	}

	wp.sessArt, wp.recentArt, wp.recentGen = map[string]int{}, map[string]bool{}, map[string]int{}
	if len(wp.req.Exclude) > 0 {
		rows, err := wp.s.pool.Query(ctx, `
			SELECT id::text, COALESCE(artist_id::text, ''), COALESCE(genre_id::text, '')
			FROM tracks WHERE id = ANY($1::uuid[])`, wp.req.Exclude)
		if err != nil {
			return err
		}
		type ag struct{ artist, genre string }
		meta := map[string]ag{}
		for rows.Next() {
			var id string
			var m ag
			if rows.Scan(&id, &m.artist, &m.genre) == nil {
				meta[id] = m
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range wp.req.Exclude {
			if a := meta[id].artist; a != "" {
				wp.sessArt[a]++
			}
		}
		tail := wp.req.Exclude
		if len(tail) > 5 {
			tail = tail[len(tail)-5:]
		}
		for _, id := range tail {
			m := meta[id]
			if m.artist != "" {
				wp.recentArt[m.artist] = true
			}
			if m.genre != "" {
				wp.recentGen[m.genre]++
			}
		}
	}

	if wp.req.LastTrackID != "" {
		cs, err := wp.s.loadCands(ctx, wp.uid, []string{wp.req.LastTrackID}, true)
		if err != nil {
			return err
		}
		if len(cs) > 0 {
			wp.last = cs[0]
		}
	}
	if wp.req.SeedTrackID != "" {
		cs, err := wp.s.loadCands(ctx, wp.uid, []string{wp.req.SeedTrackID}, true)
		if err != nil {
			return err
		}
		if len(cs) > 0 {
			wp.seed = cs[0]
			wp.seedSimArt = map[string]bool{}
			if wp.seed.artist != "" {
				rows, err := wp.s.pool.Query(ctx,
					`SELECT similar_id::text FROM artist_similar WHERE artist_id = $1::uuid`, wp.seed.artist)
				if err != nil {
					return err
				}
				for rows.Next() {
					var a string
					if rows.Scan(&a) == nil {
						wp.seedSimArt[a] = true
					}
				}
				rows.Close()
			}
		}
	}
	wp.anchors = moodAnchors(wp.prof, wp.mood, moodAnchorsN)
	return nil
}

// moodAnchors picks the listener's strongest tracks that fit the mood (BPM
// window, not an avoided genre); too few → the strongest overall.
func moodAnchors(p *tasteProfile, m waveMood, n int) []string {
	out := make([]string, 0, n)
	for _, a := range p.anchors {
		if a.BPM > 0 && (a.BPM < m.lo || a.BPM > m.hi) {
			continue
		}
		if matchAny(a.Genre, m.avoid) || moodTagScore(a.Tags, m) < -0.05 {
			continue
		}
		out = append(out, a.ID)
		if len(out) == n {
			break
		}
	}
	if len(out) < exploreMinPool {
		out = out[:0]
		for _, a := range p.anchors {
			out = append(out, a.ID)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

func (wp *wavePicker) scoreCtx() *scoreCtx {
	return &scoreCtx{mood: wp.mood, prof: wp.prof, last: wp.last, seed: wp.seed, seedSimArt: wp.seedSimArt,
		artistShift: wp.artistShift, genreShift: wp.genreShift,
		sessArt: wp.sessArt, recentArt: wp.recentArt, recentGen: wp.recentGen, rnd: wp.rnd}
}

// exclusions: this session's tracks, the previous track, the seed, recent
// listens (noRepeatHours) and skip memory — each expanded to all copies.
func (wp *wavePicker) exclusions(ctx context.Context, noRepeatHours float64) (map[string]bool, error) {
	ids := make([]string, 0, len(wp.req.Exclude)+len(wp.prof.skipped)+8)
	ids = append(ids, wp.req.Exclude...)
	if wp.req.LastTrackID != "" {
		ids = append(ids, wp.req.LastTrackID)
	}
	if wp.seed != nil {
		ids = append(ids, wp.seed.id)
	}
	for id := range wp.prof.skipped {
		ids = append(ids, id)
	}
	rows, err := wp.s.pool.Query(ctx, `
		SELECT DISTINCT track_id::text FROM listening_events
		WHERE user_id = $1 AND started_at > now() - make_interval(secs => $2)`, wp.uid, noRepeatHours*3600)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, id := range wp.idx.expandGroups(ids) {
		set[id] = true
	}
	return set, nil
}

func (wp *wavePicker) pick(ctx context.Context, noRepeatHours float64) (*wavePick, error) {
	excl, err := wp.exclusions(ctx, noRepeatHours)
	if err != nil {
		return nil, err
	}
	var cands []*waveCand
	if wp.seed != nil {
		cands, err = wp.seededCandidates(ctx, excl)
	} else {
		cands, err = wp.moodCandidates(ctx, excl)
	}
	if err != nil {
		return nil, err
	}
	x := wp.scoreCtx()
	kept := cands[:0]
	for _, c := range cands {
		if excl[c.id] || c.dur < 60 || c.dur > 900 {
			continue
		}
		if wp.seed == nil && c.bpm > 0 && (c.bpm < wp.mood.lo || c.bpm > wp.mood.hi) {
			continue
		}
		if wp.seed != nil {
			c.score = scoreSeeded(c, x)
		} else {
			c.score = scoreMood(c, x)
		}
		kept = append(kept, c)
	}
	if len(kept) == 0 {
		return nil, nil
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].score > kept[j].score })

	pool := kept
	if wp.seed == nil && wp.rnd() < exploreShare(wp.last != nil, wp.req.LastCompletion) {
		novel := make([]*waveCand, 0, drawTop)
		for _, c := range kept {
			if c.source == srcExplore {
				novel = append(novel, c)
				if len(novel) == drawTop {
					break
				}
			}
		}
		if len(novel) >= exploreMinPool {
			pool = novel
		}
	}
	c := pool[drawIndex(len(pool), wp.rnd)]
	return &wavePick{id: c.id, source: c.source, score: c.score}, nil
}

// moodCandidates gathers the explore / exploit / genre pools (see the file
// header) and annotates every candidate with its closeness to the anchors.
func (wp *wavePicker) moodCandidates(ctx context.Context, excl map[string]bool) ([]*waveCand, error) {
	source := map[string]string{}
	sims := map[string]float64{}
	add := func(id, src string) {
		if excl[id] {
			return
		}
		if _, dup := source[id]; !dup {
			source[id] = src
		}
	}
	if len(wp.anchors) > 0 {
		hits := wp.prof.exploreFor(wp.mood.name, func() []simHit {
			return wp.idx.explore(wp.anchors, explorePool, func(a string) bool { return a != "" && !wp.prof.known[a] })
		})
		for _, h := range hits {
			add(h.ID, srcExplore)
			sims[h.ID] = float64(h.Score)
		}
	}
	m := wp.mood
	if top := topKeys(wp.prof.artist, exploitArtists); len(top) > 0 {
		ids, err := wp.s.sampleTracks(ctx, "t.artist_id = ANY($4::uuid[])", top, m.lo, m.hi, exploitPool)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id, srcExploit)
		}
	}
	if top := topKeys(wp.prof.genre, genreTop); len(top) > 0 {
		ids, err := wp.s.sampleTracks(ctx, "t.genre_id = ANY($4::uuid[])", top, m.lo, m.hi, genrePool)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id, srcGenre)
		}
	}
	if len(source) < 50 {
		ids, err := wp.s.sampleTracks(ctx, "", nil, m.lo, m.hi, coldPool)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id, srcCold)
		}
	}
	ids := make([]string, 0, len(source))
	var needSim []string
	for id, src := range source {
		ids = append(ids, id)
		if src != srcExplore {
			needSim = append(needSim, id)
		}
	}
	if len(wp.anchors) > 0 && len(needSim) > 0 {
		for id, sc := range wp.idx.affinity(needSim, wp.anchors) {
			sims[id] = float64(sc)
		}
	}
	cands, err := wp.s.loadCands(ctx, wp.uid, ids, false)
	if err != nil {
		return nil, err
	}
	for _, c := range cands {
		c.source = source[c.id]
		c.mlSim = sims[c.id]
	}
	return cands, nil
}

// seededCandidates: the seed's nearest neighbours (graded by rank) plus small
// SQL pools around the seed artist, Deezer-similar artists and the seed's
// genre among the listener's top artists.
func (wp *wavePicker) seededCandidates(ctx context.Context, excl map[string]bool) ([]*waveCand, error) {
	source := map[string]string{}
	rank := map[string]int{}
	add := func(id, src string) {
		if excl[id] {
			return
		}
		if _, dup := source[id]; !dup {
			source[id] = src
		}
	}
	knn := wp.idx.neighbors(wp.seed.id, seedKNN)
	for i, h := range knn {
		add(h.ID, srcKNN)
		rank[h.ID] = i + 1
	}
	var seedArtist, seedGenre *string
	if wp.seed.artist != "" {
		seedArtist = &wp.seed.artist
	}
	if wp.seed.genre != "" {
		seedGenre = &wp.seed.genre
	}
	rows, err := wp.s.pool.Query(ctx, `
		SELECT id::text, src FROM (
			(SELECT t.id, '`+srcSeedArt+`' AS src FROM tracks t
			 WHERE t.deleted_at IS NULL AND t.section_id IS NULL AND t.artist_id = $1::uuid
			   AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
			 ORDER BY random() LIMIT $4)
			UNION ALL
			(SELECT t.id, '`+srcSimArt+`' FROM tracks t
			 WHERE t.deleted_at IS NULL AND t.section_id IS NULL
			   AND t.artist_id IN (SELECT similar_id FROM artist_similar WHERE artist_id = $1::uuid)
			   AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
			 ORDER BY random() LIMIT $5)
			UNION ALL
			(SELECT t.id, '`+srcSeedGen+`' FROM tracks t
			 WHERE t.deleted_at IS NULL AND t.section_id IS NULL
			   AND t.genre_id = $2::uuid AND t.artist_id = ANY($3::uuid[])
			   AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
			 ORDER BY random() LIMIT $6)
		) u`, seedArtist, seedGenre, topKeys(wp.prof.artist, exploitArtists),
		seedArtistPool, simArtistPool, seedGenrePool)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, src string
		if rows.Scan(&id, &src) == nil {
			add(id, src)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(source))
	for id := range source {
		ids = append(ids, id)
	}
	cands, err := wp.s.loadCands(ctx, wp.uid, ids, false)
	if err != nil {
		return nil, err
	}
	sims := make(map[string]float64, len(knn))
	for _, h := range knn {
		sims[h.ID] = float64(h.Score)
	}
	var rest []string
	for id := range source {
		if _, ok := sims[id]; !ok {
			rest = append(rest, id)
		}
	}
	if len(rest) > 0 {
		for id, sc := range wp.idx.affinity(rest, []string{wp.seed.id}) {
			sims[id] = float64(sc)
		}
	}
	for _, c := range cands {
		c.source = source[c.id]
		c.mlRank = rank[c.id]
		c.mlSim = sims[c.id]
	}
	return cands, nil
}

// sampleTracks returns a random sample of music tracks within a BPM window,
// optionally narrowed by a fixed predicate over $4 (artist/genre id list).
func (s *Store) sampleTracks(ctx context.Context, where string, arg []string, lo, hi, limit int) ([]string, error) {
	q := `SELECT t.id::text FROM tracks t
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND COALESCE(t.duration_seconds, 240) BETWEEN 60 AND 900
		  AND (t.bpm IS NULL OR t.bpm BETWEEN $1 AND $2)`
	args := []interface{}{lo, hi, limit}
	if where != "" {
		q += " AND " + where
		args = append(args, arg)
	}
	q += " ORDER BY random() LIMIT $3"
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// loadCands fetches the lean scoring view of tracks. Deleted / section tracks
// never return; disliked ones only when includeDisliked (the previous track
// and the seed are loaded for their descriptors, whatever the listener thinks
// of them).
func (s *Store) loadCands(ctx context.Context, uid string, ids []string, includeDisliked bool) ([]*waveCand, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id::text, COALESCE(t.artist_id::text, ''), COALESCE(t.genre_id::text, ''), COALESCE(g.name, ''),
		       COALESCE(t.year, 0), COALESCE(t.bpm, 0), t.danceability::float8,
		       COALESCE(t.music_key, ''), COALESCE(t.music_scale, ''), t.ml_tags,
		       COALESCE(t.duration_seconds, 240)::float8, (f.track_id IS NOT NULL)
		FROM tracks t
		LEFT JOIN genres g ON g.id = t.genre_id
		LEFT JOIN favorites f ON f.user_id = $2 AND f.track_id = t.id
		WHERE t.id = ANY($1::uuid[]) AND t.deleted_at IS NULL AND t.section_id IS NULL
		  AND ($3 OR NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id = $2 AND d.track_id = t.id))`,
		ids, uid, includeDisliked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*waveCand, 0, len(ids))
	for rows.Next() {
		c := &waveCand{}
		var tags []byte
		if err := rows.Scan(&c.id, &c.artist, &c.genre, &c.genreName, &c.year, &c.bpm, &c.dance,
			&c.key, &c.scale, &tags, &c.dur, &c.fav); err != nil {
			return nil, err
		}
		c.genreName = strings.ToLower(c.genreName)
		if len(tags) > 0 {
			_ = json.Unmarshal(tags, &c.tags)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
