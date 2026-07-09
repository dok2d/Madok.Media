package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Section is an admin-defined content category for the music or video area.
type Section struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Parser      string `json:"parser"`
	DisplayType string `json:"display_type"`
	ContentType string `json:"content_type"`
	AutoAdvance bool   `json:"auto_advance"`
	Shuffle     bool   `json:"shuffle"`
	IsBuiltin   bool   `json:"is_builtin"`
	ShowOnHome  bool   `json:"show_on_home"`
	Position    int    `json:"position"`
	ItemCount   int    `json:"item_count"`
	// LatestAdded: newest item timestamp — the frontend shows a "new" badge
	// when it is later than the user's last visit to the section.
	LatestAdded *time.Time `json:"latest_added,omitempty"`
}

// ── Public reads ───────────────────────────────────────────────────

// listSections returns the sections for one domain (music|video) with a live
// item count, ordered for display.
func (s *Store) listSections(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	if domain != "music" && domain != "video" {
		domain = "video"
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT se.id, se.name, se.domain, se.parser, se.display_type, se.content_type,
		       se.auto_advance, se.shuffle, se.is_builtin, se.show_on_home, se.position,
		       CASE
		            WHEN se.domain = 'music' AND se.content_type <> 'clips'
		                 THEN (SELECT count(*) FROM tracks t WHERE t.section_id = se.id AND t.deleted_at IS NULL)
		            ELSE (SELECT count(*) FROM video_item vi WHERE vi.section_id = se.id AND vi.deleted_at IS NULL)
		       END AS item_count,
		       CASE
		            WHEN se.domain = 'music' AND se.content_type <> 'clips'
		                 THEN (SELECT max(created_at) FROM tracks t WHERE t.section_id = se.id AND t.deleted_at IS NULL)
		            ELSE (SELECT max(created_at) FROM video_item vi WHERE vi.section_id = se.id AND vi.deleted_at IS NULL)
		       END AS latest_added
		FROM sections se
		WHERE se.domain = $1
		ORDER BY se.position, se.name`, domain)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Section{}
	for rows.Next() {
		var se Section
		if err := rows.Scan(&se.ID, &se.Name, &se.Domain, &se.Parser, &se.DisplayType, &se.ContentType,
			&se.AutoAdvance, &se.Shuffle, &se.IsBuiltin, &se.ShowOnHome, &se.Position, &se.ItemCount, &se.LatestAdded); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, se)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// getSection returns one section as unified content (groups + leaves), so the
// client renders any domain the same way (see nodes.go).
func (s *Store) getSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var se Section
	err := s.pool.QueryRow(ctx, `SELECT id, name, domain, parser, display_type, content_type, auto_advance, shuffle, is_builtin, show_on_home, position
		FROM sections WHERE id = $1`, id).
		Scan(&se.ID, &se.Name, &se.Domain, &se.Parser, &se.DisplayType, &se.ContentType, &se.AutoAdvance, &se.Shuffle, &se.IsBuiltin, &se.ShowOnHome, &se.Position)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "section not found")
		return
	}

	content := SectionContent{Section: &se, Title: se.Name, Display: se.DisplayType, Groups: []MediaNode{}, Leaves: []MediaNode{}}

	// Music sections (other than video clips) hold audio tracks.
	if se.Domain == "music" && se.ContentType != "clips" {
		// "channel" parser → group tracks by folder (like video channels); order
		// by path keeps episodes within a folder in their natural order.
		order := `al.title NULLS LAST, t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title`
		if se.Parser == "channel" {
			order = `t.path`
		}
		rows, err := s.pool.Query(ctx, trackSelect+`
			WHERE t.section_id = $1 AND t.deleted_at IS NULL ORDER BY `+order, id)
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
		s.markFavorites(ctx, userID(r), tracks)
		if se.Parser == "channel" {
			groups, loose, err := s.groupTrackNodes(ctx, id, tracks)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			content.Groups = groups
			content.Leaves = loose
		} else {
			content.Leaves = trackNodes(tracks)
		}
		writeJSON(w, http.StatusOK, content)
		return
	}

	// Video section: top level is franchises (manual movie groups) and the
	// section's containers as groups, plus loose UNFRANCHISED items as leaves —
	// franchise members are folded behind their card.
	frNodes, err := s.sectionFranchiseNodes(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	conts, err := s.videoContainers(ctx, id, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	items, err := s.looseUnfranchisedItems(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	content.Groups = append(frNodes, containerNodes(conts)...)
	content.Leaves = itemNodes(items)
	writeJSON(w, http.StatusOK, content)
}

// groupTrackNodes buckets a music section's tracks by the first path segment
// under the section's assigned directory (longest-ancestor match), preserving
// order. Each folder becomes a group node whose children are the folder's track
// leaves (the audio analogue of a video channel). Files sitting directly in an
// assigned dir have no folder and are returned as loose root leaves — mirroring
// loose video items.
func (s *Store) groupTrackNodes(ctx context.Context, sectionID string, tracks []Track) (groups, loose []MediaNode, err error) {
	bases, err := s.sectionDirBases(ctx, sectionID)
	if err != nil {
		return nil, nil, err
	}
	paths, err := s.trackPaths(ctx, sectionID)
	if err != nil {
		return nil, nil, err
	}
	groups = []MediaNode{}
	loose = []MediaNode{}
	asCard := basesAsCards(bases)
	idx := map[string]int{}               // group title → index in groups
	subIdx := map[string]map[string]int{} // group title → subgroup title → index
	cover := func(t Track) string {
		if t.AlbumID != nil {
			return *t.AlbumID
		}
		return ""
	}
	for _, t := range tracks {
		name, sub := groupSegmentsForPath(paths[t.ID], bases, asCard)
		leaf := trackNode(t)
		if name == "" {
			loose = append(loose, leaf)
			continue
		}
		i, ok := idx[name]
		if !ok {
			i = len(groups)
			idx[name] = i
			subIdx[name] = map[string]int{}
			groups = append(groups, MediaNode{Kind: "group", Title: name, Cover: cover(t),
				Children: &NodeSet{Groups: []MediaNode{}, Leaves: []MediaNode{}}})
		}
		g := &groups[i]
		if g.Cover == "" {
			g.Cover = cover(t)
		}
		if sub == "" {
			g.Children.Leaves = append(g.Children.Leaves, leaf)
		} else {
			// Second path level (podcast seasons / audiobook parts) becomes a
			// nested group — previously these folders leaked to the TOP level and
			// different podcasts' "Season 1" dirs collapsed into one bucket.
			si, ok := subIdx[name][sub]
			if !ok {
				si = len(g.Children.Groups)
				subIdx[name][sub] = si
				g.Children.Groups = append(g.Children.Groups, MediaNode{Kind: "group", Title: sub,
					Cover: cover(t), Children: &NodeSet{Groups: []MediaNode{}, Leaves: []MediaNode{}}})
			}
			sg := &g.Children.Groups[si]
			if sg.Cover == "" {
				sg.Cover = cover(t)
			}
			sg.Children.Leaves = append(sg.Children.Leaves, leaf)
			sg.Count = len(sg.Children.Leaves)
		}
		g.Count++ // total tracks in the group, across nesting
	}
	return groups, loose, nil
}

func (s *Store) sectionDirBases(ctx context.Context, sectionID string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT path FROM section_dirs WHERE section_id = $1 ORDER BY length(path) DESC`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, strings.TrimRight(p, "/"))
	}
	return out, nil
}

