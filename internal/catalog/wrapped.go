package catalog

// "Итоги" — periodic listening recaps built from listening_events. The yearly
// recap goes live on the music home from December 10; seasonal recaps on the
// 10th of March (зима), June (весна), September (лето) and December (осень).
// Each recap window stays visible until the end of its announcement month.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type WrappedArtist struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Plays   int     `json:"plays"`
	Minutes float64 `json:"minutes"`
}

type WrappedGenre struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Plays int    `json:"plays"`
}

type Wrapped struct {
	Kind         string          `json:"kind"`  // "year" | "season"
	Label        string          `json:"label"` // "Итоги 2026" / "Итоги осени 2026"
	PeriodStart  time.Time       `json:"period_start"`
	PeriodEnd    time.Time       `json:"period_end"`
	TotalMinutes float64         `json:"total_minutes"`
	TotalPlays   int             `json:"total_plays"`
	TotalTracks  int             `json:"total_tracks"`
	TopTracks    []Track         `json:"top_tracks"`
	TopArtists   []WrappedArtist `json:"top_artists"`
	TopGenres    []WrappedGenre  `json:"top_genres"`
}

type wrappedWindow struct {
	kind       string
	label      string
	start, end time.Time
}

var seasonNames = map[time.Month]string{
	time.March:     "зимы",
	time.June:      "весны",
	time.September: "лета",
	time.December:  "осени",
}

// activeWrappedWindows returns the recap windows visible at t: from the 10th of
// an announcement month until the 1st of the next month.
func activeWrappedWindows(t time.Time) []wrappedWindow {
	var out []wrappedWindow
	m, y, d := t.Month(), t.Year(), t.Day()
	name, seasonal := seasonNames[m]
	if !seasonal || d < 10 {
		return out
	}
	loc := t.Location()
	// The season that just ended spans the three months before the announcement.
	seasonStart := time.Date(y, m-3, 1, 0, 0, 0, 0, loc) // Go normalizes month arithmetic
	seasonEnd := time.Date(y, m, 1, 0, 0, 0, 0, loc)
	if m == time.December {
		out = append(out, wrappedWindow{
			kind:  "year",
			label: fmt.Sprintf("Итоги %d", y),
			start: time.Date(y, time.January, 1, 0, 0, 0, 0, loc),
			end:   time.Date(y+1, time.January, 1, 0, 0, 0, 0, loc),
		})
	}
	out = append(out, wrappedWindow{
		kind:  "season",
		label: fmt.Sprintf("Итоги %s %d", name, y),
		start: seasonStart,
		end:   seasonEnd,
	})
	return out
}

// latestSeasonWindow is the most recently COMPLETED season at t. Seasons end
// on the 1st of March/June/September/December; the recap page shows the last
// finished one all year round, while the home banner (activeWrappedWindows)
// stays limited to the announcement windows.
func latestSeasonWindow(t time.Time) wrappedWindow {
	loc := t.Location()
	var end time.Time
	for _, bm := range []time.Month{time.December, time.September, time.June, time.March} {
		if cand := time.Date(t.Year(), bm, 1, 0, 0, 0, 0, loc); !cand.After(t) {
			end = cand
			break
		}
	}
	if end.IsZero() { // January–February: the season that ended on December 1st
		end = time.Date(t.Year()-1, time.December, 1, 0, 0, 0, 0, loc)
	}
	return wrappedWindow{
		kind:  "season",
		label: fmt.Sprintf("Итоги %s %d", seasonNames[end.Month()], end.Year()),
		start: time.Date(end.Year(), end.Month()-3, 1, 0, 0, 0, 0, loc),
		end:   end,
	}
}

// pageWindows returns what the «Итоги» page offers at t: the announcement
// windows plus — when no seasonal window is open — the latest completed season.
func pageWindows(t time.Time) []wrappedWindow {
	out := activeWrappedWindows(t)
	for _, w := range out {
		if w.kind == "season" {
			return out
		}
	}
	return append(out, latestSeasonWindow(t))
}

