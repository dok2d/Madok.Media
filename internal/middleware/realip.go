package middleware

import (
	"net"
	"net/http"
	"strings"
)

// TrustedRealIP rewrites r.RemoteAddr from X-Forwarded-For / X-Real-IP ONLY when
// the direct socket peer is a configured trusted proxy. With no trusted proxy
// configured (or a request from an untrusted peer) the socket peer is kept, so a
// client can't spoof its IP via headers to evade rate limiting / lockout.
//
// This replaces chi's RealIP, which trusts the headers unconditionally.
func TrustedRealIP(trustedCIDRs []string) func(http.Handler) http.Handler {
	var nets []*net.IPNet
	for _, c := range trustedCIDRs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			if strings.Contains(c, ":") {
				c += "/128"
			} else {
				c += "/32"
			}
		}
		if _, n, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, n)
		}
	}
	trusted := func(ip net.IP) bool {
		for _, n := range nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(nets) > 0 {
				if host, port, err := net.SplitHostPort(r.RemoteAddr); err == nil {
					if peer := net.ParseIP(host); peer != nil && trusted(peer) {
						if real := realFromHeaders(r, trusted); real != "" {
							r.RemoteAddr = net.JoinHostPort(real, port)
						}
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// realFromHeaders returns the rightmost X-Forwarded-For entry that is not itself
// a trusted proxy (the real client). When every entry is trusted (a LAN client
// behind a proxy whose CIDR list covers the LAN) the leftmost entry — the one
// the proxy recorded as the connecting client — is used. X-Real-IP is consulted
// only when there is no usable X-Forwarded-For at all: proxies pass that header
// through from the client untouched, so it must never override X-Forwarded-For.
func realFromHeaders(r *http.Request, trusted func(net.IP) bool) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		leftmost := ""
		for i := len(parts) - 1; i >= 0; i-- {
			s := strings.TrimSpace(parts[i])
			ip := net.ParseIP(s)
			if ip == nil {
				continue
			}
			if !trusted(ip) {
				return s
			}
			leftmost = s
		}
		if leftmost != "" {
			return leftmost
		}
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" && net.ParseIP(xr) != nil {
		return xr
	}
	return ""
}
