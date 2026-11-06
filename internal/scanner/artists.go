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

// artistDelimRe matches any moderate delimiter (longer forms first, so " vs. "
// wins over " vs "). It tokenises a tag into segments and the delimiters
// between them, so a no-split name that itself contains delimiters («Simon &
// Garfunkel» inside «Simon & Garfunkel, Bob Dylan») can be re-joined.
var artistDelimRe = func() *regexp.Regexp {
	parts := make([]string, len(artistDelims))
	for i, d := range artistDelims {
		parts[i] = regexp.QuoteMeta(d)
	}
	return regexp.MustCompile(strings.Join(parts, "|"))
}()

func splitDelims(s string, noSplit map[string]bool) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if noSplit[strings.ToLower(s)] {
		return []string{s}
	}
	idx := artistDelimRe.FindAllStringIndex(s, -1)
	if len(idx) == 0 {
		return []string{s}
	}
	// segs[i] is the text before delims[i]; the last segment has no delimiter.
	var segs, delims []string
	last := 0
	for _, m := range idx {
		segs = append(segs, s[last:m[0]])
		delims = append(delims, s[m[0]:m[1]])
		last = m[1]
	}
	segs = append(segs, s[last:])
	joined := func(i, j int) string {
		var b strings.Builder
		for k := i; k <= j; k++ {
			b.WriteString(segs[k])
			if k < j {
				b.WriteString(delims[k])
			}
		}
		return strings.TrimSpace(b.String())
	}
	var out []string
	for i := 0; i < len(segs); {
		// Longest run of segments whose original text is a protected name.
		take := 1
		for j := len(segs) - 1; j > i; j-- {
			if noSplit[strings.ToLower(joined(i, j))] {
				take = j - i + 1
				break
			}
		}
		if name := joined(i, i+take-1); name != "" {
			out = append(out, name)
		}
		i += take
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
