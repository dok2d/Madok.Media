package catalog

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// embIndex — in-memory KNN over track_embeddings. Vectors are L2-normalised at
// analysis time, so cosine similarity is a plain dot product. Even a large home
// library is tiny by RAM standards (100k tracks × 200 dims × 4B ≈ 80 MB), and a
// single query is one linear scan (~milliseconds) — no pgvector needed. The
// index reloads lazily at most every embRefresh, so freshly analysed tracks
// appear without a restart.
type embIndex struct {
	mu       sync.RWMutex
	ids      []string
	vecs     [][]float32
	byID     map[string]int
	loadedAt time.Time
}

const embRefresh = 10 * time.Minute

// ensureEmbeddings loads/refreshes the index. Cheap when nothing changed: one
// SELECT per refresh window, nothing at all in between.
func (s *Store) ensureEmbeddings(ctx context.Context) *embIndex {
	s.embOnce.Do(func() { s.emb = &embIndex{byID: map[string]int{}} })
	idx := s.emb
	idx.mu.RLock()
	fresh := time.Since(idx.loadedAt) < embRefresh
	idx.mu.RUnlock()
	if fresh {
		return idx
	}
	rows, err := s.pool.Query(ctx, `
		SELECT te.track_id, te.embedding
		FROM track_embeddings te
		JOIN tracks t ON t.id = te.track_id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL`)
	if err != nil {
		s.log.Warn("embedding index load failed", "error", err)
		return idx
	}
	ids := []string{}
	vecs := [][]float32{}
	byID := map[string]int{}
	for rows.Next() {
		var id string
		var v []float32
		if rows.Scan(&id, &v) == nil && len(v) > 0 {
			byID[id] = len(ids)
			ids = append(ids, id)
			vecs = append(vecs, v)
		}
	}
	rows.Close()
	idx.mu.Lock()
	idx.ids, idx.vecs, idx.byID = ids, vecs, byID
	idx.loadedAt = time.Now()
	idx.mu.Unlock()
	return idx
}

type simHit struct {
	ID    string
	Score float32
}

// similarByEmbedding returns up to k tracks closest to the given one by sound
// (cosine over MusiCNN embeddings). Empty when the track has no embedding yet.
func (s *Store) similarByEmbedding(ctx context.Context, trackID string, k int) []simHit {
	idx := s.ensureEmbeddings(ctx)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	pos, ok := idx.byID[trackID]
	if !ok || k <= 0 {
		return nil
	}
	q := idx.vecs[pos]
	hits := make([]simHit, 0, len(idx.ids)-1)
	for i, v := range idx.vecs {
		if i == pos || len(v) != len(q) {
			continue
		}
		var dot float32
		for j := range q {
			dot += q[j] * v[j]
		}
		hits = append(hits, simHit{ID: idx.ids[i], Score: dot})
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].Score > hits[b].Score })
	if len(hits) > k {
		hits = hits[:k]
	}
	return hits
}

// GET /api/v1/tracks/{id}/similar?limit= — «похоже по звучанию» (эмбеддинги).
func (s *Store) trackSimilar(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	limit := atoiOr(r.URL.Query().Get("limit"), 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	hits := s.similarByEmbedding(r.Context(), id, limit)
	if len(hits) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": []Track{}})
		return
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	rows, err := s.pool.Query(r.Context(), trackSelect+`
		WHERE t.id = ANY($1::uuid[]) AND t.deleted_at IS NULL`, ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Вернуть в порядке убывания похожести (ANY порядок не сохраняет).
	rank := make(map[string]int, len(ids))
	for i, tid := range ids {
		rank[tid] = i
	}
	sort.Slice(tracks, func(a, b int) bool { return rank[tracks[a].ID] < rank[tracks[b].ID] })
	s.markFavorites(r.Context(), userID(r), tracks)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": tracks})
}
