package ratelimit

import (
	"sync"
	"time"

	"petition/internal/domain"
)

// Limiter is a sliding-window in-memory rate limiter keyed by string (IP or email).
// It is safe for concurrent use.
type Limiter struct {
	mu      sync.Mutex
	clock   domain.Clock
	window  time.Duration
	limit   int
	entries map[string][]time.Time
}

// New creates a Limiter that allows at most limit events per window for any key.
func New(clock domain.Clock, window time.Duration, limit int) *Limiter {
	return &Limiter{
		clock:   clock,
		window:  window,
		limit:   limit,
		entries: make(map[string][]time.Time),
	}
}

// Allow records the request for key and returns true if it is within the limit.
// Returns false (throttled) once limit requests have been seen within the sliding window.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock.Now()
	cutoff := now.Add(-l.window)

	times := l.entries[key]
	// Evict entries outside the window.
	j := 0
	for _, t := range times {
		if t.After(cutoff) {
			times[j] = t
			j++
		}
	}
	times = times[:j]

	if len(times) >= l.limit {
		l.entries[key] = times
		return false
	}

	l.entries[key] = append(times, now)
	return true
}
