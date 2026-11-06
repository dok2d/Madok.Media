package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// remoteAddrSeen runs TrustedRealIP with the given trusted CIDRs and returns
// the RemoteAddr the next handler observes.
func remoteAddrSeen(t *testing.T, trusted []string, peer string, headers map[string]string) string {
	t.Helper()
	var seen string
	h := TrustedRealIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.RemoteAddr
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = peer
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return seen
}

func TestTrustedRealIP(t *testing.T) {
	proxyNets := []string{"10.0.0.0/8"}

	// An untrusted peer never gets to pick its own IP via headers.
	if got := remoteAddrSeen(t, proxyNets, "192.168.1.50:5000", map[string]string{
		"X-Forwarded-For": "203.0.113.7", "X-Real-IP": "203.0.113.8",
	}); got != "192.168.1.50:5000" {
		t.Fatalf("untrusted peer: RemoteAddr = %q, want the socket peer", got)
	}

	// Behind a trusted proxy the forwarded client is used.
	if got := remoteAddrSeen(t, proxyNets, "10.89.5.2:4000", map[string]string{
		"X-Forwarded-For": "192.168.1.50",
	}); got != "192.168.1.50:4000" {
		t.Fatalf("proxied client: RemoteAddr = %q, want 192.168.1.50:4000", got)
	}

	// X-Real-IP must never override X-Forwarded-For: proxies pass it through
	// from the client untouched.
	if got := remoteAddrSeen(t, proxyNets, "10.89.5.2:4000", map[string]string{
		"X-Forwarded-For": "192.168.1.50", "X-Real-IP": "203.0.113.9",
	}); got != "192.168.1.50:4000" {
		t.Fatalf("X-Real-IP beside X-Forwarded-For: RemoteAddr = %q, want 192.168.1.50:4000", got)
	}

	// When every forwarded entry is itself "trusted" (a CIDR list that covers the
	// LAN), the leftmost entry — the client the proxy saw — wins instead of
	// falling through to X-Real-IP or the proxy's own address.
	lanTrusted := []string{"10.0.0.0/8", "192.168.0.0/16"}
	if got := remoteAddrSeen(t, lanTrusted, "10.89.5.2:4000", map[string]string{
		"X-Forwarded-For": "192.168.1.50", "X-Real-IP": "203.0.113.9",
	}); got != "192.168.1.50:4000" {
		t.Fatalf("all-trusted chain: RemoteAddr = %q, want 192.168.1.50:4000", got)
	}

	// Chain through two proxies: rightmost untrusted entry is the client.
	if got := remoteAddrSeen(t, proxyNets, "10.89.5.2:4000", map[string]string{
		"X-Forwarded-For": "198.51.100.4, 10.0.0.9",
	}); got != "198.51.100.4:4000" {
		t.Fatalf("two-proxy chain: RemoteAddr = %q, want 198.51.100.4:4000", got)
	}

	// No X-Forwarded-For at all → X-Real-IP is the only source left.
	if got := remoteAddrSeen(t, proxyNets, "10.89.5.2:4000", map[string]string{
		"X-Real-IP": "192.168.1.77",
	}); got != "192.168.1.77:4000" {
		t.Fatalf("X-Real-IP only: RemoteAddr = %q, want 192.168.1.77:4000", got)
	}
}
