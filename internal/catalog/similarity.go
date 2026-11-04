package catalog

import (
	"container/heap"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// embIndex — in-memory KNN over track_embeddings. Vectors are L2-normalised at
// analysis time, so cosine similarity is a plain dot product. Even a large home
// library is tiny by RAM standards (150k tracks × 200 dims × 4B ≈ 120 MB) and
// one linear scan costs ~20 ms — no pgvector needed.
//
// Besides «neighbours of one track» the index serves the wave with two more
// primitives: anchor scans (how close is every track to the listener's
// favourite sound — the exploration source of «Моя волна») and duplicate
// groups: a library ripped from several compilations holds the same recording
// many times, and for recommendations one recording is one entry, whatever
// the file (see buildDupGroups).
//
// The index reloads lazily, at most every embRefresh and only when the set of
// embeddings actually changed, so freshly analysed tracks appear without a
// restart and an unchanged library costs one small aggregate per window.
type embIndex struct {
	mu   sync.RWMutex
	dim  int
	ids  []string
	vecs []float32 // flat: row i occupies [i*dim, (i+1)*dim)
	byID map[string]int
	art  []string // artist_id per row ("" = none)
	// canon[row] is the representative row of the duplicate group the track
	// belongs to (itself when unique); members lists groups of 2+ rows.
	canon   []int32
	members map[int32][]int32

	loadMu   sync.Mutex // one reload at a time; others keep using the old index
	loadedAt time.Time
	stamp    string
}

const embRefresh = 10 * time.Minute

// Duplicate rule: two files of one artist with the identical (normalised)
// title are one song — copies of one recording in different masters sit
// anywhere between 0.90 and 0.998 in cosine, so the sound cannot be the judge
// there, and even a genuine alternate take is still «the same song» for a
// radio. When the titles differ only by a bracketed qualifier («(Remastered
// 2018)», «[VIP]», «(Live)») the sound decides: a remaster stays above
// dupBaseTitleCos, a live version or another mix falls below it.
const dupBaseTitleCos = 0.9

// ensureEmbeddings loads/refreshes the index. Cheap when nothing changed: one
// COUNT/MAX per refresh window, nothing at all in between.
func (s *Store) ensureEmbeddings(ctx context.Context) *embIndex {
	s.embOnce.Do(func() { s.emb = &embIndex{byID: map[string]int{}, members: map[int32][]int32{}} })
	idx := s.emb
	idx.mu.RLock()
	fresh := time.Since(idx.loadedAt) < embRefresh
	idx.mu.RUnlock()
	if fresh {
		return idx
	}
	if !idx.loadMu.TryLock() {
		return idx // a reload is in flight — serve the current index meanwhile
	}
	defer idx.loadMu.Unlock()

	var n int64
	var newest string
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(max(te.created_at)::text, '')
		FROM track_embeddings te JOIN tracks t ON t.id = te.track_id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL`).Scan(&n, &newest); err != nil {
		s.log.Warn("embedding index stamp failed", "error", err)
		return idx
	}
	stamp := fmt.Sprintf("%d|%s", n, newest)
	idx.mu.RLock()
	same := stamp == idx.stamp
	idx.mu.RUnlock()
	if same {
		idx.mu.Lock()
		idx.loadedAt = time.Now()
		idx.mu.Unlock()
		return idx
	}

	started := time.Now()
	rows, err := s.pool.Query(ctx, `
		SELECT te.track_id, te.embedding, COALESCE(t.artist_id::text, ''), t.title, COALESCE(t.bitrate, 0)
		FROM track_embeddings te
		JOIN tracks t ON t.id = te.track_id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL`)
	if err != nil {
		s.log.Warn("embedding index load failed", "error", err)
		return idx
	}
	defer rows.Close()
	var (
		ids   []string
		vecs  []float32
		items []dupItem
		dim   int
	)
	for rows.Next() {
		var id, artist, title string
		var v []float32
		var bitrate int
		if err := rows.Scan(&id, &v, &artist, &title, &bitrate); err != nil || len(v) == 0 {
			continue
		}
		if dim == 0 {
			dim = len(v)
		}
		if len(v) != dim {
			continue // a stray vector from another model — not comparable
		}
		ids = append(ids, id)
		vecs = append(vecs, v...)
		items = append(items, dupItem{id: id, artist: artist, title: title, bitrate: bitrate})
	}
	if err := rows.Err(); err != nil {
		s.log.Warn("embedding index load failed", "error", err)
		return idx
	}
	canon, members := buildDupGroups(items, func(i int) []float32 { return vecs[i*dim : (i+1)*dim] })
	byID := make(map[string]int, len(ids))
	art := make([]string, len(ids))
	for i, id := range ids {
		byID[id] = i
		art[i] = items[i].artist
	}
	idx.mu.Lock()
	idx.dim, idx.ids, idx.vecs, idx.byID, idx.art = dim, ids, vecs, byID, art
	idx.canon, idx.members = canon, members
	idx.loadedAt, idx.stamp = time.Now(), stamp
	idx.mu.Unlock()
	s.log.Info("embedding index loaded", "tracks", len(ids), "dim", dim,
		"dup_groups", len(members), "took", time.Since(started).Round(time.Millisecond))
	return idx
}

// ── duplicate groups ──────────────────────────────────────────────────

type dupItem struct {
	id, artist, title string
	bitrate           int
}

var bracketTailRe = regexp.MustCompile(`\s*[(\[][^()\[\]]*[)\]]\s*$`)

// Typographic apostrophes/quotes rippers disagree on («Don’t», «Don´t»).
var apostrophes = strings.NewReplacer("\u2019", "'", "\u2018", "'", "\u00b4", "'", "`", "'")

// normTitle returns the exact comparison key of a title (lower-case,
// whitespace collapsed) and its base form without trailing bracketed
// qualifiers: «Red Velvet (Black Sun Empire VIP)» → «red velvet».
func normTitle(t string) (exact, base string) {
	exact = strings.Join(strings.Fields(apostrophes.Replace(strings.ToLower(t))), " ")
	base = exact
	for {
		b := strings.TrimSpace(bracketTailRe.ReplaceAllString(base, ""))
		if b == base || b == "" {
			break
		}
		base = b
	}
	return exact, base
}

func dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// buildDupGroups unites copies of one song: same artist and same title, or
// same base title with a sound match (see dupBaseTitleCos). vec may be nil
// (no sound evidence → titles alone decide). The representative of a group is
// its best-bitrate file, ties by id, so it is stable across reloads.
func buildDupGroups(items []dupItem, vec func(i int) []float32) ([]int32, map[int32][]int32) {
	n := len(items)
	parent := make([]int32, n)
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(x int32) int32 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	exact := make([]string, n)
	buckets := map[string][]int32{}
	for i, it := range items {
		if it.artist == "" {
			continue // «Intro» by nobody is not evidence of anything
		}
		e, b := normTitle(it.title)
		exact[i] = e
		key := it.artist + "\x00" + b
		buckets[key] = append(buckets[key], int32(i))
	}
	for _, rows := range buckets {
		if len(rows) < 2 {
			continue
		}
		for a := 0; a < len(rows); a++ {
			for b := a + 1; b < len(rows); b++ {
				i, j := rows[a], rows[b]
				ri, rj := find(i), find(j)
				if ri == rj {
					continue
				}
				if exact[i] == exact[j] {
					parent[rj] = ri
					continue
				}
				var cos float32 = 1
				if vec != nil {
					cos = dot(vec(int(i)), vec(int(j)))
				}
				if cos >= dupBaseTitleCos {
					parent[rj] = ri
				}
			}
		}
	}
	canon := make([]int32, n)
	groups := map[int32][]int32{}
	for i := 0; i < n; i++ {
		r := find(int32(i))
		groups[r] = append(groups[r], int32(i))
	}
	members := map[int32][]int32{}
	for _, g := range groups {
		best := g[0]
		for _, m := range g[1:] {
			bm, bb := items[m], items[best]
			if bm.bitrate > bb.bitrate || (bm.bitrate == bb.bitrate && bm.id < bb.id) {
				best = m
			}
		}
		for _, m := range g {
			canon[m] = best
		}
		if len(g) > 1 {
			sort.Slice(g, func(a, b int) bool { return g[a] < g[b] })
			members[best] = g
		}
	}
	return canon, members
}

// ── queries ───────────────────────────────────────────────────────────

type simHit struct {
	ID    string
	Score float32
	row   int
}

type hitHeap []simHit // min-heap by Score

func (h hitHeap) Len() int            { return len(h) }
func (h hitHeap) Less(i, j int) bool  { return h[i].Score < h[j].Score }
func (h hitHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *hitHeap) Push(x interface{}) { *h = append(*h, x.(simHit)) }
func (h *hitHeap) Pop() interface{} {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

func (idx *embIndex) size() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.ids)
}

func (idx *embIndex) rowLocked(i int) []float32 { return idx.vecs[i*idx.dim : (i+1)*idx.dim] }

func (idx *embIndex) rowsLocked(ids []string) []int {
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if r, ok := idx.byID[id]; ok {
			out = append(out, r)
		}
	}
	return out
}

