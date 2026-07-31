// Package smart translates smart-playlist rule trees (SPEC §14.2) into SQL
// against the tracks table (aliased t). The disliked-track filter is always
// appended so disliked tracks never appear in smart results.
package smart

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validateUUIDs rejects non-UUID id values at build time — otherwise pgx fails
// to encode []string→uuid[] and the whole playlist errors on every open.
func validateUUIDs(vals []string) error {
	for _, v := range vals {
		if !uuidRe.MatchString(v) {
			return fmt.Errorf("invalid id %q", v)
		}
	}
	return nil
}

// Node is either a group ({match, rules}) or a condition ({field, op, value}).
type Node struct {
	Match string          `json:"match,omitempty"`
	Rules []Node          `json:"rules,omitempty"`
	Field string          `json:"field,omitempty"`
	Op    string          `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

func (n Node) isGroup() bool { return n.Field == "" && (n.Match != "" || len(n.Rules) > 0) }

// RuleSet is the top-level smart definition.
type RuleSet struct {
	Match     string `json:"match"`
	Rules     []Node `json:"rules"`
	Sort      string `json:"sort"`
	SortOrder string `json:"sort_order"`
	Limit     *int   `json:"limit"`
}

type argList struct{ args []any }

func (a *argList) add(v any) string {
	a.args = append(a.args, v)
	return fmt.Sprintf("$%d", len(a.args))
}

// Build returns a full SELECT of matching track ids (ordered), plus its args.
func Build(rs RuleSet, userID string) (string, []any, error) {
	a := &argList{}
	uid := a.add(userID) // $1

	cond, err := buildGroup(rs.Match, rs.Rules, uid, a)
	if err != nil {
		return "", nil, err
	}
	if cond == "" {
		cond = "TRUE"
	}

	// Smart playlists only draw from the music catalog — tracks in custom
	// sections (audiobooks/podcasts/clips) are excluded.
	where := fmt.Sprintf(
		"t.deleted_at IS NULL AND t.section_id IS NULL AND (%s) AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id=%s AND d.track_id=t.id)",
		cond, uid)

	order := buildSort(rs.Sort, rs.SortOrder, uid)
	sql := "SELECT t.id FROM tracks t WHERE " + where + " ORDER BY " + order
	if rs.Limit != nil && *rs.Limit > 0 {
		sql += fmt.Sprintf(" LIMIT %d", *rs.Limit)
	}
	return sql, a.args, nil
}

func buildGroup(match string, rules []Node, uid string, a *argList) (string, error) {
	joiner := " AND "
	if strings.EqualFold(match, "any") {
		joiner = " OR "
	}
	var parts []string
	for _, n := range rules {
		var (
			frag string
			err  error
		)
		if n.isGroup() {
			frag, err = buildGroup(n.Match, n.Rules, uid, a)
			if frag != "" {
				frag = "(" + frag + ")"
			}
		} else {
			frag, err = buildCondition(n, uid, a)
		}
		if err != nil {
			return "", err
		}
		if frag != "" {
			parts = append(parts, frag)
		}
	}
	return strings.Join(parts, joiner), nil
}

func buildCondition(n Node, uid string, a *argList) (string, error) {
	switch n.Field {
	case "genre":
		if n.Op != "in" {
			return "", fmt.Errorf("genre supports only 'in'")
		}
		vals, err := decodeStrings(n.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("t.genre_id IN (SELECT id FROM genres WHERE name = ANY(%s))", a.add(vals)), nil
	case "artist_id", "album_id":
		if n.Op != "in" {
			return "", fmt.Errorf("%s supports only 'in'", n.Field)
		}
		vals, err := decodeStrings(n.Value)
		if err != nil {
			return "", err
		}
		if err := validateUUIDs(vals); err != nil {
			return "", err
		}
		if n.Field == "artist_id" {
			// Match multi-artist credits too (migration 000022), consistent with
			// the artist page — not just the primary artist_id.
			p := a.add(vals)
			return fmt.Sprintf(
				"(t.artist_id = ANY(%s) OR EXISTS (SELECT 1 FROM track_artists ta WHERE ta.track_id=t.id AND ta.artist_id = ANY(%s)))",
				p, p), nil
		}
		return fmt.Sprintf("t.%s = ANY(%s)", n.Field, a.add(vals)), nil
	case "year", "bpm", "duration_seconds", "danceability":
		return numericCondition("t."+n.Field, n, a)
	case "music_key":
		// Тональность (Essentia): значение "C"/"F#" или "C minor" (тоника+лад).
		if n.Op != "in" {
			return "", fmt.Errorf("music_key supports only 'in'")
		}
		vals, err := decodeStrings(n.Value)
		if err != nil {
			return "", err
		}
		keys, scales := []string{}, []string{}
		for _, v := range vals {
			parts := strings.Fields(v)
			if len(parts) == 0 {
				continue
			}
			keys = append(keys, parts[0])
			if len(parts) > 1 {
				scales = append(scales, strings.ToLower(parts[1]))
			} else {
				scales = append(scales, "") // любой лад
			}
		}
		// Пары (key, scale); пустой scale матчит любой лад.
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM unnest(%s::text[], %s::text[]) AS mk(k, sc)
			 WHERE t.music_key = mk.k AND (mk.sc = '' OR t.music_scale = mk.sc))`,
			a.add(keys), a.add(scales)), nil
	case "added_at":
		if n.Op != "newer_than_days" {
			return "", fmt.Errorf("added_at supports only 'newer_than_days'")
		}
		d, err := decodeInt(n.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("t.created_at > now() - make_interval(days => %s)", a.add(d)), nil
	case "last_played_at":
		if n.Op != "older_than_days" {
			return "", fmt.Errorf("last_played_at supports only 'older_than_days'")
		}
		d, err := decodeInt(n.Value)
		if err != nil {
			return "", err
		}
		// COALESCE to -infinity so NEVER-played tracks count as "older than N
		// days" — a rediscovery playlist must include them, not drop them (NULL <
		// x is NULL → filtered out).
		return fmt.Sprintf(
			"COALESCE((SELECT max(started_at) FROM listening_events le WHERE le.user_id=%s AND le.track_id=t.id), '-infinity'::timestamptz) < now() - make_interval(days => %s)",
			uid, a.add(d)), nil
	case "is_favorite":
		fav, err := decodeBool(n.Value)
		if err != nil {
			return "", err
		}
		expr := fmt.Sprintf("EXISTS (SELECT 1 FROM favorites f WHERE f.user_id=%s AND f.track_id=t.id)", uid)
		if !fav {
			return "NOT " + expr, nil
		}
		return expr, nil
	case "play_count":
		d, err := decodeInt(n.Value)
		if err != nil {
			return "", err
		}
		op, ok := map[string]string{"gte": ">=", "lte": "<=", "eq": "="}[n.Op]
		if !ok {
			return "", fmt.Errorf("play_count supports gte/lte/eq")
		}
		return fmt.Sprintf(
			"(SELECT count(*) FROM listening_events le WHERE le.user_id=%s AND le.track_id=t.id) %s %s",
			uid, op, a.add(d)), nil
	default:
		return "", fmt.Errorf("unknown field %q", n.Field)
	}
}

