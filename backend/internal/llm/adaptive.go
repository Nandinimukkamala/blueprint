package llm

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Stats counts what happened to the provider calls of one run (a context carries it, see WithStats).
// Cache hits never reach the provider, so they are not counted here.
type Stats struct {
	Retries     atomic.Int64 // provider attempts that failed and were tried again
	RateLimited atomic.Int64 // attempts answered with HTTP 429
	Timeouts    atomic.Int64 // attempts that timed out
	Throttled   atomic.Int64 // times the adaptive limit was halved
}

type statsKey struct{}

// WithStats makes calls made with the returned context report into s.
func WithStats(ctx context.Context, s *Stats) context.Context {
	return context.WithValue(ctx, statsKey{}, s)
}

func statsFrom(ctx context.Context) *Stats {
	s, _ := ctx.Value(statsKey{}).(*Stats)
	if s == nil {
		return &Stats{} // nobody is counting: a throwaway keeps the call sites simple
	}
	return s
}

// aimd limits calls in flight: +1 per full window of successes (additive increase), halved on a 429 or
// timeout (multiplicative decrease), never below 1 or above max. A server-sent wait (Retry-After) pauses
// every caller, not only the one that was refused.
type aimd struct {
	mu       sync.Mutex
	limit    float64
	max      int
	inflight int
	wake     chan struct{} // closed and replaced whenever a slot frees up or the limit rises
	pause    time.Time
	pauseBy  *byte // the caller that got the 429 sleeps for Retry-After itself; the pause is for everyone else
	lastCut  time.Time
	cooldown time.Duration // one burst of 429s counts as one decrease
}

func newAIMD(max int, cooldown time.Duration) *aimd {
	return &aimd{limit: float64(max), max: max, wake: make(chan struct{}), cooldown: cooldown}
}

func (a *aimd) acquire(ctx context.Context, me *byte, sleep func(context.Context, time.Duration) error) error {
	for {
		a.mu.Lock()
		if d := time.Until(a.pause); d > 0 && a.pauseBy != me {
			a.mu.Unlock()
			if err := sleep(ctx, d); err != nil {
				return err
			}
			a.mu.Lock()
			a.pause = time.Time{} // a test sleep may return at once: do not wait for a clock that did not move
		}
		if a.inflight < int(a.limit) {
			a.inflight++
			a.mu.Unlock()
			return nil
		}
		ch := a.wake
		a.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (a *aimd) release(ok bool) {
	a.mu.Lock()
	a.inflight--
	if ok && a.limit < float64(a.max) {
		a.limit = min(float64(a.max), a.limit+1/a.limit)
	}
	close(a.wake)
	a.wake = make(chan struct{})
	a.mu.Unlock()
}

// cut halves the limit (once per cooldown) and, if wait > 0, pauses all callers for that long.
func (a *aimd) cut(wait time.Duration, me *byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if wait > 0 {
		if t := time.Now().Add(wait); t.After(a.pause) {
			a.pause, a.pauseBy = t, me
		}
	}
	if time.Since(a.lastCut) < a.cooldown {
		return false
	}
	a.lastCut = time.Now()
	a.limit = max(1, a.limit/2)
	return true
}

func (a *aimd) current() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return int(a.limit)
}