// scoresLocked is the dot product of q with every row.
func (idx *embIndex) scoresLocked(q []float32) []float32 {
	out := make([]float32, len(idx.ids))
	for i := range out {
		out[i] = dot(q, idx.rowLocked(i))
	}
	return out
}

// anchorScoresLocked is, for every row, the best cosine to any anchor row.
// Rows are scanned in parallel: 150k × 16 anchors is ~0.5 s on one core.
func (idx *embIndex) anchorScoresLocked(anchors []int) []float32 {
	n := len(idx.ids)
	out := make([]float32, n)
	if len(anchors) == 0 {
		return out
	}
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	chunk := (n + workers - 1) / workers
	var wg sync.WaitGroup
	for lo := 0; lo < n; lo += chunk {
		hi := lo + chunk
		if hi > n {
			hi = n
		}
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			for i := lo; i < hi; i++ {
				v := idx.rowLocked(i)
				best := float32(-2)
				for _, a := range anchors {
					if d := dot(v, idx.rowLocked(a)); d > best {
						best = d
					}
				}
				out[i] = best
			}
		}(lo, hi)
	}
	wg.Wait()
	return out
}

// topCollapsedLocked picks the k best rows by score, skipping rows where skip
// says so and collapsing each duplicate group to its best-scoring copy.
func (idx *embIndex) topCollapsedLocked(scores []float32, k int, skip func(row int) bool) []simHit {
	if k <= 0 {
		return nil
	}
	want := k*4 + 32 // headroom for collapsed duplicates
	h := make(hitHeap, 0, want+1)
	for i, sc := range scores {
		if skip != nil && skip(i) {
			continue
		}
		if len(h) < want {
			heap.Push(&h, simHit{row: i, Score: sc})
			continue
		}
		if sc > h[0].Score {
			h[0] = simHit{row: i, Score: sc}
			heap.Fix(&h, 0)
		}
	}
	sort.Slice(h, func(a, b int) bool { return h[a].Score > h[b].Score })
	seen := make(map[int32]bool, len(h))
	out := make([]simHit, 0, k)
	for _, hit := range h {
		c := idx.canon[hit.row]
		if seen[c] {
			continue
		}
		seen[c] = true
		hit.ID = idx.ids[hit.row]
		out = append(out, hit)
		if len(out) == k {
			break
		}
	}
	return out
}

