package catalog

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"time"
)

// isBlockedIP reports whether an IP must not be reached by server-side fetches
// (SSRF guard for the radio ICY reader). Blocks loopback, RFC1918/ULA private
// (net.IP.IsPrivate covers fc00::/7), link-local (incl. cloud metadata
// 169.254.169.254 and fe80::/10), unspecified, multicast, and CGNAT 100.64/10.
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64 { // 100.64.0.0/10
		return true
	}
	return false
}

// safeDial resolves the URL's host, picks the first PUBLIC resolved IP, and dials
// THAT pinned IP (TLS for https) — so there is no DNS-rebind window between the
// SSRF check and the connection. Returns an error if the host only resolves to
// blocked addresses.
func safeDial(ctx context.Context, u *url.URL) (net.Conn, error) {
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var ip net.IP
	for _, c := range ips {
		if !isBlockedIP(c) {
			ip = c
			break
		}
	}
	if ip == nil {
		return nil, fmt.Errorf("host %q resolves only to blocked addresses", host)
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
	if err != nil {
		return nil, err
	}
	if u.Scheme == "https" {
		tconn := tls.Client(raw, &tls.Config{ServerName: host})
		if err := tconn.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		return tconn, nil
	}
	return raw, nil
}