func numericCondition(col string, n Node, a *argList) (string, error) {
	switch n.Op {
	case "between":
		pair, err := decodeIntPair(n.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s BETWEEN %s AND %s", col, a.add(pair[0]), a.add(pair[1])), nil
	case "gte", "lte", "eq":
		v, err := decodeInt(n.Value)
		if err != nil {
			return "", err
		}
		op := map[string]string{"gte": ">=", "lte": "<=", "eq": "="}[n.Op]
		return fmt.Sprintf("%s %s %s", col, op, a.add(v)), nil
	default:
		return "", fmt.Errorf("%s supports between/gte/lte/eq", col)
	}
}

func buildSort(sort, order, uid string) string {
	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	switch sort {
	case "random":
		return "random()"
	case "recently_added":
		return "t.created_at " + dir
	case "title":
		return "t.title " + dir
	case "year":
		return "t.year " + dir + " NULLS LAST"
	case "bpm":
		return "t.bpm " + dir + " NULLS LAST"
	case "danceability":
		return "t.danceability " + dir + " NULLS LAST"
	case "most_played":
		return fmt.Sprintf("(SELECT count(*) FROM listening_events le WHERE le.track_id=t.id AND le.user_id=%s) %s", uid, dir)
	default:
		return "t.title ASC"
	}
}

// ── value decoders ─────────────────────────────────────────────────

func decodeStrings(raw json.RawMessage) ([]string, error) {
	var v []string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("expected string array: %w", err)
	}
	return v, nil
}
func decodeInt(raw json.RawMessage) (int, error) {
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("expected number: %w", err)
	}
	return v, nil
}
func decodeIntPair(raw json.RawMessage) ([2]int, error) {
	var v []int
	if err := json.Unmarshal(raw, &v); err != nil || len(v) != 2 {
		return [2]int{}, fmt.Errorf("expected two-element number array")
	}
	return [2]int{v[0], v[1]}, nil
}
func decodeBool(raw json.RawMessage) (bool, error) {
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("expected boolean: %w", err)
	}
	return v, nil
}
