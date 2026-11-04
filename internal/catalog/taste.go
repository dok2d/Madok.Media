package catalog

// Taste profile for the wave: what a listener likes, aggregated from listening
// events, favourites, playlists and dislikes. SQL only feeds rows (loadTasteInput);
// the rules live in buildTaste and are unit-tested.
//
// Rules that matter (each one fixes a loop the first wave fell into):
//   - a wave skip is a NEGATIVE signal for the artist and keeps the track out
//     for skipMemory — the old counter added +1 for every served track, so the
//     wave taught itself to love what the listener kept skipping;
//   - a quick exit outside the wave counts for nothing (album browsing, client
//     hiccups), a deliberate partial listen counts a little, a full listen a lot;
//   - a playlist's weight is spread by its size: one 200-track dump must not
//     define the whole taste;
//   - affinities are ln-scaled and normalised to the listener's own maximum, so
//     fatigue and variety penalties can actually move the ranking.

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	tasteWindowDays = 180 // events considered at all
	tasteRecentDays = 90  // older events count half
	skipMemoryDays  = 21  // a wave skip keeps the track out this long
	tasteTTL        = 3 * time.Minute
	tasteMaxAnchors = 200 // strongest positive tracks kept as sound anchors

	wCompleted   = 3.0  // heard to the end
	wPartial     = 1.0  // deliberate partial listen
	wWaveSkip    = -1.5 // the wave served it, the listener left at once
	wFavorite    = 2.0
	wPlaylistMax = 2.0 // per-track weight of a ≤10-track playlist…
	wPlaylistMin = 0.2 // …decaying with size

	completedFrac   = 0.9
	partialFrac     = 0.3 // outside the wave: a deliberate partial listen
	wavePartialFrac = 0.5 // in the wave: half-heard pick is a mild yes
	waveSkipFrac    = 0.3 // in the wave: less than this is a skip
)

type tasteEvent struct {
	TrackID, ArtistID, GenreID string
	Genre                      string // genre name, lower-case
	Year, BPM                  int
	Tags                       map[string]float64 // MusiCNN auto-tags of the track
	Context                    string
	Played, Duration           float64
	Completed                  bool
	Age                        time.Duration
}

type curatedTrack struct {
	TrackID, ArtistID, GenreID string
	Genre                      string
	Year, BPM                  int
	Tags                       map[string]float64
	PlaylistID                 string // "" = favourite
}

type tasteInput struct {
	Events   []tasteEvent
	Curated  []curatedTrack
	Dislikes map[string]int // artist → disliked tracks
}

type tasteAnchor struct {
	ID    string
	W     float64
	BPM   int    // 0 = unknown
	Genre string // name, lower-case
	Tags  map[string]float64
}

type tasteProfile struct {
	builtAt time.Time
	artist  map[string]float64 // 0..1: ln-scaled, divided by the listener's max
	genre   map[string]float64
	decade  map[int]float64
	badArt  map[string]float64 // normalised dislike pressure per artist
	known   map[string]bool    // artists with any positive signal → not novel
	skipped map[string]bool    // tracks skipped in the wave within skipMemoryDays
	anchors []tasteAnchor      // strongest first

	mu      sync.Mutex
	explore map[string][]simHit // ML exploration pools per mood (wave.go)
}

// eventWeight maps one listening event to an affinity weight and says whether
// it was a wave skip. Unknown duration without completion is no evidence.
func eventWeight(e tasteEvent) (w float64, waveSkip bool) {
	if e.Completed {
		return wCompleted, false
	}
	if e.Duration <= 0 {
		return 0, false
	}
	f := e.Played / e.Duration
	if f >= completedFrac {
		return wCompleted, false
	}
	if e.Context == "wave" {
		switch {
		case f >= wavePartialFrac:
			return wPartial, false
		case f < waveSkipFrac:
			return wWaveSkip, true
		default:
			return 0, false
		}
	}
	if f >= partialFrac {
		return wPartial, false
	}
	return 0, false
}

// playlistWeight is the per-track weight of a playlist with n tracks: full
// for small hand-picked lists, decaying with size, never below the floor.
func playlistWeight(n int) float64 {
	if n <= 10 {
		return wPlaylistMax
	}
	w := wPlaylistMax * math.Sqrt(10/float64(n))
	if w < wPlaylistMin {
		w = wPlaylistMin
	}
	return w
}