// buildWrapped aggregates one recap window for the user.
func (s *Store) buildWrapped(ctx context.Context, uid string, wnd wrappedWindow) (*Wrapped, error) {
	w := &Wrapped{Kind: wnd.kind, Label: wnd.label, PeriodStart: wnd.start, PeriodEnd: wnd.end}

	// Totals. Plays shorter than 30s are noise (instant skips). Section tracks
	// (podcasts/audiobooks) are excluded everywhere in the recap — the catalog
	// isolation rule; an audiobook binge must not become «топ-исполнитель года».
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(played_seconds)/60, 0), count(*), count(DISTINCT track_id)
		FROM listening_events le
		WHERE user_id=$1 AND started_at >= $2 AND started_at < $3 AND played_seconds >= 30
		  AND EXISTS (SELECT 1 FROM tracks t WHERE t.id = le.track_id AND t.section_id IS NULL)`,
		uid, wnd.start, wnd.end).Scan(&w.TotalMinutes, &w.TotalPlays, &w.TotalTracks); err != nil {
		return nil, err
	}

	// Top tracks: by play count, then listened time. Filtering section/deleted
	// tracks HERE keeps all 20 rank slots useful (tracksByIDs would silently
	// drop them after ranking otherwise).
	rows, err := s.pool.Query(ctx, `
		SELECT le.track_id, count(*) AS plays
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id AND t.section_id IS NULL AND t.deleted_at IS NULL
		WHERE le.user_id=$1 AND le.started_at >= $2 AND le.started_at < $3 AND le.played_seconds >= 30
		GROUP BY le.track_id ORDER BY plays DESC, sum(le.played_seconds) DESC LIMIT 20`,
		uid, wnd.start, wnd.end)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		var plays int
		if err := rows.Scan(&id, &plays); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tracks, err := s.tracksByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	// tracksByIDs returns arbitrary order — restore the ranking.
	byID := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		byID[t.ID] = t
	}
	w.TopTracks = []Track{}
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			w.TopTracks = append(w.TopTracks, t)
		}
	}

	// Top artists.
	rows, err = s.pool.Query(ctx, `
		SELECT ar.id, ar.name, count(*) AS plays, COALESCE(sum(le.played_seconds)/60, 0)
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id AND t.section_id IS NULL
		JOIN artists ar ON ar.id = t.artist_id
		WHERE le.user_id=$1 AND le.started_at >= $2 AND le.started_at < $3 AND le.played_seconds >= 30
		GROUP BY ar.id, ar.name ORDER BY plays DESC LIMIT 10`,
		uid, wnd.start, wnd.end)
	if err != nil {
		return nil, err
	}
	w.TopArtists = []WrappedArtist{}
	for rows.Next() {
		var a WrappedArtist
		if err := rows.Scan(&a.ID, &a.Name, &a.Plays, &a.Minutes); err != nil {
			rows.Close()
			return nil, err
		}
		w.TopArtists = append(w.TopArtists, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Top genres.
	rows, err = s.pool.Query(ctx, `
		SELECT g.id, g.name, count(*) AS plays
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id AND t.section_id IS NULL
		JOIN genres g ON g.id = t.genre_id
		WHERE le.user_id=$1 AND le.started_at >= $2 AND le.started_at < $3 AND le.played_seconds >= 30
		GROUP BY g.id, g.name ORDER BY plays DESC LIMIT 5`,
		uid, wnd.start, wnd.end)
	if err != nil {
		return nil, err
	}
	w.TopGenres = []WrappedGenre{}
	for rows.Next() {
		var g WrappedGenre
		if err := rows.Scan(&g.ID, &g.Name, &g.Plays); err != nil {
			rows.Close()
			return nil, err
		}
		w.TopGenres = append(w.TopGenres, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return w, nil
}

// GET /api/v1/music/wrapped — the recaps in their announcement window plus the
// latest completed season (always available on the page).
func (s *Store) getWrapped(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	out := map[string]interface{}{"year": nil, "season": nil}
	for _, wnd := range pageWindows(time.Now()) {
		wr, err := s.buildWrapped(r.Context(), uid, wnd)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out[wnd.kind] = wr
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/music/wrapped/save {kind} — materialize the recap's top-50 as a
// regular playlist owned by the caller.
func (s *Store) saveWrapped(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req struct {
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid json")
		return
	}
	var wnd *wrappedWindow
	for _, cand := range pageWindows(time.Now()) {
		if cand.kind == req.Kind {
			c := cand
			wnd = &c
			break
		}
	}
	if wnd == nil {
		writeErr(w, http.StatusNotFound, "not_available", "итоги сейчас недоступны")
		return
	}

	ctx := r.Context()
	rows, err := s.pool.Query(ctx, `
		SELECT le.track_id
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id AND t.section_id IS NULL AND t.deleted_at IS NULL
		WHERE le.user_id=$1 AND le.started_at >= $2 AND le.started_at < $3 AND le.played_seconds >= 30
		GROUP BY le.track_id ORDER BY count(*) DESC, sum(le.played_seconds) DESC LIMIT 50`,
		uid, wnd.start, wnd.end)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if len(ids) == 0 {
		writeErr(w, http.StatusNotFound, "empty", "за этот период нет прослушиваний")
		return
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var plID string
	if err := tx.QueryRow(ctx,
		`INSERT INTO playlists (owner_id, name) VALUES ($1, $2) RETURNING id`,
		uid, wnd.label).Scan(&plID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx,
			`INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1, $2, $3)
			 ON CONFLICT DO NOTHING`, plID, id, i); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": plID, "name": wnd.label})
}
