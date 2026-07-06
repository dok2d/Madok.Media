package catalog

import (
	"encoding/json"
	"io"
	"net/http"
)

// The genre map page draws the library as a graph: genre nodes sized by track
// count, edges between genres that share artists. Edges are derived from the
// library itself (a track's genre is per-track, so one artist commonly spans
// genres) — exact by construction, no external taxonomy to mis-match against.
type genreMapNode struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Tracks  int    `json:"tracks"`
	Artists int    `json:"artists"`
	// UserPlays personalises the map (node "heat") without changing its shape.
	UserPlays int `json:"user_plays"`
}

type genreMapEdge struct {
	A      string  `json:"a"`
	B      string  `json:"b"`
	Shared int     `json:"shared"` // artists present in both genres
	Weight float64 `json:"weight"` // shared / artists of the smaller genre, (0..1]
	// Admin overrides (genre_link_overrides): a manual link, or an auto link
	// hidden by the admin. Hidden edges still ship so the admin edit mode can
	// show and un-hide them; regular rendering skips them.
	Manual bool `json:"manual,omitempty"`
	Hidden bool `json:"hidden,omitempty"`
}

// genreMap returns nodes+edges for the genre graph. Same catalog scope as
// listGenres: main-catalog tracks only, genres that actually have tracks.
func (s *Store) genreMap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := userID(r)

	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.name, count(t.id), count(DISTINCT t.artist_id)
		FROM genres g
		JOIN tracks t ON t.genre_id = g.id AND t.section_id IS NULL AND t.deleted_at IS NULL
		GROUP BY g.id, g.name
		ORDER BY g.name`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	nodes := []genreMapNode{}
	byID := map[string]int{}
	for rows.Next() {
		var n genreMapNode
		if err := rows.Scan(&n.ID, &n.Name, &n.Tracks, &n.Artists); err != nil {
			rows.Close()
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		byID[n.ID] = len(nodes)
		nodes = append(nodes, n)
	}
	rows.Close()

	plays, err := s.pool.Query(ctx, `
		SELECT t.genre_id, count(*)
		FROM listening_events le JOIN tracks t ON t.id = le.track_id
		WHERE le.user_id = $1 AND t.genre_id IS NOT NULL AND t.section_id IS NULL
		GROUP BY t.genre_id`, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	for plays.Next() {
		var gid string
		var n int
		if plays.Scan(&gid, &n) == nil {
			if i, ok := byID[gid]; ok {
				nodes[i].UserPlays = n
			}
		}
	}
	plays.Close()

	// An artist "belongs" to every genre they have a catalog track in; an edge
	// counts artists shared by two genres. Weight normalizes by the smaller
	// genre's artist pool so a huge genre doesn't dominate every edge.
	eRows, err := s.pool.Query(ctx, `
		WITH ag AS (
			SELECT DISTINCT artist_id, genre_id FROM tracks
			WHERE artist_id IS NOT NULL AND genre_id IS NOT NULL
			  AND section_id IS NULL AND deleted_at IS NULL
		), gsize AS (SELECT genre_id, count(*) AS n FROM ag GROUP BY genre_id)
		SELECT a.genre_id, b.genre_id, count(*),
		       count(*)::float / least(ga.n, gb.n)
		FROM ag a
		JOIN ag b ON b.artist_id = a.artist_id AND a.genre_id < b.genre_id
		JOIN gsize ga ON ga.genre_id = a.genre_id
		JOIN gsize gb ON gb.genre_id = b.genre_id
		GROUP BY a.genre_id, b.genre_id, ga.n, gb.n
		ORDER BY count(*) DESC`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	edges := []genreMapEdge{}
	for eRows.Next() {
		var e genreMapEdge
		if err := eRows.Scan(&e.A, &e.B, &e.Shared, &e.Weight); err != nil {
			eRows.Close()
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		edges = append(edges, e)
	}
	eRows.Close()

	// Apply admin overrides: 'hide' flags an auto edge, 'add' either pins the
	// weight of an existing edge or creates a manual one from scratch.
	type ovr struct {
		mode   string
		weight float64
	}
	oRows, err := s.pool.Query(ctx, `SELECT genre_a, genre_b, mode, weight FROM genre_link_overrides`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	ovrs := map[[2]string]ovr{}
	for oRows.Next() {
		var a, b string
		var o ovr
		if oRows.Scan(&a, &b, &o.mode, &o.weight) == nil {
			ovrs[[2]string{a, b}] = o
		}
	}
	oRows.Close()
	for i := range edges {
		key := [2]string{edges[i].A, edges[i].B}
		o, ok := ovrs[key]
		if !ok {
			continue
		}
		delete(ovrs, key)
		if o.mode == "hide" {
			edges[i].Hidden = true
		} else {
			edges[i].Weight = o.weight
			edges[i].Manual = true
		}
	}
	for key, o := range ovrs {
		if o.mode != "add" {
			continue // 'hide' of an edge that no longer auto-derives — nothing to hide
		}
		if _, okA := byID[key[0]]; !okA {
			continue
		}
		if _, okB := byID[key[1]]; !okB {
			continue
		}
		edges = append(edges, genreMapEdge{A: key[0], B: key[1], Weight: o.weight, Manual: true})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"nodes": nodes, "edges": edges})
}

// adminSetGenreLink upserts a genre-link override: mode 'add' creates a manual
// link (or pins the weight of an auto one), 'hide' removes an auto link from
// the map. PUT /api/v1/admin/genres/links {a, b, mode, weight?}.
func (s *Store) adminSetGenreLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		A      string  `json:"a"`
		B      string  `json:"b"`
		Mode   string  `json:"mode"`
		Weight float64 `json:"weight"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if req.A == "" || req.B == "" || req.A == req.B {
		writeErr(w, http.StatusBadRequest, "bad_pair", "two distinct genre ids required")
		return
	}
	if req.Mode != "add" && req.Mode != "hide" {
		writeErr(w, http.StatusBadRequest, "bad_mode", "mode must be add or hide")
		return
	}
	if req.Weight <= 0 || req.Weight > 1 {
		req.Weight = 0.5
	}
	// Canonical pair order; lowercase-hex UUID strings sort like PG's uuid.
	a, b := req.A, req.B
	if a > b {
		a, b = b, a
	}
	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO genre_link_overrides (genre_a, genre_b, mode, weight)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (genre_a, genre_b) DO UPDATE SET mode = EXCLUDED.mode, weight = EXCLUDED.weight`,
		a, b, req.Mode, req.Weight); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_link", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDeleteGenreLink removes an override, returning the pair to its
// auto-derived state. DELETE /api/v1/admin/genres/links?a=...&b=...
func (s *Store) adminDeleteGenreLink(w http.ResponseWriter, r *http.Request) {
	a, b := r.URL.Query().Get("a"), r.URL.Query().Get("b")
	if a == "" || b == "" {
		writeErr(w, http.StatusBadRequest, "bad_pair", "a and b query params required")
		return
	}
	if a > b {
		a, b = b, a
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM genre_link_overrides WHERE genre_a = $1 AND genre_b = $2`, a, b); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