// normalizeLog maps raw sums to 0..1: ln(1+x) keeps the order of preferences
// but bounds the gap between the #1 entry and the tail. Non-positive sums vanish.
func normalizeLog[K comparable](sum map[K]float64) map[K]float64 {
	out := make(map[K]float64, len(sum))
	max := 0.0
	for k, v := range sum {
		if v > 0 {
			l := math.Log1p(v)
			out[k] = l
			if l > max {
				max = l
			}
		}
	}
	if max > 0 {
		for k := range out {
			out[k] /= max
		}
	}
	return out
}

func buildTaste(in tasteInput, now time.Time) *tasteProfile {
	p := &tasteProfile{
		builtAt: now,
		known:   map[string]bool{},
		skipped: map[string]bool{},
		explore: map[string][]simHit{},
	}
	artistSum := map[string]float64{}
	genreSum := map[string]float64{}
	decadeSum := map[int]float64{}
	anchorW := map[string]float64{}
	anchorMeta := map[string]tasteAnchor{}

	positive := func(trackID, artistID, genreID, genre string, year, bpm int, tags map[string]float64, w, anchor float64) {
		if artistID != "" {
			artistSum[artistID] += w
		}
		if genreID != "" {
			genreSum[genreID] += w / wCompleted
		}
		if year > 1900 {
			decadeSum[year/10*10] += w / wCompleted
		}
		if anchor > 0 && trackID != "" {
			anchorW[trackID] += anchor
			if _, ok := anchorMeta[trackID]; !ok {
				anchorMeta[trackID] = tasteAnchor{ID: trackID, BPM: bpm, Genre: genre, Tags: tags}
			}
		}
	}

	skipDays := time.Duration(skipMemoryDays) * 24 * time.Hour
	recentDays := time.Duration(tasteRecentDays) * 24 * time.Hour
	for _, e := range in.Events {
		w, skip := eventWeight(e)
		if skip && e.Age <= skipDays {
			p.skipped[e.TrackID] = true
		}
		rec := 1.0
		if e.Age > recentDays {
			rec = 0.5
		}
		switch {
		case w < 0:
			if e.ArtistID != "" {
				artistSum[e.ArtistID] += w * rec
			}
		case w > 0:
			anchor := 0.3
			if w >= wCompleted {
				anchor = 1
			}
			positive(e.TrackID, e.ArtistID, e.GenreID, e.Genre, e.Year, e.BPM, e.Tags, w*rec, anchor*rec)
		}
	}

	sizes := map[string]int{}
	for _, c := range in.Curated {
		if c.PlaylistID != "" {
			sizes[c.PlaylistID]++
		}
	}
	for _, c := range in.Curated {
		if c.PlaylistID == "" {
			positive(c.TrackID, c.ArtistID, c.GenreID, c.Genre, c.Year, c.BPM, c.Tags, wFavorite, 3)
			continue
		}
		pw := playlistWeight(sizes[c.PlaylistID])
		positive(c.TrackID, c.ArtistID, c.GenreID, c.Genre, c.Year, c.BPM, c.Tags, pw, pw/2)
	}

	p.artist = normalizeLog(artistSum)
	p.genre = normalizeLog(genreSum)
	p.decade = normalizeLog(decadeSum)
	for a, v := range artistSum {
		if v > 0 {
			p.known[a] = true
		}
	}
	dis := make(map[string]float64, len(in.Dislikes))
	for a, n := range in.Dislikes {
		dis[a] = float64(n)
	}
	p.badArt = normalizeLog(dis)

	for id, w := range anchorW {
		if p.skipped[id] {
			continue
		}
		a := anchorMeta[id]
		a.W = w
		p.anchors = append(p.anchors, a)
	}
	sort.Slice(p.anchors, func(i, j int) bool {
		if p.anchors[i].W != p.anchors[j].W {
			return p.anchors[i].W > p.anchors[j].W
		}
		return p.anchors[i].ID < p.anchors[j].ID
	})
	if len(p.anchors) > tasteMaxAnchors {
		p.anchors = p.anchors[:tasteMaxAnchors]
	}
	return p
}

// topKeys returns up to n keys of a 0..1 map, strongest first.
func topKeys(m map[string]float64, n int) []string {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > n {
		keys = keys[:n]
	}
	return keys
}

// exploreFor caches an ML exploration pool per mood for the profile's lifetime.
func (p *tasteProfile) exploreFor(key string, compute func() []simHit) []simHit {
	p.mu.Lock()
	defer p.mu.Unlock()
	if hits, ok := p.explore[key]; ok {
		return hits
	}
	hits := compute()
	p.explore[key] = hits
	return hits
}

