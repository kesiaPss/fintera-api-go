package middleware

import (
	"net"
	"net/netip"
	"strings"

	"github.com/gin-gonic/gin"
)

// parseTrustedProxies parses the configured proxy list into prefixes. Entries
// may be CIDRs or bare addresses; blank and invalid entries are ignored (the
// engine's SetTrustedProxies already reports invalid configuration at startup).
func parseTrustedProxies(entries []string) []netip.Prefix {
	var prefixes []netip.Prefix
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return prefixes
}

// clientIdentity resolves the address a request is rate-limited against.
//
// When the immediate peer is a trusted proxy, the platform's X-Real-IP header
// wins: Railway's public edge overwrites it with the client address on every
// forwarded request and recommends it over parsing X-Forwarded-For. Otherwise
// the identity falls back to gin's ClientIP(), which parses X-Forwarded-For
// for trusted peers and returns the socket peer for everyone else. With no
// trusted proxies every forwarding header is ignored, so it cannot be spoofed.
func clientIdentity(c *gin.Context, trusted []netip.Prefix) string {
	if peer := peerAddr(c.Request.RemoteAddr); peer.IsValid() && isTrustedPeer(peer, trusted) {
		if addr, ok := parseForwardedIP(c.GetHeader("X-Real-IP")); ok {
			return addr
		}
	}
	return c.ClientIP()
}

// peerAddr extracts the address of the TCP peer from RemoteAddr.
func peerAddr(remoteAddr string) netip.Addr {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr
}

// isTrustedPeer reports whether addr is inside one of the trusted prefixes.
// IPv4-mapped IPv6 peers match both IPv4 and IPv6 prefixes.
func isTrustedPeer(addr netip.Addr, trusted []netip.Prefix) bool {
	candidates := []netip.Addr{addr}
	if addr.Is4In6() {
		candidates = append(candidates, addr.Unmap())
	}
	for _, prefix := range trusted {
		for _, candidate := range candidates {
			if prefix.Contains(candidate) {
				return true
			}
		}
	}
	return false
}

// parseForwardedIP validates a single forwarded client address. A comma list is
// tolerated (the first value is used) and a "host:port" form is accepted; an
// unparsable value is rejected so the caller falls back to the next source.
func parseForwardedIP(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	if i := strings.IndexByte(value, ','); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.String(), true
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		if addr, err := netip.ParseAddr(host); err == nil {
			return addr.String(), true
		}
	}
	return "", false
}
