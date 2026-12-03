package core

import (
	"context"
	"sync"
	"time"
)

// RateResult is the outcome of one rate limit check.
type RateResult struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// RateLimiter is the storage-agnostic limiter interface. The in-memory
// implementation is per process; a Redis implementation can replace it with no
// caller changes (keys are already tenant-scoped by callers).
type RateLimiter interface {
	// Allow records one hit for key and reports whether it is within limit hits per window.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (RateResult, error)
	// Reset forgets a key (for example after a successful login).
	Reset(ctx context.Context, key string) error
}

type bucket struct {
	count int
	reset time.Time
}

const shardCount = 64

type memShard struct {
	mu sync.Mutex
	m  map[string]*bucket
}

// MemoryLimiter is a sharded fixed-window limiter.
type MemoryLimiter struct {
	shards [shardCount]memShard
	now    func() time.Time
	stop   chan struct{}
}

// NewMemoryLimiter creates a limiter and starts a janitor that evicts expired keys.
func NewMemoryLimiter() *MemoryLimiter {
	l := &MemoryLimiter{now: time.Now, stop: make(chan struct{})}
	for i := range l.shards {
		l.shards[i].m = map[string]*bucket{}
	}
	go l.janitor()
	return l
}

func (l *MemoryLimiter) shard(key string) *memShard {
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return &l.shards[h%shardCount]
}

// Allow implements RateLimiter.
func (l *MemoryLimiter) Allow(_ context.Context, key string, limit int, window time.Duration) (RateResult, error) {
	now := l.now()
	s := l.shard(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.m[key]
	if b == nil || !now.Before(b.reset) {
		b = &bucket{reset: now.Add(window)}
		s.m[key] = b
	}
	b.count++
	if b.count > limit {
		return RateResult{Allowed: false, RetryAfter: b.reset.Sub(now)}, nil
	}
	return RateResult{Allowed: true, Remaining: limit - b.count}, nil
}

// Reset implements RateLimiter.
func (l *MemoryLimiter) Reset(_ context.Context, key string) error {
	s := l.shard(key)
	s.mu.Lock()
	delete(s.m, key)
	s.mu.Unlock()
	return nil
}

func (l *MemoryLimiter) janitor() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-t.C:
			now := l.now()
			for i := range l.shards {
				s := &l.shards[i]
				s.mu.Lock()
				for k, b := range s.m {
					if !now.Before(b.reset) {
						delete(s.m, k)
					}
				}
				s.mu.Unlock()
			}
		}
	}
}

// Close stops the janitor.
func (l *MemoryLimiter) Close() {
	select {
	case <-l.stop:
	default:
		close(l.stop)
	}
}

var (
	limiterMu sync.RWMutex
	limiter   RateLimiter = NewMemoryLimiter()
)

// SetRateLimiter swaps the global limiter (for example a Redis implementation).
func SetRateLimiter(l RateLimiter) {
	limiterMu.Lock()
	limiter = l
	limiterMu.Unlock()
}

// Limiter returns the global limiter.
func Limiter() RateLimiter {
	limiterMu.RLock()
	defer limiterMu.RUnlock()
	return limiter
}

// rateScale multiplies every per-route and per-account budget. It is 1 unless PERF_RATE_LIMIT_MULTIPLIER is set
// in a non-production environment (see SetRateScale); the perf gate needs it because a load generator is one IP and
// a handful of accounts, so the per-user and per-IP budgets would otherwise mask real latency with 429s.
var rateScale = 1

// SetRateScale sets the budget multiplier; values below 1 and any value in a production-like environment are ignored.
func SetRateScale(prod bool, n int) {
	if prod || n < 1 {
		rateScale = 1
		return
	}
	rateScale = n
}

// CheckRate applies the global limiter and converts a denial to an AppError.
// Limiter errors fail closed (deny).
func CheckRate(ctx context.Context, key string, limit int, window time.Duration) error {
	if rateScale > 1 {
		limit *= rateScale
	}
	r, err := Limiter().Allow(ctx, key, limit, window)
	if err != nil {
		return ErrRateLimited(int(window.Seconds()))
	}
	if !r.Allowed {
		secs := int(r.RetryAfter.Seconds()) + 1
		return ErrRateLimited(secs)
	}
	return nil
}
