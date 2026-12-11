package llm

import (
	"context"
	"testing"
	"time"
)

func TestStatsCountRetriesRateLimitsAndTimeouts(t *testing.T) {
	f := (&Fake{}).Script(Step{Err: &APIError{Status: 429, RetryAfter: 2 * time.Second}}, Step{Err: context.DeadlineExceeded}, Step{Err: &APIError{Status: 503}}, ok("fine"))
	s := NewService(Options{Provider: f, Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 6000})
	var st Stats
	if _, err := s.Generate(WithStats(context.Background(), &st), user("q")); err != nil {
		t.Fatal(err)
	}
	if st.Retries.Load() != 3 || st.RateLimited.Load() != 1 || st.Timeouts.Load() != 1 {
		t.Fatalf("retries=%d 429s=%d timeouts=%d, want 3, 1, 1", st.Retries.Load(), st.RateLimited.Load(), st.Timeouts.Load())
	}
}

func TestBurstOf429sHalvesTheLimitThenItRecoversOnSuccess(t *testing.T) {
	steps := []Step{{Err: &APIError{Status: 429}}, {Err: &APIError{Status: 429}}, {Err: &APIError{Status: 429}}}
	for i := 0; i < 40; i++ {
		steps = append(steps, ok("fine"))
	}
	s := NewService(Options{Provider: (&Fake{}).Script(steps...), Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 600000, Burst: 100, Concurrency: 8})
	s.ctl.cooldown = 0 // every 429 of the scripted burst counts, so the test does not depend on the clock
	var st Stats
	ctx := WithStats(context.Background(), &st)
	if s.Limit() != 8 {
		t.Fatalf("starts at the cap, got %d", s.Limit())
	}
	if _, err := s.Generate(ctx, user("burst")); err != nil {
		t.Fatal(err)
	}
	// 8 -> 4 -> 2 -> 1 on the three 429s, then the call that finally succeeds adds one
	if got := s.Limit(); got != 2 || st.Throttled.Load() != 3 {
		t.Fatalf("after 3 x 429 the limit should have gone 8->4->2->1 and then 2, got %d (throttled %d)", got, st.Throttled.Load())
	}
	for i := 0; i < 39; i++ {
		if _, err := s.Generate(ctx, user("calm")); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Limit(); got != 8 {
		t.Fatalf("39 more successes (2+3+...+7 = 27 needed) should bring the limit back to the cap, got %d", got)
	}
}

func TestLimitNeverDropsBelowOneAndNeverExceedsTheCap(t *testing.T) {
	a := newAIMD(2, 0)
	for i := 0; i < 10; i++ {
		a.cut(0, nil)
	}
	if a.current() != 1 {
		t.Fatalf("floor is 1, got %d", a.current())
	}
	for i := 0; i < 100; i++ {
		if err := a.acquire(context.Background(), nil, sleep); err != nil {
			t.Fatal(err)
		}
		a.release(true)
	}
	if a.current() != 2 {
		t.Fatalf("cap is 2, got %d", a.current())
	}
}

func TestRetryAfterPausesEveryCaller(t *testing.T) {
	a := newAIMD(4, 0)
	refused, other := new(byte), new(byte)
	a.cut(1500*time.Millisecond, refused)
	var slept time.Duration
	err := a.acquire(context.Background(), other, func(_ context.Context, d time.Duration) error { slept = d; return nil })
	if err != nil || slept < time.Second {
		t.Fatalf("a caller that did not get the 429 must still wait out the server's Retry-After, slept %v err %v", slept, err)
	}
	slept = 0
	_ = a.acquire(context.Background(), refused, func(_ context.Context, d time.Duration) error { slept = d; return nil })
	if slept != 0 {
		t.Fatalf("the refused caller already slept for Retry-After in its retry delay, slept again %v", slept)
	}
}
