package catalog

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// База AutoEq (github.com/jaakkopasanen/AutoEq, MIT): 10-полосные кривые
// коррекции под ~6000 моделей наушников. Генерируется tools/autoeq-extract,
// вшита в бинарь. Клиенты ищут по имени подключённого устройства; топ
// популярных моделей продублирован в APK для оффлайна.

//go:embed data/autoeq.json
var autoeqRaw []byte

// AutoeqProfile — кривая одной модели: усиления 10 фиксированных полос
// (31…16000 Гц) и преамп, чтобы не клиппило.
type AutoeqProfile struct {
	Name   string    `json:"n"`
	Source string    `json:"s"`
	Preamp float64   `json:"p"`
	Gains  []float64 `json:"g"`
}

var (
	autoeqOnce sync.Once
	autoeqDB   []AutoeqProfile
	autoeqNorm []string // нормализованные имена, индексы совпадают с autoeqDB
)

func autoeqNormalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func autoeqLoad() {
	autoeqOnce.Do(func() {
		var doc struct {
			Profiles []AutoeqProfile `json:"profiles"`
		}
		if err := json.Unmarshal(autoeqRaw, &doc); err != nil {
			return
		}
		autoeqDB = doc.Profiles
		autoeqNorm = make([]string, len(autoeqDB))
		for i, p := range autoeqDB {
			autoeqNorm[i] = autoeqNormalize(p.Name)
		}
	})
}

// GET /api/v1/eq/autoeq?q=имя[&limit=] — поиск кривой по модели наушников.
// Все слова запроса должны входить в имя; точные/префиксные совпадения выше.
func (s *Store) autoeqSearch(w http.ResponseWriter, r *http.Request) {
	autoeqLoad()
	q := autoeqNormalize(r.URL.Query().Get("q"))
	if len(q) < 2 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": []AutoeqProfile{}})
		return
	}
	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	tokens := strings.Fields(q)
	hasDigit := func(s string) bool {
		return strings.IndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' }) >= 0
	}
	type hit struct {
		rank    int // 0 точное, 1 префикс, 2 все токены, 3 частичное
		matched int
		idx     int
	}
	var hits []hit
	for i, name := range autoeqNorm {
		matched, digitHit := 0, false
		for _, t := range tokens {
			if strings.Contains(name, t) {
				matched++
				if hasDigit(t) {
					digitHit = true
				}
			}
		}
		// BT-имена приходят с мусором («LE_WH-1000XM4»): полного совпадения
		// токенов не требуем — достаточно номера модели или двух слов.
		full := matched == len(tokens)
		if !(full || digitHit || matched >= 2) {
			continue
		}
		rank := 3
		switch {
		case name == q:
			rank = 0
		case strings.HasPrefix(name, q):
			rank = 1
		case full:
			rank = 2
		}
		hits = append(hits, hit{rank, matched, i})
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].rank != hits[b].rank {
			return hits[a].rank < hits[b].rank
		}
		return hits[a].matched > hits[b].matched
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]AutoeqProfile, 0, len(hits))
	for _, h := range hits {
		out = append(out, autoeqDB[h.idx])
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}
