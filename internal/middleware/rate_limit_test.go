package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func limitedRouter(limit int, window time.Duration, trustedProxies []string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(&testing.T{}, router.SetTrustedProxies(trustedProxies))
	router.GET("/limited", RateLimit(limit, window), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	return router
}

func requestFrom(router *gin.Engine, remoteAddr string, forwardedFor string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRateLimit_SpoofedForwardedHeaderFromUntrustedPeer(t *testing.T) {
	// No trusted proxies: the TCP peer is the identity, so rotating
	// X-Forwarded-For must not reset the counter.
	router := limitedRouter(2, time.Minute, nil)

	for i := 1; i <= 2; i++ {
		w := requestFrom(router, "203.0.113.9:5555", fmt.Sprintf("10.0.0.%d", i))
		require.Equal(t, http.StatusOK, w.Code, "request %d", i)
	}
	w := requestFrom(router, "203.0.113.9:5555", "10.0.0.99")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
}

func TestRateLimit_TrustedProxyUsesForwardedIdentity(t *testing.T) {
	// The proxy is trusted, so each forwarded client keeps its own bucket.
	router := limitedRouter(1, time.Minute, []string{"192.0.2.0/24"})

	assert.Equal(t, http.StatusOK, requestFrom(router, "192.0.2.10:4444", "203.0.113.1").Code)
	// Same forwarded client is limited...
	assert.Equal(t, http.StatusTooManyRequests, requestFrom(router, "192.0.2.10:4444", "203.0.113.1").Code)
	// ...but a different forwarded client through the same proxy is not.
	assert.Equal(t, http.StatusOK, requestFrom(router, "192.0.2.10:4444", "203.0.113.2").Code)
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
