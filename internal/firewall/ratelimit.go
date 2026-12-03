package firewall

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// TokenBucket implements a token bucket limiter.
type TokenBucket struct {
	mu         sync.Mutex
	capacity   float64
	tokens     float64
	refillRate float64 // tokens per second
	lastRefill time.Time
}

// NewTokenBucket creates a bucket with the given capacity refilled over window.
func NewTokenBucket(capacity int, window time.Duration) *TokenBucket {
	if capacity <= 0 {
		capacity = 1
	}
	if window <= 0 {
		window = time.Second
	}
	return &TokenBucket{
		capacity:   float64(capacity),
		tokens:     float64(capacity),
		refillRate: float64(capacity) / window.Seconds(),
		lastRefill: time.Now(),
	}
}

// Take attempts to consume n tokens.
func (tb *TokenBucket) Take(n int) bool {
	return tb.takeAt(n, time.Now())
}

func (tb *TokenBucket) takeAt(n int, now time.Time) bool {
	if n <= 0 {
		n = 1
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	if elapsed > 0 {
		tb.tokens += elapsed * tb.refillRate
		if tb.tokens > tb.capacity {
			tb.tokens = tb.capacity
		}
		tb.lastRefill = now
	}
	if tb.tokens >= float64(n) {
		tb.tokens -= float64(n)
		return true
	}
	return false
}

// Remaining returns the number of whole tokens left.
func (tb *TokenBucket) Remaining() int {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return int(tb.tokens)
}

type rateEntry struct {
	bucket   *TokenBucket
	lastUsed time.Time
}

// RateLimiter keeps a token bucket per rate-limit key.
type RateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	maxKeys int
	now     func() time.Time
}

// NewRateLimiter creates a limiter with a bounded key table.
func NewRateLimiter(maxKeys int) *RateLimiter {
	if maxKeys <= 0 {
		maxKeys = 10000
	}
	return &RateLimiter{entries: make(map[string]*rateEntry), maxKeys: maxKeys, now: time.Now}
}

// SetClock overrides the limiter clock (used by tests).
func (r *RateLimiter) SetClock(now func() time.Time) { r.now = now }

// Allow reports whether the request is allowed and how many tokens remain.
func (r *RateLimiter) Allow(rule *Rule, key string) (bool, int) {
	if rule == nil || rule.RateLimit == nil || rule.RateLimit.MaxRequests <= 0 {
		return true, 0
	}
	capacity := rule.RateLimit.MaxRequests + rule.RateLimit.BurstAllowance
	window := rule.RateLimit.Window.Duration()
	if window <= 0 {
		window = time.Second
	}
	fullKey := rule.ID + "|" + key
	now := r.now()

	r.mu.Lock()
	if len(r.entries) >= r.maxKeys {
		r.evictLocked()
	}
	entry, ok := r.entries[fullKey]
	if !ok {
		entry = &rateEntry{bucket: NewTokenBucket(capacity, window)}
		entry.bucket.lastRefill = now
		r.entries[fullKey] = entry
	}
	entry.lastUsed = now
	r.mu.Unlock()

	allowed := entry.bucket.takeAt(1, now)
	return allowed, entry.bucket.Remaining()
}

// Prune removes idle entries older than the given idle duration.
func (r *RateLimiter) Prune(idle time.Duration) {
	if idle <= 0 {
		return
	}
	cutoff := r.now().Add(-idle)
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, entry := range r.entries {
		if entry.lastUsed.Before(cutoff) {
			delete(r.entries, key)
		}
	}
}

func (r *RateLimiter) evictLocked() {
	// Evict the least recently used quarter of the table. This keeps the map
	// bounded under enumeration attacks without a priority queue.
	remove := len(r.entries) / 4
	if remove < 1 {
		remove = 1
	}
	for i := 0; i < remove; i++ {
		var oldestKey string
		var oldest time.Time
		for key, entry := range r.entries {
			if oldestKey == "" || entry.lastUsed.Before(oldest) {
				oldestKey = key
				oldest = entry.lastUsed
			}
		}
		if oldestKey == "" {
			return
		}
		delete(r.entries, oldestKey)
	}
}

// ExtractRateLimitKey builds the rate-limit key from context fields.
func ExtractRateLimitKey(ctx *InspectionContext, keyFields []string) string {
	if len(keyFields) == 0 {
		return ctx.SourceIP
	}
	parts := make([]string, 0, len(keyFields))
	for _, field := range keyFields {
		value := ctx.StringField(field)
		if value != "" {
			parts = append(parts, fmt.Sprintf("%s=%s", field, value))
		}
	}
	if len(parts) == 0 {
		return ctx.SourceIP
	}
	return strings.Join(parts, "|")
}

// BucketCount returns the number of tracked keys.
func (r *RateLimiter) BucketCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}
