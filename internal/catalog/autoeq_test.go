package catalog

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAutoeqSearch(t *testing.T) {
	s := &Store{}
	cases := []struct {
		q    string
		want string // имя, которое должно быть в выдаче
	}{
		{"WH-1000XM4", "Sony WH-1000XM4"},
		{"LE_WH-1000XM3", "Sony WH-1000XM3"}, // мусорный BT-префикс не мешает токенам
		{"airpods pro", "Apple AirPods Pro"},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/api/v1/eq/autoeq?q="+url.QueryEscape(c.q), nil)
		rec := httptest.NewRecorder()
		s.autoeqSearch(rec, req)
		var resp struct {
			Data []AutoeqProfile `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("q=%q: bad json: %v", c.q, err)
		}
		found := false
		for _, p := range resp.Data {
			if len(p.Gains) != 10 {
				t.Fatalf("q=%q: %q has %d bands", c.q, p.Name, len(p.Gains))
			}
			if p.Name == c.want || (len(p.Name) >= len(c.want) && p.Name[:len(c.want)] == c.want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("q=%q: %q not in %d results", c.q, c.want, len(resp.Data))
		}
	}
	// Пустой/короткий запрос — пустой ответ, не ошибка.
	rec := httptest.NewRecorder()
	s.autoeqSearch(rec, httptest.NewRequest("GET", "/api/v1/eq/autoeq?q=a", nil))
	if rec.Code != 200 {
		t.Fatalf("short q: code %d", rec.Code)
	}
}
