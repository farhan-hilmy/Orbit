package httpx

import (
	"sync"
	"time"
)

// RateLimiter is an in-memory token bucket keyed by an arbitrary string
// (credential id, client IP…). It is per-process, which is enough for a
// single-instance deployment.
type RateLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewRateLimiter(ratePerSec float64, burst int) *RateLimiter {
	rl := &RateLimiter{rate: ratePerSec, burst: float64(burst), buckets: map[string]*bucket{}}
	go rl.gc()
	return rl
}

// Allow consumes one token for key and reports whether the call may proceed,
// and if not, how long until a token is available.
func (rl *RateLimiter) Allow(key string) (bool, time.Duration) {
	return rl.AllowN(key, 1)
}

func (rl *RateLimiter) AllowN(key string, n int) (bool, time.Duration) {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	b, ok := rl.buckets[key]
	if !ok {
		b = &bucket{tokens: rl.burst, last: now}
		rl.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * rl.rate
	if b.tokens > rl.burst {
		b.tokens = rl.burst
	}
	b.last = now
	need := float64(n)
	if need > rl.burst {
		need = rl.burst
	}
	if b.tokens >= need {
		b.tokens -= need
		return true, 0
	}
	wait := time.Duration((need - b.tokens) / rl.rate * float64(time.Second))
	return false, wait
}

func (rl *RateLimiter) gc() {
	for range time.Tick(5 * time.Minute) {
		cutoff := time.Now().Add(-10 * time.Minute)
		rl.mu.Lock()
		for k, b := range rl.buckets {
			if b.last.Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
		rl.mu.Unlock()
	}
}

// Throttle reports true at most once per interval for a key. It is used to
// avoid flooding the integration log with identical rate-limit entries.
type Throttle struct {
	mu       sync.Mutex
	interval time.Duration
	seen     map[string]time.Time
}

func NewThrottle(interval time.Duration) *Throttle {
	return &Throttle{interval: interval, seen: map[string]time.Time{}}
}

func (t *Throttle) Ok(key string) bool {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if last, ok := t.seen[key]; ok && now.Sub(last) < t.interval {
		return false
	}
	t.seen[key] = now
	if len(t.seen) > 10000 {
		for k, v := range t.seen {
			if now.Sub(v) > t.interval {
				delete(t.seen, k)
			}
		}
	}
	return true
}
