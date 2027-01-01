package writeapi

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Limiter classes.
const (
	classWrite = "write"
	classRead  = "read"
	classAuth  = "auth"
)

const (
	maxBuckets    = 100_000
	maxRetryAfter = 60
	secondsPerMin = 60.0
)

type bucket struct {
	tokens float64
	last   time.Time
}

// limiter is an in-memory token bucket per HMAC(k_rate, class ‖ id ‖ day),
// where id is an account id or a client address. Only the HMAC is held, so no
// address or account id sits in memory beside the counters, and the key
// changes every day. Limits are per instance, hence approximate across
// instances (architecture § Platform logs: rate limiting).
type limiter struct {
	keys   write.Keys
	limits Limits
	now    func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

func newLimiter(keys write.Keys, limits Limits, now func() time.Time) *limiter {
	return &limiter{keys: keys, limits: limits, now: now, buckets: map[string]*bucket{}}
}

func (l *limiter) perMin(class string) int {
	switch class {
	case classWrite:
		return l.limits.WritePerMin
	case classRead:
		return l.limits.ReadPerMin
	default:
		return l.limits.AuthPerMin
	}
}

// allow takes one token for id in class. When none is left it returns the
// whole seconds to wait. An error means the key service failed; callers
// refuse the request then (fail closed).
func (l *limiter) allow(ctx context.Context, class, id string) (ok bool, retryAfter int, err error) {
	now := l.now()
	key, err := l.keys.HMAC(ctx, write.KeyRate, write.CurrentKeyVer,
		write.JoinParts(class, id, now.UTC().Format(time.DateOnly)))
	if err != nil {
		return false, 0, fmt.Errorf("rate key: %w", err)
	}
	rate := float64(l.perMin(class)) / secondsPerMin
	capacity := math.Max(1, float64(l.limits.Burst))

	l.mu.Lock()
	defer l.mu.Unlock()
	b, found := l.buckets[key.Hex]
	if !found {
		if len(l.buckets) >= maxBuckets {
			l.sweep(now)
		}
		b = &bucket{tokens: capacity, last: now}
		l.buckets[key.Hex] = b
	}
	b.tokens = math.Min(capacity, b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0, nil
	}
	wait := int(math.Ceil((1 - b.tokens) / rate))
	return false, min(max(wait, 1), maxRetryAfter), nil
}

// sweep drops buckets idle for a minute; when the map is still full it
// starts over, which only ever grants clients fresh allowance.
func (l *limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.last) > time.Minute {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) >= maxBuckets {
		l.buckets = map[string]*bucket{}
	}
}
