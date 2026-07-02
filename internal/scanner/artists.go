package scanner

import (
	"context"
	"regexp"
	"strings"
)

// featRe matches a standalone " feat. / ft / featuring " marker, optionally
// opening a bracket. The leading (^|\s) boundary is REQUIRED — without it the
// old `\s*[\(\[]?` matched empty and split mid-word ("Daft Punk" on the inner
// "ft "). "with" is intentionally NOT a marker: it appears inside legitimate
// band names ("Us With Us") far too often to split on safely.
var featRe = regexp.MustCompile(`(?i)(?:^|\s)[\(\[]?(?:feat\.?|ft\.?|featuring)\s+`)

// moderate (non-feat) delimiters; slash/plus are intentionally excluded so names
// like "AC/DC" and "Florence + the Machine" survive.
var artistDelims = []string{
	" vs. ", " versus ", " vs ", " x ", " X ", "; ", "；", "，", "、", " & ", ", ",
}

// splitArtists parses a raw artist tag into individual names (moderate strategy).
// A full string present in noSplit (lower-cased) is never split.
func splitArtists(raw string, noSplit map[string]bool) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if noSplit[strings.ToLower(raw)] {
		return []string{raw}
	}
	var out []string
	parts := featRe.Split(raw, -1)
	for i, part := range parts {
		part = strings.TrimSpace(part)
		// Only the feat-clause (2nd+ segment) may carry a trailing ")"/"]" from
		// the "(feat. X)" wrapper; stripping brackets unconditionally corrupted
		// names like "Sunn O)))" and "(G)I-DLE" on the primary segment.
		if i > 0 {
			part = strings.TrimRight(part, ")]")
		}
		out = append(out, splitDelims(part, noSplit)...)
	}
	return dedupeKeepOrder(out)
}

func splitDelims(s string, noSplit map[string]bool) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if noSplit[strings.ToLower(s)] {
		return []string{s}
	}
	repl := s
	for _, d := range artistDelims {
		repl = strings.ReplaceAll(repl, d, "\x00")
	}
	if !strings.Contains(repl, "\x00") {
		return []string{s}
	}
	var out []string
	for _, p := range strings.Split(repl, "\x00") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func dedupeKeepOrder(names []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		k := strings.ToLower(n)
		if n != "" && !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	return out
}

// loadNoSplit reads the admin-editable "do not split" set (lower-cased).
func (e *Engine) loadNoSplit(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	rows, err := e.pool.Query(ctx, `SELECT name FROM artist_no_split`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			out[strings.ToLower(strings.TrimSpace(n))] = true
		}
	}
	return out
}

// resolveArtists splits a raw artist tag, upserts each, and returns the ordered
// ids plus the primary (first) artist for back-compatible single-artist columns.
func (e *Engine) resolveArtists(ctx context.Context, raw string) ([]string, *string, error) {
	ids, err := e.upsertArtists(ctx, splitArtists(raw, e.noSplitMap(ctx)))
	if err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		id, err := e.upsertArtist(ctx, "") // "(Unknown Artist)"
		if err != nil {
			return nil, nil, err
		}
		if id != nil {
			ids = []string{*id}
		}
	}
	var primary *string
	if len(ids) > 0 {
		primary = &ids[0]
	}
	return ids, primary, nil
}

// upsertArtists resolves each name to an artist id (case-insensitive), in order.
func (e *Engine) upsertArtists(ctx context.Context, names []string) ([]string, error) {
	ids := make([]string, 0, len(names))
	for _, n := range names {
		id, err := e.upsertArtist(ctx, n)
		if err != nil {
			return nil, err
		}
		if id != nil {
			ids = append(ids, *id)
		}
	}
	return ids, nil
}

// setTrackArtists replaces a track's artist links with the given ordered ids.
func (e *Engine) setTrackArtists(ctx context.Context, trackID string, artistIDs []string) {
	if _, err := e.pool.Exec(ctx, `DELETE FROM track_artists WHERE track_id=$1`, trackID); err != nil {
		e.log.Warn("clear track_artists", "track", trackID, "error", err)
		return
	}
	for i, aid := range artistIDs {
		if _, err := e.pool.Exec(ctx,
			`INSERT INTO track_artists (track_id, artist_id, position) VALUES ($1,$2,$3)
			 ON CONFLICT DO NOTHING`, trackID, aid, i); err != nil {
			e.log.Warn("insert track_artists", "track", trackID, "error", err)
		}
	}
}

// addAlbumArtists accumulates artist links on an album (compilations gather all).
func (e *Engine) addAlbumArtists(ctx context.Context, albumID string, artistIDs []string) {
	for i, aid := range artistIDs {
		if _, err := e.pool.Exec(ctx,
			`INSERT INTO album_artists (album_id, artist_id, position) VALUES ($1,$2,$3)
			 ON CONFLICT DO NOTHING`, albumID, aid, i); err != nil {
			e.log.Warn("insert album_artists", "album", albumID, "error", err)
		}
	}
}
