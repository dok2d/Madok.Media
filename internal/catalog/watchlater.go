package catalog

// «Продолжить просмотр» и «Смотреть позже» for the video home + their full
// pages. Continue-watching groups in-progress episodes by their ROOT container
// (series): the card shows the series, the link opens the actual episode.
// Fully-watched items (>=95%) never appear.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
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
	// Два источника активности: сохранённые позиции И отметки «просмотрено»
	// (клиент после титров пишет позицию 0 + watched — без второго источника
	// досмотренный эпизод исчезал и сериал выпадал из «Продолжить просмотр»).
	rows, err := s.pool.Query(ctx, `
		SELECT vi.id, vi.title, vi.container_id, vi.duration_seconds,
		       vr.position_seconds, false AS watched, vr.updated_at AS at
		FROM video_resume_positions vr
		JOIN video_item vi ON vi.id = vr.media_id
		WHERE vr.user_id = $1 AND vr.media_type = 'item' AND vi.deleted_at IS NULL
		  AND vr.position_seconds > 5
		UNION ALL
		SELECT vi.id, vi.title, vi.container_id, vi.duration_seconds,
		       w.position_seconds, true AS watched, w.watched_at AS at
		FROM watched_items w
		JOIN video_item vi ON vi.id = w.item_id
		WHERE w.user_id = $1 AND vi.deleted_at IS NULL
		ORDER BY at DESC
		LIMIT 400`, uid)
	if err != nil {
		return nil, err
	}
	type prog struct {
		id, title   string
		containerID *string
		dur         *float64
		pos         float64
		watched     bool
		at          time.Time
	}
	var items []prog
	for rows.Next() {
		var p prog
		if err := rows.Scan(&p.id, &p.title, &p.containerID, &p.dur, &p.pos, &p.watched, &p.at); err != nil {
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
		// «Дошёл до титров» = досмотрено, даже без явной отметки watched.
		finished := p.watched || (p.dur != nil && *p.dur > 0 && p.pos >= *p.dur*0.95)
		key := "item:" + p.id
		var node MediaNode
		switch {
		case p.containerID != nil:
			rootID, root := rootOf(*p.containerID, containers)
			key = "series:" + rootID
			if seen[key] {
				continue // более свежая активность сериала уже в списке
			}
			cover := rootID
			if root.coverID != nil && *root.coverID != "" {
				cover = *root.coverID
			}
			if finished {
				// Эпизод досмотрен → карточка сериала ведёт на СЛЕДУЮЩИЙ
				// непросмотренный эпизод с начала; сериал закончен — карточки нет.
				nextID, nextTitle := s.nextUnwatched(ctx, rootID, uid, p.id)
				if nextID == "" {
					seen[key] = true
					continue
				}
				node = MediaNode{Kind: "leaf", Media: "video", Target: "item",
					ID: nextID, Title: root.title, Subtitle: "Далее: " + nextTitle, Cover: cover}
			} else {
				// A SERIES card whose link opens the in-progress EPISODE.
				node = MediaNode{Kind: "leaf", Media: "video", Target: "item",
					ID: p.id, Title: root.title, Subtitle: p.title, Cover: cover}
			}
		case finished:
			continue // одиночный фильм досмотрен — из «Продолжить» уходит
		default:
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
			continue
		}
		seen[key] = true
		out = append(out, node)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// nextUnwatched находит первый эпизод ПОСЛЕ заданного в порядке
// сезонов/серий всего поддерева сериала, который ещё не просмотрен и не
// досмотрен до титров. Пустая строка — сериал закончен.
func (s *Store) nextUnwatched(ctx context.Context, rootID, uid, afterID string) (string, string) {
	var id, title string
	_ = s.pool.QueryRow(ctx, `
		WITH RECURSIVE sub AS (
			SELECT id FROM video_container WHERE id = $1
			UNION ALL
			SELECT c.id FROM video_container c JOIN sub ON c.parent_id = sub.id
		), eps AS (
			SELECT vi.id, vi.title, vi.duration_seconds,
				row_number() OVER (ORDER BY c.ordinal, c.title, vi.ordinal, vi.title) AS seq
			FROM video_item vi JOIN video_container c ON c.id = vi.container_id
			WHERE vi.container_id IN (SELECT id FROM sub) AND vi.deleted_at IS NULL
		), cur AS (SELECT seq FROM eps WHERE id = $3)
		SELECT e.id, e.title FROM eps e, cur
		WHERE e.seq > cur.seq
		  AND NOT EXISTS (SELECT 1 FROM watched_items w WHERE w.user_id = $2 AND w.item_id = e.id)
		  AND NOT EXISTS (
			SELECT 1 FROM video_resume_positions vr
			WHERE vr.user_id = $2 AND vr.media_type = 'item' AND vr.media_id = e.id
			  AND COALESCE(e.duration_seconds, 0) > 0
			  AND vr.position_seconds >= e.duration_seconds * 0.95)
		ORDER BY e.seq LIMIT 1`, rootID, uid, afterID).Scan(&id, &title)
	return id, title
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
