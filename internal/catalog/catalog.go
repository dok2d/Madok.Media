// Package catalog implements stage 05: the read REST API for music/video
// resources, full-text search, home sections, and favorites/dislikes.
package catalog

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CoverSink stores uploaded cover art (admin series covers). *metadata.CoverStore
// satisfies it; kept as an interface to avoid a catalog→metadata import cycle.
type CoverSink interface {
	Generate(id string, src []byte) error
	Remove(id string)
}

// wideCoverSuffix mirrors metadata.WideSuffix: the landscape cover variant of a
// video item is stored under id+wideCoverSuffix.
const wideCoverSuffix = "_wide"

// Reindexer re-parses the catalog rows under a directory in place after its
// section assignment changed. *scanner.Engine satisfies it; kept as an interface
// to avoid a catalog→scanner import dependency.
type Reindexer interface {
	ReassignPathAsync(ctx context.Context, dir string) bool
	ReindexSectionAsync(ctx context.Context, sectionID string) bool
}

// Store is the catalog data/HTTP layer.
type Store struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	covers    CoverSink      // optional; set via SetCovers
	similar   SimilarFetcher // optional; set via SetSimilarFetcher
	reindexer Reindexer      // optional; set via SetReindexer
	rgain     RGainEnqueuer  // optional; set via SetRGain

	// In-memory KNN index over track_embeddings (see similarity.go).
	emb     *embIndex
	embOnce sync.Once
	// Per-user taste profiles for the wave (see taste.go), short-lived cache.
	tasteMu sync.Mutex
	tastes  map[string]*tasteProfile
}

// RGainEnqueuer — ленивый анализ громкости (metadata.RGainAnalyzer): треки
// без ReplayGain уходят в фоновую очередь при открытии списков.
type RGainEnqueuer interface{ EnqueueIDs(ids []string) }

// SetRGain wires the on-demand loudness analyzer.
func (s *Store) SetRGain(r RGainEnqueuer) { s.rgain = r }

// enqueueMissingGain ставит треки списка без gain в очередь анализа.
func (s *Store) enqueueMissingGain(tracks []Track) {
	if s.rgain == nil {
		return
	}
	var ids []string
	for _, t := range tracks {
		if t.ReplayGainTrack == nil && t.ReplayGainAlbum == nil {
			ids = append(ids, t.ID)
		}
	}
	s.rgain.EnqueueIDs(ids)
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger) *Store {
	return &Store{pool: pool, log: log}
}

// SetCovers wires the cover store so admins can upload series cover art.
func (s *Store) SetCovers(c CoverSink) { s.covers = c }

// SimilarFetcher refreshes the similar-artists cache in the background
// (*metadata.ArtistSimilar satisfies it).
type SimilarFetcher interface {
	FetchAsync(artistID, name string)
}

func (s *Store) SetSimilarFetcher(f SimilarFetcher) { s.similar = f }

// SetReindexer wires the scanner so directory→section changes re-parse in place.
func (s *Store) SetReindexer(r Reindexer) { s.reindexer = r }

const (
	defaultLimit = 50
	maxLimit     = 200
)

// listParams holds normalised pagination/sort/search query parameters.
type listParams struct {
	limit  int
	offset int
	sortBy string // already mapped to a safe SQL column
	order  string // "ASC" | "DESC"
	q      string
}

// parseList validates query params. allowedSort maps API sort names to SQL
// columns (whitelist — never interpolate user input into SQL otherwise).
func parseList(r *http.Request, allowedSort map[string]string, defSort string) listParams {
	q := r.URL.Query()
	p := listParams{limit: defaultLimit, offset: 0, order: "ASC", q: q.Get("q")}

	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		p.limit = v
	}
	if p.limit > maxLimit {
		p.limit = maxLimit
	}
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
		p.offset = v
	}

	col, ok := allowedSort[q.Get("sort")]
	if !ok {
		col = allowedSort[defSort]
	}
	p.sortBy = col

	if o := q.Get("order"); o == "desc" || o == "DESC" {
		p.order = "DESC"
	}
	return p
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code, "message": msg}})
}

// countTotal runs the count query unless the client is paging within unchanged
// filters and already knows the total (count=no) — the count is often the most
// expensive part of a list endpoint; -1 tells the client to keep its value.
func (s *Store) countTotal(r *http.Request, sql string, args ...interface{}) (int64, error) {
	if r.URL.Query().Get("count") == "no" {
		return -1, nil
	}
	var total int64
	err := s.pool.QueryRow(r.Context(), sql, args...).Scan(&total)
	return total, err
}

func listResponse(data interface{}, total int64, p listParams) map[string]interface{} {
	return map[string]interface{}{
		"data":   data,
		"limit":  p.limit,
		"offset": p.offset,
		"total":  total,
	}
}

func atoiOr(s string, def int) int {
	if v, err := strconv.Atoi(s); err == nil {
		return v
	}
	return def
}
