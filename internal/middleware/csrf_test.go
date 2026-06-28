package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func csrfReq(t *testing.T, method, host, origin, cookie, bearer string, allowed []string) int {
	t.Helper()
	h := CSRFProtect(allowed)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	r := httptest.NewRequest(method, "http://"+host+"/api/v1/admin/scan/start", nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if cookie != "" {
		r.Header.Set("Cookie", "session="+cookie)
	}
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestCSRF(t *testing.T) {
	cases := []struct {
		name                                 string
		method, host, origin, cookie, bearer string
		allowed                              []string
		want                                 int
	}{
		{"safe GET passes", "GET", "host:9000", "", "tok", "", nil, 200},
		{"same-origin POST passes with empty allowlist", "POST", "host:9000", "http://host:9000", "tok", "", nil, 200},
		{"cross-origin POST rejected", "POST", "host:9000", "http://evil.test", "tok", "", nil, 403},
		{"cross-origin allowed via allowlist", "POST", "host:9000", "http://app.example", "tok", "", []string{"http://app.example"}, 200},
		{"bearer POST exempt", "POST", "host:9000", "http://evil.test", "", "abc", nil, 200},
		{"no cookie POST exempt (login)", "POST", "host:9000", "http://evil.test", "", "", nil, 200},
		{"cookie POST without origin rejected", "POST", "host:9000", "", "tok", "", nil, 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := csrfReq(t, c.method, c.host, c.origin, c.cookie, c.bearer, c.allowed); got != c.want {
				t.Errorf("status = %d, want %d", got, c.want)
			}
		})
	}
}
