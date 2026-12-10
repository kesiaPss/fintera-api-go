package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type rateEntry struct {
	count int
	reset time.Time
}

// rateLimiter is a fixed-window, per-IP counter. Expired entries are removed
// by a background janitor instead of a scan on the request path, so request
// cost stays O(1) no matter how many clients are tracked.
type rateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	limit   int
	window  time.Duration
}

// RateLimit returns a fixed-window, per-IP limiter. It is process-local, which
// is enough for the public catalog and guest creation limits; a shared store
// can replace it if the API runs multiple instances.
//
// The optional trustedProxies list must match the engine's SetTrustedProxies
// value. For a request whose TCP peer is in that list, the limiter uses the
// platform's X-Real-IP header (Railway overwrites it at the edge and
// recommends it over X-Forwarded-For) and falls back to gin's ClientIP().
// With no trusted proxies every forwarding header is ignored, so untrusted
// clients cannot spoof the rate-limit key.
//
// The cleanup goroutine lives for the process lifetime: limiters are created
// once at route-setup time, not per request.
func RateLimit(limit int, window time.Duration, trustedProxies ...string) gin.HandlerFunc {
	trusted := parseTrustedProxies(trustedProxies)
	l := &rateLimiter{
		entries: make(map[string]*rateEntry),
		limit:   limit,
		window:  window,
	}

	ticker := time.NewTicker(window)
	go func() {
		defer ticker.Stop()
		for range ticker.C {
			l.purge(time.Now())
		}
	}()

	return func(c *gin.Context) {
		count, reset := l.allow(clientIdentity(c, trusted), time.Now())

		remaining := limit - count
		if remaining < 0 {
			remaining = 0
		}
		c.Header("X-RateLimit-Limit", strconv.Itoa(limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(remaining))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))

		if count > limit {
			c.Header("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "RATE_LIMITED"})
			return
		}

		c.Next()
	}
}

// allow increments and returns the counter for ip at time now. It touches only
// the caller's entry: no map-wide work happens on the request path.
func (l *rateLimiter) allow(ip string, now time.Time) (int, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.entries[ip]
	if entry == nil || now.After(entry.reset) {
		entry = &rateEntry{reset: now.Add(l.window)}
		l.entries[ip] = entry
	}
	entry.count++
	return entry.count, entry.reset
}

// purge drops entries whose window has expired. It runs on the janitor ticker.
func (l *rateLimiter) purge(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, entry := range l.entries {
		if now.After(entry.reset) {
			delete(l.entries, key)
		}
	}
}
