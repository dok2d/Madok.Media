package smart

import (
	"encoding/json"
	"strings"
	"testing"
)

func ruleset(t *testing.T, jsonStr string) RuleSet {
	t.Helper()
	var rs RuleSet
	if err := json.Unmarshal([]byte(jsonStr), &rs); err != nil {
		t.Fatalf("parse ruleset: %v", err)
	}
	return rs
}

func TestBuildOperators(t *testing.T) {
	rs := ruleset(t, `{
		"match":"all",
		"rules":[
			{"field":"genre","op":"in","value":["Jazz","Blues"]},
			{"field":"bpm","op":"between","value":[60,100]},
			{"field":"year","op":"gte","value":1970},
			{"field":"is_favorite","op":"eq","value":true},
			{"field":"play_count","op":"gte","value":5},
			{"field":"added_at","op":"newer_than_days","value":30}
		],
		"sort":"bpm","sort_order":"desc","limit":25
	}`)
	sql, args, err := Build(rs, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	checks := []string{
		"t.genre_id IN (SELECT id FROM genres WHERE name = ANY($2))",
		"t.bpm BETWEEN $3 AND $4",
		"t.year >= $5",
		"EXISTS (SELECT 1 FROM favorites f WHERE f.user_id=$1",
		"FROM listening_events le WHERE le.user_id=$1",
		"make_interval(days => $7)",
		"NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.user_id=$1",
		"ORDER BY t.bpm DESC",
		"LIMIT 25",
	}
	for _, c := range checks {
		if !strings.Contains(sql, c) {
			t.Errorf("sql missing %q\nfull: %s", c, sql)
		}
	}
	if args[0] != "user-1" {
		t.Errorf("arg0 should be user id, got %v", args[0])
	}
	if strings.Contains(sql, " OR ") {
		t.Errorf("match=all must join with AND only: %s", sql)
	}
}

func TestBuildAnyAndNestedGroup(t *testing.T) {
	rs := ruleset(t, `{
		"match":"any",
		"rules":[
			{"field":"year","op":"eq","value":1999},
			{"match":"all","rules":[
				{"field":"bpm","op":"gte","value":120},
				{"field":"duration_seconds","op":"between","value":[180,600]}
			]}
		],
		"sort":"random"
	}`)
	sql, _, err := Build(rs, "u")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, " OR ") {
		t.Errorf("top-level any must use OR: %s", sql)
	}
	if !strings.Contains(sql, "(t.bpm >= $3 AND t.duration_seconds BETWEEN $4 AND $5)") {
		t.Errorf("nested all-group not rendered correctly: %s", sql)
	}
	if !strings.Contains(sql, "ORDER BY random()") {
		t.Errorf("random sort missing: %s", sql)
	}
}

func TestBuildRejectsUnknownField(t *testing.T) {
	rs := ruleset(t, `{"match":"all","rules":[{"field":"bogus","op":"eq","value":1}]}`)
	if _, _, err := Build(rs, "u"); err == nil {
		t.Error("expected error for unknown field")
	}
}
