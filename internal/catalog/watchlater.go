package catalog

// «Продолжить просмотр» и «Смотреть позже» for the video home + their full
// pages. Continue-watching groups in-progress episodes by their ROOT container
// (series): the card shows the series, the link opens the actual episode.
// Fully-watched items (>=95%) never appear.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type containerLite struct {
	parentID *string
	title    string
	coverID  *string
}

// loadContainers returns a lightweight id → container map (the table holds at
// most hundreds of rows — one read beats N recursive queries).
func (s *Store) loadContainers(ctx context.Context) (map[string]containerLite, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, parent_id, title, cover_id FROM video_container`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]containerLite{}
	for rows.Next() {
		var id string
		var c containerLite
		if err := rows.Scan(&id, &c.parentID, &c.title, &c.coverID); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

func rootOf(id string, m map[string]containerLite) (string, containerLite) {
	cur, ok := m[id]
	for ok && cur.parentID != nil {
		next, ok2 := m[*cur.parentID]
		if !ok2 {
			break
		}
		id, cur, ok = *cur.parentID, next, true
	}
	return id, cur
}

// continueNodes builds the continue-watching cards: newest first, one card per
// series (or per standalone movie), linking to the exact in-progress episode.
// Progress lives in video_resume_positions — the player reports there every
// few seconds. (watched_items is only written when playback crosses ~90%, so
// reading it here meant the row was permanently empty.) Items already marked
// watched are excluded; duration 0/NULL (probe failed) still qualifies.
func (s *Store) continueNodes(ctx context.Context, uid string, limit int) ([]MediaNode, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT vi.id, vi.title, vi.container_id, vi.duration_seconds, vr.position_seconds
		FROM video_resume_positions vr
		JOIN video_item vi ON vi.id = vr.media_id
		WHERE vr.user_id = $1 AND vr.media_type = 'item' AND vi.deleted_at IS NULL
		  AND vr.position_seconds > 5
		  AND (COALESCE(vi.duration_seconds, 0) <= 0 OR vr.position_seconds < vi.duration_seconds * 0.95)
		  AND NOT EXISTS (SELECT 1 FROM watched_items wi WHERE wi.user_id = vr.user_id AND wi.item_id = vi.id)
		ORDER BY vr.updated_at DESC
		LIMIT 200`, uid)
	if err != nil {
		return nil, err
	}
	type prog struct {
		id, title   string
		containerID *string
		dur         *float64
		pos         float64
	}
	var items []prog
	for rows.Next() {
		var p prog
		if err := rows.Scan(&p.id, &p.title, &p.containerID, &p.dur, &p.pos); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []MediaNode{}, nil
	}

	containers, err := s.loadContainers(ctx)
	if err != nil {
		return nil, err
	}

	out := []MediaNode{}
	seen := map[string]bool{}
	for _, p := range items {
		key := "item:" + p.id
		var node MediaNode
		if p.containerID != nil {
			rootID, root := rootOf(*p.containerID, containers)
			key = "series:" + rootID
			cover := rootID
			if root.coverID != nil && *root.coverID != "" {
				cover = *root.coverID
			}
			// A SERIES card whose link opens the in-progress EPISODE.
			node = MediaNode{Kind: "leaf", Media: "video", Target: "item",
				ID: p.id, Title: root.title, Subtitle: p.title, Cover: cover}
		} else {
			sub := ""
			if p.dur != nil && *p.dur > 0 {
				if left := (*p.dur - p.pos) / 60; left >= 1 {
					sub = fmt.Sprintf("осталось %d мин", int(left+0.5))
				}
			}
			node = MediaNode{Kind: "leaf", Media: "video", Target: "item",
				ID: p.id, Title: p.title, Subtitle: sub, Cover: p.id}
		}
		if seen[key] {
			continue // a newer episode of this series already made the list
		}
		seen[key] = true
		out = append(out, node)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// GET /api/v1/video/continue — the full continue-watching list.
func (s *Store) videoContinue(w http.ResponseWriter, r *http.Request) {
	limit := atoiOr(r.URL.Query().Get("limit"), 100)
	if limit < 1 || limit > 200 {
		limit = 100
	}
	nodes, err := s.continueNodes(r.Context(), userID(r), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": nodes})
}

// watchLaterNodes returns the user's list, newest first, plus the raw id sets
// the frontend keeps for card badges.
func (s *Store) watchLaterNodes(ctx context.Context, uid string, limit int) (nodes []MediaNode, itemIDs, contIDs []string, err error) {
	rows, err := s.pool.Query(ctx, `
		SELECT wl.item_id, wl.container_id,
			vi.title, vi.year,
			vc.title, vc.cover_id
		FROM watch_later wl
		LEFT JOIN video_item vi ON vi.id = wl.item_id AND vi.deleted_at IS NULL
		LEFT JOIN video_container vc ON vc.id = wl.container_id
		WHERE wl.user_id = $1
		ORDER BY wl.created_at DESC`, uid)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	nodes = []MediaNode{}
	itemIDs, contIDs = []string{}, []string{}
	for rows.Next() {
		var itemID, contID, viTitle *string
		var viYear *int
		var vcTitle, vcCover *string
		if err := rows.Scan(&itemID, &contID, &viTitle, &viYear, &vcTitle, &vcCover); err != nil {
			return nil, nil, nil, err
		}
		switch {
		case itemID != nil && viTitle != nil:
			itemIDs = append(itemIDs, *itemID)
			if len(nodes) < limit {
				nodes = append(nodes, MediaNode{Kind: "leaf", Media: "video", Target: "item",
					ID: *itemID, Title: *viTitle, Year: viYear, Cover: *itemID})
			}
		case contID != nil && vcTitle != nil:
			contIDs = append(contIDs, *contID)
			cover := *contID
			if vcCover != nil && *vcCover != "" {
				cover = *vcCover
			}
			if len(nodes) < limit {
				nodes = append(nodes, MediaNode{Kind: "group", Target: "container",
					ID: *contID, Title: *vcTitle, Cover: cover})
			}
		}
	}
	return nodes, itemIDs, contIDs, rows.Err()
}

// GET /api/v1/video/watch-later
func (s *Store) watchLaterList(w http.ResponseWriter, r *http.Request) {
	nodes, itemIDs, contIDs, err := s.watchLaterNodes(r.Context(), userID(r), 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": nodes, "item_ids": itemIDs, "container_ids": contIDs,
	})
}

// POST /api/v1/video/watch-later {kind: "item"|"container", id} — idempotent add.
func (s *Store) watchLaterAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "kind and id required")
		return
	}
	var sql string
	switch req.Kind {
	case "item":
		sql = `INSERT INTO watch_later (user_id, item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`
	case "container":
		sql = `INSERT INTO watch_later (user_id, container_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`
	default:
		writeErr(w, http.StatusBadRequest, "invalid_request", "kind must be item|container")
		return
	}
	if _, err := s.pool.Exec(r.Context(), sql, userID(r), req.ID); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_id", "could not add to watch later")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "added"})
}

// DELETE /api/v1/video/watch-later/{kind}/{id}
func (s *Store) watchLaterRemove(w http.ResponseWriter, r *http.Request) {
	kind, id := chi.URLParam(r, "kind"), chi.URLParam(r, "id")
	var sql string
	switch kind {
	case "item":
		sql = `DELETE FROM watch_later WHERE user_id = $1 AND item_id = $2`
	case "container":
		sql = `DELETE FROM watch_later WHERE user_id = $1 AND container_id = $2`
	default:
		writeErr(w, http.StatusBadRequest, "invalid_request", "kind must be item|container")
		return
	}
	if _, err := s.pool.Exec(r.Context(), sql, userID(r), id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}