func (s *Store) trackPaths(ctx context.Context, sectionID string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, path FROM tracks WHERE section_id = $1 AND deleted_at IS NULL`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, nil
}

// groupNameForPath returns the group (card) title for one file. This groups
// one card per audio folder (audiobook/podcast) regardless of whether the
// admin assigned the PARENT collection folder or each book's own folder to
// the section. Returns "" only for a file not under any assigned base
// (defensive; shouldn't happen for a section's own tracks).
func groupNameForPath(p string, bases []string) string {
	g, _ := groupSegmentsForPath(p, bases, basesAsCards(bases))
	return g
}

// basesAsCards decides, per assigned dir, whether the dir itself is one
// content folder — a podcast/audiobook that should be a single card — or a
// collection whose SUBfolders are the cards. Assigning each podcast's own
// folder is a natural workflow in the scanner tree, and grouping such a base
// by its first path segment used to surface season dirs at the top level,
// mixed in with other podcasts' names.
//
//   - a base nested inside another assigned base was assigned deliberately →
//     it is a card of its own;
//   - several unrelated bases (no ancestor/descendant relations) → the admin
//     assigned content folders one by one → each is a card;
//   - a base that CONTAINS other assigned bases, or a single assigned base,
//     is a collection → its subfolders become the cards (unchanged behavior).
func basesAsCards(bases []string) map[string]bool {
	m := map[string]bool{}
	for _, b := range bases {
		var hasAnc, hasDesc bool
		for _, o := range bases {
			if o == b {
				continue
			}
			if strings.HasPrefix(b, o+"/") {
				hasAnc = true
			}
			if strings.HasPrefix(o, b+"/") {
				hasDesc = true
			}
		}
		m[b] = hasAnc || (len(bases) > 1 && !hasDesc)
	}
	return m
}

// groupSegmentsForPath maps a track path to its (group, subgroup) titles
// relative to the section's assigned dirs. For a collection base:
//
//	base/file.mp3                → (base folder name, "")   — flat assignment
//	base/Podcast/ep.mp3          → ("Podcast", "")
//	base/Podcast/Season 1/e.mp3  → ("Podcast", "Season 1")  — deeper levels fold into the subgroup
//
// For a base that is itself a card (see basesAsCards):
//
//	base/ep.mp3                  → (base folder name, "")
//	base/Season 1/e.mp3          → (base folder name, "Season 1")
//
// Grouping by the FIRST segment under a collection base (not the file's
// immediate folder) keeps every podcast's season directories inside that
// podcast.
func groupSegmentsForPath(p string, bases []string, asCard map[string]bool) (group, sub string) {
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	for _, b := range bases {
		if p == b {
			return "", ""
		}
		if !strings.HasPrefix(p, b+"/") {
			continue
		}
		segs := strings.Split(strings.TrimPrefix(p, b+"/"), "/")
		if asCard[b] {
			if len(segs) == 1 {
				return path.Base(b), ""
			}
			return path.Base(b), segs[0]
		}
		switch len(segs) {
		case 1:
			return path.Base(b), "" // file directly in the assigned dir
		case 2:
			return segs[0], ""
		default:
			return segs[0], segs[1]
		}
	}
	return "", ""
}

// ── Admin: section CRUD ────────────────────────────────────────────

type sectionInput struct {
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Parser      string `json:"parser"`
	DisplayType string `json:"display_type"`
	ContentType string `json:"content_type"`
	AutoAdvance bool   `json:"auto_advance"`
	Shuffle     bool   `json:"shuffle"`
	ShowOnHome  bool   `json:"show_on_home"`
	Position    int    `json:"position"`
}

var validDisplay = map[string]bool{"grid": true, "list": true, "tiles": true, "table_preview": true}
var validContent = map[string]bool{"generic": true, "series": true, "clips": true}
var validParser = map[string]bool{"flat": true, "movie": true, "series": true, "channel": true}

func (in *sectionInput) normalize() {
	in.Name = strings.TrimSpace(in.Name)
	if in.Domain != "music" {
		in.Domain = "video"
	}
	if !validDisplay[in.DisplayType] {
		in.DisplayType = "grid"
	}
	if !validContent[in.ContentType] {
		in.ContentType = "generic"
	}
	if !validParser[in.Parser] {
		in.Parser = "movie"
	}
}

func (s *Store) adminCreateSection(w http.ResponseWriter, r *http.Request) {
	var in sectionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	in.normalize()
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name required")
		return
	}
	// Series-type sections are only meaningful for video.
	if in.ContentType == "series" {
		in.Domain = "video"
	}
	var id string
	err := s.pool.QueryRow(r.Context(), `
		INSERT INTO sections (name, domain, parser, display_type, content_type, auto_advance, shuffle, show_on_home, position)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		in.Name, in.Domain, in.Parser, in.DisplayType, in.ContentType, in.AutoAdvance, in.Shuffle, in.ShowOnHome, in.Position).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Store) adminUpdateSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in sectionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	in.normalize()
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name required")
		return
	}
	var oldParser string
	_ = s.pool.QueryRow(r.Context(), `SELECT parser FROM sections WHERE id=$1`, id).Scan(&oldParser)
	ct, err := s.pool.Exec(r.Context(), `
		UPDATE sections SET name=$1, parser=$2, display_type=$3, content_type=$4,
			auto_advance=$5, shuffle=$6, show_on_home=$7, position=$8
		WHERE id=$9`,
		in.Name, in.Parser, in.DisplayType, in.ContentType, in.AutoAdvance, in.Shuffle, in.ShowOnHome, in.Position, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Changing the parser re-groups already-indexed items in place.
	if oldParser != in.Parser && s.reindexer != nil {
		s.reindexer.ReindexSectionAsync(r.Context(), id)
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "section not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Store) adminDeleteSection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	// No built-in/undeletable sections in the unified model — any section can be
	// deleted; its containers/items/dir-assignments cascade away.
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM sections WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Admin: directory → section assignment ──────────────────────────

// adminGetSectionDir returns the section a directory is assigned to (if any).
func (s *Store) adminGetSectionDir(w http.ResponseWriter, r *http.Request) {
	dir := path.Clean(strings.ReplaceAll(r.URL.Query().Get("path"), "\\", "/"))
	var sectionID *string
	_ = s.pool.QueryRow(r.Context(), `SELECT section_id FROM section_dirs WHERE path=$1`, dir).Scan(&sectionID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": dir, "section_id": sectionID})
}

// adminSetSectionDir assigns (or clears, when section_id is empty) the section
// for a directory, then recomputes every movie's cached section.
func (s *Store) adminSetSectionDir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		SectionID string `json:"section_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "path required")
		return
	}
	// Normalize like scanned rows (slash form, no trailing slash / . segments) so
	// the LIKE-prefix retag actually matches.
	req.Path = path.Clean(strings.ReplaceAll(strings.TrimSpace(req.Path), "\\", "/"))
	ctx := r.Context()
	if req.SectionID == "" {
		if _, err := s.pool.Exec(ctx, `DELETE FROM section_dirs WHERE path=$1`, req.Path); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	} else {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO section_dirs (path, section_id) VALUES ($1,$2)
			ON CONFLICT (path) DO UPDATE SET section_id = EXCLUDED.section_id`, req.Path, req.SectionID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	// Re-parse only the rows under this folder, in place (no rescan/ffprobe): a
	// video move recomputes containers/ordinals, audio gets retagged. Runs in the
	// background with progress on the scan status. Falls back to the table-wide
	// recompute if no reindexer is wired.
	if s.reindexer != nil {
		// If a scan/move is already running the re-parse is rejected; the mapping
		// is saved but won't take effect until it's re-run, so tell the client.
		if !s.reindexer.ReassignPathAsync(ctx, req.Path) {
			writeJSON(w, http.StatusOK, map[string]string{
				"status":  "deferred",
				"message": "Назначение сохранено. Применится после завершения текущего сканирования/переноса — повторите «Сканировать в раздел» позже.",
			})
			return
		}
	} else if err := s.applySectionDirs(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// escapedDirPrefix is a SQL LIKE pattern matching paths strictly under sd.path,
// with %, _ and \ in the (column) directory escaped so real folder names
// containing those characters match literally (ESCAPE '\').
const escapedDirPrefix = `replace(replace(replace(sd.path, '\', '\\'), '%', '\%'), '_', '\_') || '/%' ESCAPE '\'`

// applySectionDirs recomputes section_id for movies and tracks from the
// directory assignments, matching each row to its nearest assigned ancestor
// directory (longest path). This re-tags already-scanned files in place, so a
// directory can be moved into a section without a rescan.
func (s *Store) applySectionDirs(ctx context.Context) error {
	// Match a row to its nearest assigned ancestor dir, but ONLY to a section of
	// the matching domain (movies→video, tracks→music) — otherwise audio under a
	// video-section folder would be mis-tagged (and dropped from the catalog),
	// and vice versa. sd.path is LIKE-escaped SQL-side so wildcard chars in a real
	// folder name (e.g. the "_" in "Urusei_Yatsura") match literally.
	for _, m := range []struct{ tbl, domain string }{{"movies", "video"}, {"tracks", "music"}} {
		if _, err := s.pool.Exec(ctx, `
			UPDATE `+m.tbl+` x SET section_id = (
				SELECT sd.section_id FROM section_dirs sd
				JOIN sections sec ON sec.id = sd.section_id AND sec.domain = $1
				WHERE x.path LIKE `+escapedDirPrefix+`
				ORDER BY length(sd.path) DESC
				LIMIT 1
			)`, m.domain); err != nil {
			return err
		}
	}
	// Series resolve their section from their episodes' paths (series-type
	// sections only).
	if _, err := s.pool.Exec(ctx, `
		UPDATE series s SET section_id = (
			SELECT sd.section_id
			FROM episodes e
			JOIN seasons se ON se.id = e.season_id
			JOIN section_dirs sd ON e.path LIKE sd.path || '/%'
			JOIN sections sec ON sec.id = sd.section_id AND sec.content_type = 'series'
			WHERE se.series_id = s.id
			ORDER BY length(sd.path) DESC
			LIMIT 1
		)`); err != nil {
		return err
	}
	return nil
}

// adminListSectionDirs lists all directory assignments (for the admin UI).
func (s *Store) adminListSectionDirs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT path, section_id FROM section_dirs ORDER BY path`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type dir struct {
		Path      string `json:"path"`
		SectionID string `json:"section_id"`
	}
	out := []dir{}
	for rows.Next() {
		var d dir
		if err := rows.Scan(&d.Path, &d.SectionID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}
