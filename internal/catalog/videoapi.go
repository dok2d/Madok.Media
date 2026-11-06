package catalog

import (
	"context"
	"encoding/json"
	"github.com/dok/madok-media/internal/auth"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// VideoContainer is a grouping node (series, season, channel, …).
type VideoContainer struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id,omitempty"`
	Level    int     `json:"level"`
	Label    *string `json:"label,omitempty"`
	Title    string  `json:"title"`
	Ordinal  int     `json:"ordinal"`
	CoverID  *string `json:"cover_id,omitempty"`
}

// VideoItem is a single playable video file.
type VideoItem struct {
	ID              string   `json:"id"`
	ContainerID     *string  `json:"container_id,omitempty"`
	Title           string   `json:"title"`
	Ordinal         int      `json:"ordinal"`
	Year            *int     `json:"year,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	PosterPath      *string  `json:"poster_path,omitempty"`
	Description     *string  `json:"description,omitempty"`
}

// videoContainers returns containers of a section under parentID (nil = top).
func (s *Store) videoContainers(ctx context.Context, sectionID string, parentID *string) ([]VideoContainer, error) {
	where := "section_id=$1 AND parent_id IS NULL"
	args := []interface{}{sectionID}
	if parentID != nil {
		where = "parent_id=$1"
		args = []interface{}{*parentID}
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, parent_id, level, label, title, ordinal, cover_id FROM video_container
		 WHERE `+where+` ORDER BY ordinal, title`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoContainer{}
	for rows.Next() {
		var c VideoContainer
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Level, &c.Label, &c.Title, &c.Ordinal, &c.CoverID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// videoItems returns items of a section under containerID (nil = loose/top).
func (s *Store) videoItems(ctx context.Context, sectionID string, containerID *string) ([]VideoItem, error) {
	where := "section_id=$1 AND container_id IS NULL"
	args := []interface{}{sectionID}
	if containerID != nil {
		where = "container_id=$1"
		args = []interface{}{*containerID}
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		 FROM video_item WHERE `+where+` AND deleted_at IS NULL ORDER BY ordinal, title`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoItem{}
	for rows.Next() {
		var v VideoItem
		if err := rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// videoHome aggregates content for the video landing page: a recently-added row
// plus, per section, a preview of its top-level entries (so it shows actual
// videos, not just a list of sections that duplicates the sidebar).
func (s *Store) videoHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Recently added across all sections.
	recent := []VideoItem{}
	rows, err := s.pool.Query(ctx, `
		SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		FROM video_item WHERE deleted_at IS NULL ORDER BY created_at DESC LIMIT 18`)
	if err == nil {
		for rows.Next() {
			var v VideoItem
			if rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description) == nil {
				recent = append(recent, v)
			}
		}
		rows.Close()
	}

	// "Continue watching": grouped by series (card = the title, link = the
	// in-progress episode); fully-watched items never show. Shared with the
	// full /video/continue page.
	uid := userID(r)
	contNodes, _ := s.continueNodes(ctx, uid, 18)
	wlNodes, _, _, _ := s.watchLaterNodes(ctx, uid, 18)

	// "Discover" — a random handful.
	discover := s.videoItemRows(ctx, `
		SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		FROM video_item WHERE deleted_at IS NULL ORDER BY random() LIMIT 18`)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"recent":      itemNodes(recent),
		"continue":    contNodes,
		"watch_later": wlNodes,
		"discover":    itemNodes(discover),
		"sections":    s.homeSections(ctx, "video"),
	})
}

// videoItemRows runs a query selecting the standard VideoItem columns and returns
// the rows (best-effort; errors yield an empty slice).
// videoItemRowsErr is videoItemRows with error propagation (for handlers that
// must distinguish "empty" from "failed").
func (s *Store) videoItemRowsErr(ctx context.Context, sql string, args ...interface{}) ([]VideoItem, error) {
	out := []VideoItem{}
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v VideoItem
		if err := rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) videoItemRows(ctx context.Context, sql string, args ...interface{}) []VideoItem {
	out := []VideoItem{}
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v VideoItem
		if rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description) == nil {
			out = append(out, v)
		}
	}
	return out
}

func (s *Store) videoContainersLimit(ctx context.Context, sectionID string, limit int) ([]VideoContainer, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, parent_id, level, label, title, ordinal, cover_id FROM video_container
		 WHERE section_id=$1 AND parent_id IS NULL ORDER BY random() LIMIT $2`, sectionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoContainer{}
	for rows.Next() {
		var c VideoContainer
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Level, &c.Label, &c.Title, &c.Ordinal, &c.CoverID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) videoItemsLimit(ctx context.Context, sectionID string, limit int) ([]VideoItem, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description FROM video_item
		 WHERE section_id=$1 AND container_id IS NULL AND deleted_at IS NULL ORDER BY random() LIMIT $2`, sectionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoItem{}
	for rows.Next() {
		var v VideoItem
		if err := rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// getContainer returns one container with its child containers and items.
func (s *Store) getContainer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var c VideoContainer
	var sectionID string
	err := s.pool.QueryRow(ctx,
		`SELECT id, section_id, parent_id, level, label, title, ordinal, cover_id FROM video_container WHERE id=$1`, id).
		Scan(&c.ID, &sectionID, &c.ParentID, &c.Level, &c.Label, &c.Title, &c.Ordinal, &c.CoverID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "container not found")
		return
	}
	children, _ := s.videoContainers(ctx, sectionID, &id)
	items, _ := s.videoItems(ctx, sectionID, &id)
	// Ancestor chain (top→parent) so a season page can link up to its series,
	// mirroring the episode page's breadcrumb.
	crumbs := s.containerBreadcrumb(ctx, c.ParentID)
	// Inherit the owning section's layout so drilling in keeps the same display.
	var display string
	_ = s.pool.QueryRow(ctx, `SELECT display_type FROM sections WHERE id=$1`, sectionID).Scan(&display)
	if display == "" {
		display = "grid"
	}
	resume := s.containerResume(ctx, id, userID(r))
	writeJSON(w, http.StatusOK, SectionContent{
		Container: &c, Title: c.Title, Display: display, Breadcrumb: crumbs,
		Groups: containerNodes(children), Leaves: itemNodes(items), Resume: resume,
	})
}

// containerResume finds the user's "continue watching" pointer inside a
// container subtree (seasons are child containers, so the walk is recursive):
// the most recently watched episode with its saved timecode, or — when that
// episode was finished (>=90%) — the NEXT episode in season/ordinal order from
// the start. Nil when nothing was watched yet or the series is fully done.
func (s *Store) containerResume(ctx context.Context, containerID, uid string) *ResumeInfo {
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE sub AS (
			SELECT id FROM video_container WHERE id = $1
			UNION ALL
			SELECT c.id FROM video_container c JOIN sub ON c.parent_id = sub.id
		), eps AS (
			SELECT vi.id, vi.title, vi.duration_seconds,
				CASE WHEN vi.container_id = $1 THEN '' ELSE c.title END AS season,
				row_number() OVER (ORDER BY c.ordinal, c.title, vi.ordinal, vi.title) AS seq
			FROM video_item vi JOIN video_container c ON c.id = vi.container_id
			WHERE vi.container_id IN (SELECT id FROM sub) AND vi.deleted_at IS NULL
		)
		SELECT e.id, e.title, e.season, e.seq, e.duration_seconds,
			COALESCE(w.position_seconds, -1),
			COALESCE(w.watched_at, to_timestamp(0))
		FROM eps e
		LEFT JOIN watched_items w ON w.item_id = e.id AND w.user_id = $2
		ORDER BY e.seq`, containerID, uid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	type ep struct {
		id, title, season string
		seq               int64
		dur               *float64
		pos               float64
		watchedAt         time.Time
	}
	var eps []ep
	for rows.Next() {
		var e ep
		if rows.Scan(&e.id, &e.title, &e.season, &e.seq, &e.dur, &e.pos, &e.watchedAt) != nil {
			return nil
		}
		eps = append(eps, e)
	}
	// Latest watched episode.
	last := -1
	for i, e := range eps {
		if e.pos >= 0 && (last < 0 || e.watchedAt.After(eps[last].watchedAt)) {
			last = i
		}
	}
	if last < 0 {
		return nil // nothing watched yet
	}
	e := eps[last]
	finished := e.dur != nil && *e.dur > 0 && e.pos >= *e.dur*0.9
	if !finished {
		return &ResumeInfo{ItemID: e.id, Title: e.title, Season: e.season, Position: e.pos, Duration: e.dur}
	}
	if last+1 < len(eps) {
		n := eps[last+1]
		return &ResumeInfo{ItemID: n.id, Title: n.title, Season: n.season, Position: 0, Duration: n.dur}
	}
	return nil // finished the final episode — nothing to continue
}

// getItem returns one video item plus its embedded audio tracks (for the player).
func (s *Store) getItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var v VideoItem
	err := s.pool.QueryRow(ctx,
		`SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		 FROM video_item WHERE id=$1 AND deleted_at IS NULL`, id).
		Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	tracks, _ := s.itemAudioTracks(ctx, id)
	// Adjacent items in the same section/container, for next/prev (auto-advance).
	// A section flagged «shuffle» (clips) advances to a random, preferably
	// unwatched item instead of the alphabetical neighbour.
	next := s.adjacentItem(ctx, id, true)
	if rnd, ok := s.shuffledNext(ctx, id, userID(r)); ok {
		next = rnd
	}
	prev := s.adjacentItem(ctx, id, false)
	crumbs := s.containerBreadcrumb(ctx, v.ContainerID)
	out := map[string]interface{}{
		"item": v, "audio_tracks": tracks, "next_id": next, "prev_id": prev, "breadcrumb": crumbs,
	}
	// Альтернативные названия — служебное поле поиска: отдаём только админу
	// (для предзаполнения формы редактирования), публично не светим.
	if u, ok := auth.UserObjFromContext(ctx); ok && u.Role == "admin" {
		var alt *string
		_ = s.pool.QueryRow(ctx, `SELECT alt_titles FROM video_item WHERE id=$1`, id).Scan(&alt)
		if alt != nil {
			out["alt_titles"] = *alt
		} else {
			out["alt_titles"] = ""
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// containerBreadcrumb returns the container chain top→leaf for a leaf container.
func (s *Store) containerBreadcrumb(ctx context.Context, leaf *string) []VideoContainer {
	out := []VideoContainer{}
	cur := leaf
	for cur != nil && len(out) < 8 {
		var c VideoContainer
		if err := s.pool.QueryRow(ctx,
			`SELECT id, parent_id, level, label, title, ordinal, cover_id FROM video_container WHERE id=$1`, *cur).
			Scan(&c.ID, &c.ParentID, &c.Level, &c.Label, &c.Title, &c.Ordinal, &c.CoverID); err != nil {
			break
		}
		out = append([]VideoContainer{c}, out...) // prepend (build top→leaf)
		cur = c.ParentID
	}
	return out
}

// ── Admin: video item / container editing ──────────────────────────

func (s *Store) adminEditItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string  `json:"title"`
		Year        int     `json:"year"`
		Description string  `json:"description"`
		AltTitles   *string `json:"alt_titles"` // nil = не менять
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE video_item SET title=COALESCE(NULLIF($2,''), title), year=NULLIF($3,0),
			description=NULLIF($4,''),
			alt_titles=CASE WHEN $5::text IS NULL THEN alt_titles ELSE NULLIF($5,'') END,
			updated_at=now() WHERE id=$1`,
		id, req.Title, req.Year, req.Description, req.AltTitles)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(),
		`UPDATE video_item SET deleted_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Store) adminEditContainer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE video_container SET title=COALESCE(NULLIF($2,''), title), updated_at=now() WHERE id=$1`,
		id, req.Title)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// adminDeleteContainer removes a container; its child containers cascade away
// and its items become loose (container_id SET NULL) in the same section.
func (s *Store) adminDeleteContainer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM video_container WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// adminSetContainerCover stores an uploaded cover for a container (keyed by id).
func (s *Store) adminSetContainerCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.covers == nil {
		writeErr(w, http.StatusServiceUnavailable, "covers_disabled", "cover storage unavailable")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "expected multipart upload")
		return
	}
	file, _, err := r.FormFile("cover")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "missing 'cover' file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "io_error", err.Error())
		return
	}
	if err := s.covers.Generate(id, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	_, _ = s.pool.Exec(r.Context(), `UPDATE video_container SET cover_id=$1, updated_at=now() WHERE id=$1`, id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Store) itemAudioTracks(ctx context.Context, itemID string) ([]VideoAudioTrack, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT index, COALESCE(language,''), COALESCE(codec,''), is_default FROM video_streams
		 WHERE item_id=$1 AND kind='audio' ORDER BY index`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoAudioTrack{}
	for rows.Next() {
		var t VideoAudioTrack
		if err := rows.Scan(&t.Index, &t.Language, &t.Codec, &t.IsDefault); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// adjacentItem returns the next/previous item id within the same section,
// container and franchise (ordered by ordinal,title); "" when there is none.
// Loose items (no container) of DIFFERENT sections share container_id = NULL,
// so without the section/franchise filter the last clip auto-advanced into an
// alphabetically adjacent movie.
func (s *Store) adjacentItem(ctx context.Context, id string, next bool) string {
	cmp, order := "<", "DESC"
	if next {
		cmp, order = ">", "ASC"
	}
	var out string
	_ = s.pool.QueryRow(ctx, `
		WITH cur AS (SELECT section_id, container_id, franchise_id, ordinal, title FROM video_item WHERE id=$1)
		SELECT vi.id FROM video_item vi, cur
		WHERE vi.deleted_at IS NULL AND vi.id <> $1
		  AND vi.section_id IS NOT DISTINCT FROM cur.section_id
		  AND vi.container_id IS NOT DISTINCT FROM cur.container_id
		  AND vi.franchise_id IS NOT DISTINCT FROM cur.franchise_id
		  AND (vi.ordinal, vi.title) `+cmp+` (cur.ordinal, cur.title)
		ORDER BY (vi.ordinal, vi.title) `+order+` LIMIT 1`, id).Scan(&out)
	return out
}

// shuffledNext honours the section's «shuffle» flag (admin → Разделы): a random
// other item of the same section/container, unwatched by this user when any
// is left. ok=false when the section is not shuffled or nothing else exists.
func (s *Store) shuffledNext(ctx context.Context, id, uid string) (string, bool) {
	var shuffle bool
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(se.shuffle, false) FROM video_item vi
		LEFT JOIN sections se ON se.id = vi.section_id
		WHERE vi.id = $1`, id).Scan(&shuffle); err != nil || !shuffle {
		return "", false
	}
	var out string
	err := s.pool.QueryRow(ctx, `
		WITH cur AS (SELECT section_id, container_id FROM video_item WHERE id=$1)
		SELECT vi.id FROM video_item vi, cur
		WHERE vi.deleted_at IS NULL AND vi.id <> $1
		  AND vi.section_id IS NOT DISTINCT FROM cur.section_id
		  AND vi.container_id IS NOT DISTINCT FROM cur.container_id
		ORDER BY EXISTS (SELECT 1 FROM watched_items w WHERE w.user_id = $2 AND w.item_id = vi.id), random()
		LIMIT 1`, id, uid).Scan(&out)
	return out, err == nil && out != ""
}