// neighbors returns up to k tracks closest to the given one by sound,
// duplicates collapsed and the track's own copies excluded. Empty when the
// track has no embedding yet.
func (idx *embIndex) neighbors(id string, k int) []simHit {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	pos, ok := idx.byID[id]
	if !ok || k <= 0 {
		return nil
	}
	scores := idx.scoresLocked(idx.rowLocked(pos))
	self := idx.canon[pos]
	return idx.topCollapsedLocked(scores, k, func(r int) bool { return idx.canon[r] == self })
}

// explore returns up to k tracks that sound like the anchors (best cosine to
// any of them) and belong to artists the caller considers unexplored. The
// anchors' own recordings are skipped. Empty without anchors in the index.
func (idx *embIndex) explore(anchorIDs []string, k int, novel func(artistID string) bool) []simHit {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	rows := idx.rowsLocked(anchorIDs)
	if len(rows) == 0 {
		return nil
	}
	scores := idx.anchorScoresLocked(rows)
	skipGroups := make(map[int32]bool, len(rows))
	for _, r := range rows {
		skipGroups[idx.canon[r]] = true
	}
	return idx.topCollapsedLocked(scores, k, func(r int) bool {
		return skipGroups[idx.canon[r]] || !novel(idx.art[r])
	})
}

// affinity returns, for each given track known to the index, its best cosine
// to any of the anchors. Tracks without an embedding are absent from the map.
func (idx *embIndex) affinity(ids, anchorIDs []string) map[string]float32 {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	anchors := idx.rowsLocked(anchorIDs)
	out := make(map[string]float32, len(ids))
	if len(anchors) == 0 {
		return out
	}
	for _, id := range ids {
		r, ok := idx.byID[id]
		if !ok {
			continue
		}
		v := idx.rowLocked(r)
		best := float32(-2)
		for _, a := range anchors {
			if d := dot(v, idx.rowLocked(a)); d > best {
				best = d
			}
		}
		out[id] = best
	}
	return out
}

// expandGroups returns the ids plus every other copy of the same recordings,
// so that «already played» / «skipped» also covers the duplicates.
func (idx *embIndex) expandGroups(ids []string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range ids {
		add(id)
		r, ok := idx.byID[id]
		if !ok {
			continue
		}
		for _, m := range idx.members[idx.canon[r]] {
			add(idx.ids[m])
		}
	}
	return out
}

// ── HTTP ──────────────────────────────────────────────────────────────

// GET /api/v1/tracks/{id}/similar?limit= — «похоже по звучанию» (эмбеддинги):
// соседи по косинусу, копии одной записи схлопнуты, свои копии исключены.
func (s *Store) trackSimilar(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit := atoiOr(r.URL.Query().Get("limit"), 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	hits := s.ensureEmbeddings(r.Context()).neighbors(id, limit)
	if len(hits) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": []Track{}})
		return
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	tracks, err := s.tracksByIDs(r.Context(), ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.markFavorites(r.Context(), userID(r), tracks)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": tracks})
}
