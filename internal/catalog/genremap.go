package catalog

import "net/http"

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
	defer eRows.Close()
	edges := []genreMapEdge{}
	for eRows.Next() {
		var e genreMapEdge
		if err := eRows.Scan(&e.A, &e.B, &e.Shared, &e.Weight); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		edges = append(edges, e)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"nodes": nodes, "edges": edges})
}
