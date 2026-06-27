// Package catalog implements stage 05: the read REST API for music/video
// resources, full-text search, home sections, and favorites/dislikes.
package catalog

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the catalog data/HTTP layer.
type Store struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger) *Store {
	return &Store{pool: pool, log: log}
}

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