// taste returns the cached profile of a user, rebuilding it when stale or when
// the caller starts a new wave session (fresh).
func (s *Store) taste(ctx context.Context, uid string, fresh bool) (*tasteProfile, error) {
	s.tasteMu.Lock()
	if s.tastes == nil {
		s.tastes = map[string]*tasteProfile{}
	}
	p := s.tastes[uid]
	s.tasteMu.Unlock()
	if p != nil && !fresh && time.Since(p.builtAt) < tasteTTL {
		return p, nil
	}
	in, err := s.loadTasteInput(ctx, uid)
	if err != nil {
		if p != nil {
			return p, nil // stale beats none
		}
		return nil, err
	}
	p = buildTaste(in, time.Now())
	s.tasteMu.Lock()
	s.tastes[uid] = p
	s.tasteMu.Unlock()
	return p, nil
}

func (s *Store) loadTasteInput(ctx context.Context, uid string) (tasteInput, error) {
	var in tasteInput
	rows, err := s.pool.Query(ctx, `
		SELECT le.track_id::text, COALESCE(t.artist_id::text, ''), COALESCE(t.genre_id::text, ''), COALESCE(g.name, ''),
		       COALESCE(t.year, 0), COALESCE(t.bpm, 0), t.ml_tags, COALESCE(le.context_type, ''),
		       le.played_seconds::float8, le.completed, COALESCE(t.duration_seconds, 0)::float8,
		       EXTRACT(EPOCH FROM now() - le.started_at)::float8
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id
		LEFT JOIN genres g ON g.id = t.genre_id
		WHERE le.user_id = $1 AND le.started_at > now() - make_interval(days => $2)
		  AND t.deleted_at IS NULL AND t.section_id IS NULL`, uid, tasteWindowDays)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var e tasteEvent
		var age float64
		var tags []byte
		if err := rows.Scan(&e.TrackID, &e.ArtistID, &e.GenreID, &e.Genre, &e.Year, &e.BPM, &tags, &e.Context,
			&e.Played, &e.Completed, &e.Duration, &age); err != nil {
			rows.Close()
			return in, err
		}
		e.Genre = strings.ToLower(e.Genre)
		e.Tags = parseTags(tags)
		e.Age = time.Duration(age * float64(time.Second))
		in.Events = append(in.Events, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT x.pid, x.track_id::text, COALESCE(t.artist_id::text, ''), COALESCE(t.genre_id::text, ''),
		       COALESCE(g.name, ''), COALESCE(t.year, 0), COALESCE(t.bpm, 0), t.ml_tags
		FROM (
			SELECT ''::text AS pid, track_id FROM favorites WHERE user_id = $1
			UNION ALL
			SELECT p.id::text, pt.track_id FROM playlist_tracks pt
			JOIN playlists p ON p.id = pt.playlist_id
			WHERE p.is_smart = false
			  AND (p.owner_id = $1 OR EXISTS (SELECT 1 FROM playlist_likes pl WHERE pl.playlist_id = p.id AND pl.user_id = $1))
		) x
		JOIN tracks t ON t.id = x.track_id
		LEFT JOIN genres g ON g.id = t.genre_id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL`, uid)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var c curatedTrack
		var tags []byte
		if err := rows.Scan(&c.PlaylistID, &c.TrackID, &c.ArtistID, &c.GenreID, &c.Genre, &c.Year, &c.BPM, &tags); err != nil {
			rows.Close()
			return in, err
		}
		c.Genre = strings.ToLower(c.Genre)
		c.Tags = parseTags(tags)
		in.Curated = append(in.Curated, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}

	in.Dislikes = map[string]int{}
	rows, err = s.pool.Query(ctx, `
		SELECT t.artist_id::text, count(*) FROM dislikes d JOIN tracks t ON t.id = d.track_id
		WHERE d.user_id = $1 AND t.artist_id IS NOT NULL GROUP BY 1`, uid)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var a string
		var n int
		if err := rows.Scan(&a, &n); err != nil {
			rows.Close()
			return in, err
		}
		in.Dislikes[a] = n
	}
	rows.Close()
	return in, rows.Err()
}

// parseTags decodes a jsonb {tag: probability} column; nil when absent.
func parseTags(raw []byte) map[string]float64 {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]float64
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}
