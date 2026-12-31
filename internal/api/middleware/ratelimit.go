package middleware

import (
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/whatsar/whatsar/internal/httputil"
)

type rateLimiter struct {
	mu       sync.Mutex
	hits     map[string][]time.Time
	limit    int
	window   time.Duration
	lastTrim time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	if limit <= 0 {
		limit = 60
	}
	return &rateLimiter{
		hits:     make(map[string][]time.Time),
		limit:    limit,
		window:   window,
		lastTrim: time.Now(),
	}
}

func RateLimit(requestsPerMinute int) func(http.Handler) http.Handler {
	rl := newRateLimiter(requestsPerMinute, time.Minute)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := APIKeyFromContext(r.Context())
			if key == "" {
				key = clientIP(r)
			}
			if !rl.allow(key) {
				httputil.Error(w, http.StatusTooManyRequests, "RATE_LIMITED", "Terlalu banyak request, coba lagi nanti")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitIP applies an IP-based rate limit with a custom rejection handler (used for /admin/login).
func RateLimitIP(requestsPerMinute int, onLimited http.HandlerFunc) func(http.Handler) http.Handler {
	rl := newRateLimiter(requestsPerMinute, time.Minute)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !rl.allow(clientIP(r)) {
				if onLimited != nil {
					onLimited(w, r)
					return
				}
				http.Error(w, "Terlalu banyak percobaan, coba lagi dalam 1 menit.", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	// Periodically evict stale keys so the map cannot grow unbounded.
	if now.Sub(rl.lastTrim) >= rl.window {
		for k, list := range rl.hits {
			if len(list) == 0 || !list[len(list)-1].After(cutoff) {
				delete(rl.hits, k)
			}
		}
		rl.lastTrim = now
	}

	times := rl.hits[key]
	filtered := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			filtered = append(filtered, t)
		}
	}

	if len(filtered) >= rl.limit {
		rl.hits[key] = filtered
		return false
	}

	rl.hits[key] = append(filtered, now)
	return true
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}