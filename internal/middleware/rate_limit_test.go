package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func limitedRouter(t *testing.T, limit int, window time.Duration, trustedProxies ...string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(trustedProxies))
	router.GET("/limited", RateLimit(limit, window, trustedProxies...), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	return router
}

func requestFrom(router *gin.Engine, remoteAddr string, forwardedFor string) *httptest.ResponseRecorder {
	return requestFromHeaders(router, remoteAddr, forwardedFor, "")
}

func requestFromHeaders(router *gin.Engine, remoteAddr, forwardedFor, realIP string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRateLimit_SpoofedForwardedHeaderFromUntrustedPeer(t *testing.T) {
	// No trusted proxies: the TCP peer is the identity, so rotating
	// X-Forwarded-For must not reset the counter.
	router := limitedRouter(t, 2, time.Minute)

	for i := 1; i <= 2; i++ {
		w := requestFrom(router, "203.0.113.9:5555", fmt.Sprintf("10.0.0.%d", i))
		require.Equal(t, http.StatusOK, w.Code, "request %d", i)
	}
	w := requestFrom(router, "203.0.113.9:5555", "10.0.0.99")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
}

func TestRateLimit_SpoofedRealIPFromUntrustedPeer(t *testing.T) {
	// Same rule for X-Real-IP: an untrusted peer cannot choose its bucket.
	router := limitedRouter(t, 1, time.Minute)

	assert.Equal(t, http.StatusOK, requestFromHeaders(router, "203.0.113.9:5555", "", "10.0.0.1").Code)
	assert.Equal(t, http.StatusTooManyRequests, requestFromHeaders(router, "203.0.113.9:5555", "", "10.0.0.2").Code)
}

func TestRateLimit_TrustedProxyUsesForwardedIdentity(t *testing.T) {
	// With no X-Real-IP the limiter falls back to gin's X-Forwarded-For
	// handling, so each forwarded client keeps its own bucket.
	router := limitedRouter(t, 1, time.Minute, "192.0.2.0/24")

	assert.Equal(t, http.StatusOK, requestFrom(router, "192.0.2.10:4444", "203.0.113.1").Code)
	// Same forwarded client is limited...
	assert.Equal(t, http.StatusTooManyRequests, requestFrom(router, "192.0.2.10:4444", "203.0.113.1").Code)
	// ...but a different forwarded client through the same proxy is not.
	assert.Equal(t, http.StatusOK, requestFrom(router, "192.0.2.10:4444", "203.0.113.2").Code)
}

func TestRateLimit_TrustedProxyPrefersRealIP(t *testing.T) {
	// Railway overwrites X-Real-IP at the edge and recommends it over
	// X-Forwarded-For; the limiter must key on it even when XFF disagrees.
	router := limitedRouter(t, 1, time.Minute, "192.0.2.0/24")

	assert.Equal(t, http.StatusOK, requestFromHeaders(router, "192.0.2.10:4444", "198.51.100.1", "203.0.113.7").Code)
	// Same X-Real-IP with a rotated XFF is still the same client.
	assert.Equal(t, http.StatusTooManyRequests, requestFromHeaders(router, "192.0.2.10:4444", "198.51.100.99", "203.0.113.7").Code)
	// A different X-Real-IP is a different bucket.
	assert.Equal(t, http.StatusOK, requestFromHeaders(router, "192.0.2.10:4444", "198.51.100.1", "203.0.113.8").Code)
}

func TestRateLimit_TrustedProxyInvalidRealIPFallsBack(t *testing.T) {
	// An unparsable X-Real-IP must not become the key; gin's XFF resolution
	// takes over so both requests share the forwarded client's bucket.
	router := limitedRouter(t, 2, time.Minute, "192.0.2.0/24")

	assert.Equal(t, http.StatusOK, requestFromHeaders(router, "192.0.2.10:4444", "203.0.113.5", "not-an-ip").Code)
	assert.Equal(t, http.StatusOK, requestFromHeaders(router, "192.0.2.10:4444", "203.0.113.5", "").Code)
	assert.Equal(t, http.StatusTooManyRequests, requestFromHeaders(router, "192.0.2.10:4444", "203.0.113.5", "").Code)
}

func TestRateLimit_WindowReset(t *testing.T) {
	l := &rateLimiter{entries: make(map[string]*rateEntry), limit: 1, window: time.Hour}

	count, _ := l.allow("10.0.0.1", time.Now())
	assert.Equal(t, 1, count)
	count, _ = l.allow("10.0.0.1", time.Now())
	assert.Equal(t, 2, count)

	// After the window the counter restarts.
	count, _ = l.allow("10.0.0.1", time.Now().Add(time.Hour+time.Second))
	assert.Equal(t, 1, count)
}

func TestRateLimit_SweepRunsOffTheRequestPath(t *testing.T) {
	l := &rateLimiter{entries: make(map[string]*rateEntry), limit: 100, window: time.Minute}
	now := time.Now()

	// Seed more than the old request-path threshold with expired entries.
	for i := 0; i < 12000; i++ {
		l.entries[fmt.Sprintf("10.%d.%d.%d", i/65536%256, i/256%256, i%256)] =
			&rateEntry{count: 1, reset: now.Add(-time.Minute)}
	}
	keep := &rateEntry{count: 3, reset: now.Add(time.Minute)}
	l.entries["live-client"] = keep

	// The request path touches only its own entry.
	count, _ := l.allow("new-client", now)
	assert.Equal(t, 1, count)
	require.Len(t, l.entries, 12002)
	assert.Same(t, keep, l.entries["live-client"])

	// The janitor does the sweep.
	l.purge(now)
	assert.Contains(t, l.entries, "new-client")
	assert.Contains(t, l.entries, "live-client")
	assert.Len(t, l.entries, 2)
}

func TestParseForwardedIP(t *testing.T) {
	cases := []struct {
		value string
		want  string
		ok    bool
	}{
		{"203.0.113.7", "203.0.113.7", true},
		{" 203.0.113.7 ", "203.0.113.7", true},
		{"2001:db8::1", "2001:db8::1", true},
		{"203.0.113.7, 10.0.0.1", "203.0.113.7", true},
		{"203.0.113.7:1234", "203.0.113.7", true},
		{"[2001:db8::1]:443", "2001:db8::1", true},
		{"", "", false},
		{"not-an-ip", "", false},
	}
	for _, tc := range cases {
		got, ok := parseForwardedIP(tc.value)
		assert.Equal(t, tc.ok, ok, "ok for %q", tc.value)
		assert.Equal(t, tc.want, got, "value for %q", tc.value)
	}
}

func TestIsTrustedPeer(t *testing.T) {
	trusted := parseTrustedProxies([]string{"192.0.2.0/24", "::/0", "198.51.100.7"})
	assert.True(t, isTrustedPeer(netip.MustParseAddr("192.0.2.10"), trusted))
	assert.True(t, isTrustedPeer(netip.MustParseAddr("198.51.100.7"), trusted))
	assert.True(t, isTrustedPeer(netip.MustParseAddr("2001:db8::1"), trusted))
	assert.False(t, isTrustedPeer(netip.MustParseAddr("203.0.113.9"), trusted))
	// An IPv4-mapped IPv6 peer matches an IPv4 prefix.
	assert.True(t, isTrustedPeer(netip.MustParseAddr("::ffff:192.0.2.10"), trusted))
}
