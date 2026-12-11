package llm

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"blueprint/internal/scope"
)

func ok(text string) Step {
	return Step{Resp: Response{Text: text, Usage: Usage{InputTokens: 3, OutputTokens: 3}}}
}

func user(s string) Request {
	return Request{Messages: []Message{{Role: RoleUser, Content: s}}}
}

type sleeps struct {
	mu sync.Mutex
	d  []time.Duration
}

func (s *sleeps) fn(ctx context.Context, d time.Duration) error {
	s.mu.Lock()
	s.d = append(s.d, d)
	s.mu.Unlock()
	return ctx.Err()
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

func TestRetryHonorsRetryAfter(t *testing.T) {
	f := (&Fake{}).Script(
		Step{Err: &APIError{Status: 429, RetryAfter: 7 * time.Second, Msg: "slow down"}},
		Step{Err: &APIError{Status: 503, Msg: "unavailable"}},
		ok("hi"))
	sl := &sleeps{}
	s := NewService(Options{Provider: f, Log: quiet(), Sleep: sl.fn, Backoff: 100 * time.Millisecond, RPM: 6000})
	resp, err := s.Generate(context.Background(), user("x"))
	if err != nil || resp.Text != "hi" || f.Calls() != 3 {
		t.Fatalf("resp=%+v err=%v calls=%d", resp, err, f.Calls())
	}
	if len(sl.d) != 2 || sl.d[0] < 7*time.Second {
		t.Fatalf("first wait must honor Retry-After 7s, got %v", sl.d)
	}
	if sl.d[1] < 100*time.Millisecond || sl.d[1] > 200*time.Millisecond {
		t.Fatalf("second wait should be ~backoff*2 with jitter, got %v", sl.d[1])
	}
}

func TestRetryExhaustionAndNonRetryable(t *testing.T) {
	t.Run("exhausted after 4 tries", func(t *testing.T) {
		f := (&Fake{}).Script(Step{Err: &APIError{Status: 500}}, Step{Err: &APIError{Status: 500}}, Step{Err: &APIError{Status: 502}}, Step{Err: &APIError{Status: 500, Msg: "last"}}, ok("never"))
		s := NewService(Options{Provider: f, Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 6000})
		_, err := s.Generate(context.Background(), user("x"))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Msg != "last" || f.Calls() != 4 {
			t.Fatalf("err=%v calls=%d", err, f.Calls())
		}
	})
	t.Run("400 is not retried", func(t *testing.T) {
		f := (&Fake{}).Script(Step{Err: &APIError{Status: 400, Msg: "bad"}}, ok("never"))
		s := NewService(Options{Provider: f, Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 6000})
		if _, err := s.Generate(context.Background(), user("x")); err == nil || f.Calls() != 1 {
			t.Fatalf("err=%v calls=%d", err, f.Calls())
		}
	})
	t.Run("per-call timeout is retried", func(t *testing.T) {
		f := &Fake{Delay: time.Second}
		f.Script(Step{Err: context.DeadlineExceeded}, ok("fine"))
		s := NewService(Options{Provider: f, Log: quiet(), Sleep: (&sleeps{}).fn, RPM: 6000})
		if resp, err := s.Generate(context.Background(), user("x")); err != nil || resp.Text != "fine" {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	})
}

func TestCache(t *testing.T) {
	ms := NewMemStore()
	f := (&Fake{}).Script(ok("one"), ok("two"), ok("three"), ok("four"))
	s := NewService(Options{Provider: f, Store: ms, Log: quiet(), RPM: 6000})
	ctx := context.Background()
	req := user("same")
	req.CacheKey = "test.v1"

	r1, _ := s.Generate(ctx, req)
	r2, _ := s.Generate(ctx, req)
	if r1.Cached || !r2.Cached || r2.Text != "one" || f.Calls() != 1 {
		t.Fatalf("miss then hit expected: %+v %+v calls=%d", r1, r2, f.Calls())
	}
	other := user("different")
	other.CacheKey = "test.v1"
	if r, _ := s.Generate(ctx, other); r.Cached || r.Text != "two" {
		t.Fatalf("different prompt must miss: %+v", r)
	}
	versioned := req
	versioned.CacheKey = "test.v2"
	if r, _ := s.Generate(ctx, versioned); r.Cached || r.Text != "three" {
		t.Fatalf("different cache key must miss: %+v", r)
	}
	bypass := req
	bypass.BypassCache = true
	if r, _ := s.Generate(ctx, bypass); r.Cached || r.Text != "four" {
		t.Fatalf("bypass must call the provider: %+v", r)
	}
	if r, _ := s.Generate(ctx, req); !r.Cached || r.Text != "four" {
		t.Fatalf("bypass should refresh the cache: %+v", r)
	}
	// no CacheKey: never cached
	f.Script(ok("a"), ok("b"))
	n1, _ := s.Generate(ctx, user("nokey"))
	n2, _ := s.Generate(ctx, user("nokey"))
	if n1.Cached || n2.Cached || n1.Text == n2.Text {
		t.Fatalf("requests without CacheKey must not be cached: %+v %+v", n1, n2)
	}
}

func TestCacheRespectsAccept(t *testing.T) {
	ms := NewMemStore()
	f := (&Fake{}).Script(ok("bad"), ok("good"))
	s := NewService(Options{Provider: f, Store: ms, Log: quiet(), RPM: 6000})
	req := user("q")
	req.CacheKey = "k"
	req.Accept = func(r Response) error {
		if r.Text != "good" {
			return errors.New("nope")
		}
		return nil
	}
	if r, _ := s.Generate(context.Background(), req); r.Text != "bad" || ms.Puts != 0 {
		t.Fatalf("unacceptable response must not be cached (puts=%d)", ms.Puts)
	}
	if r, _ := s.Generate(context.Background(), req); r.Text != "good" || ms.Puts != 1 {
		t.Fatalf("got %+v puts=%d", r, ms.Puts)
	}
	if r, _ := s.Generate(context.Background(), req); !r.Cached {
		t.Fatal("acceptable response should now be cached")
	}
}

func TestBudgetAndUsage(t *testing.T) {
	ms := NewMemStore()
	f := (&Fake{}).Script(ok("1"), ok("2"), ok("3"))
	s := NewService(Options{Provider: f, Store: ms, Log: quiet(), RPM: 6000, Budget: 10})
	ctx := scope.WithProjectID(context.Background(), "p1")
	for i := 0; i < 2; i++ { // 6 tokens each: 6 < 10, then 12 >= 10
		if _, err := s.Generate(ctx, user("x")); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := s.Generate(ctx, user("x")); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("want ErrBudgetExceeded, got %v", err)
	}
	if f.Calls() != 2 {
		t.Fatalf("provider must not be called when over budget, calls=%d", f.Calls())
	}
	// another project and a project-less context are unaffected
	if _, err := s.Generate(scope.WithProjectID(context.Background(), "p2"), user("x")); err != nil {
		t.Fatalf("other project: %v", err)
	}
	if used, _ := ms.LLMTokensToday(ctx, "p1"); used != 12 {
		t.Fatalf("p1 usage %d, want 12", used)
	}
}

func TestCacheHitsAreNotCountedOrBudgeted(t *testing.T) {
	ms := NewMemStore()
	f := (&Fake{}).Script(ok("1"))
	s := NewService(Options{Provider: f, Store: ms, Log: quiet(), RPM: 6000, Budget: 5})
	ctx := scope.WithProjectID(context.Background(), "p")
	req := user("x")
	req.CacheKey = "k"
	if _, err := s.Generate(ctx, req); err != nil { // uses 6 tokens, now over budget
		t.Fatal(err)
	}
	r, err := s.Generate(ctx, req)
	if err != nil || !r.Cached {
		t.Fatalf("cache hit must still be served over budget: %+v %v", r, err)
	}
	if used, _ := ms.LLMTokensToday(ctx, "p"); used != 6 {
		t.Fatalf("cache hit changed usage: %d", used)
	}
}

func TestContextCancellation(t *testing.T) {
	t.Run("already cancelled", func(t *testing.T) {
		f := (&Fake{}).Script(ok("x"))
		s := NewService(Options{Provider: f, Log: quiet()})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := s.Generate(ctx, user("x")); !errors.Is(err, context.Canceled) || f.Calls() != 0 {
			t.Fatalf("err=%v calls=%d", err, f.Calls())
		}
	})
	t.Run("during backoff", func(t *testing.T) {
		f := (&Fake{}).Script(Step{Err: &APIError{Status: 500}}, ok("x"))
		s := NewService(Options{Provider: f, Log: quiet(), Backoff: 10 * time.Second, RPM: 6000})
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := s.Generate(ctx, user("x"))
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
			t.Fatalf("err=%v after %v", err, time.Since(start))
		}
	})
	t.Run("while waiting for the rate limiter", func(t *testing.T) {
		f := (&Fake{}).Script(ok("a"), ok("b"))
		s := NewService(Options{Provider: f, Log: quiet(), RPM: 1})
		if _, err := s.Generate(context.Background(), user("x")); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		if _, err := s.Generate(ctx, user("y")); err == nil || time.Since(start) > 2*time.Second {
			t.Fatalf("err=%v after %v", err, time.Since(start))
		}
	})
	t.Run("during the provider call", func(t *testing.T) {
		f := &Fake{Delay: 10 * time.Second}
		s := NewService(Options{Provider: f, Log: quiet(), RPM: 6000})
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := s.Generate(ctx, user("x")); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err=%v", err)
		}
		if f.Calls() != 1 {
			t.Fatalf("must not retry after the caller gave up, calls=%d", f.Calls())
		}
	})
}

func TestRateLimiterHoldsUnder50Callers(t *testing.T) {
	const callers, rpm, conc = 50, 6000, 4 // 100 calls/second
	steps := make([]Step, callers)
	for i := range steps {
		steps[i] = ok("x")
	}
	f := (&Fake{Delay: 5 * time.Millisecond}).Script(steps...)
	s := NewService(Options{Provider: f, Log: quiet(), RPM: rpm, Burst: 1, Concurrency: conc})
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Generate(context.Background(), user("x")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	if f.Calls() != callers {
		t.Fatalf("calls=%d", f.Calls())
	}
	if want := 49 * 10 * time.Millisecond * 8 / 10; elapsed < want {
		t.Fatalf("50 calls at 100/s took only %v (<%v): limiter not holding", elapsed, want)
	}
	if f.MaxInFlight() > conc {
		t.Fatalf("max in flight %d exceeds semaphore %d", f.MaxInFlight(), conc)
	}
	times := f.CallTimes()
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	for i := range times { // no 100ms window may hold more than burst + 100/s*0.1 (+slack)
		n := 0
		for _, u := range times[i:] {
			if u.Sub(times[i]) <= 100*time.Millisecond {
				n++
			}
		}
		if n > 14 {
			t.Fatalf("%d calls within 100ms starting at call %d", n, i)
		}
	}
}

func TestSecretsAreRedacted(t *testing.T) {
	const key = "AIza-super-secret-key"
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	f := (&Fake{}).Script(
		Step{Err: &APIError{Status: 500, Msg: "oops " + key}},
		Step{Err: &APIError{Status: 400, Msg: "echoed " + key}})
	s := NewService(Options{Provider: f, Log: log, Sleep: (&sleeps{}).fn, RPM: 6000, Secrets: []string{key}})
	_, err := s.Generate(context.Background(), user("x"))
	if err == nil || strings.Contains(err.Error(), key) || strings.Contains(logs.String(), key) {
		t.Fatalf("secret leaked.\nerr: %v\nlogs: %s", err, logs.String())
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 400 {
		t.Fatalf("error chain should still expose APIError: %v", err)
	}
}

func TestLogsNeverContainPrompts(t *testing.T) {
	var logs bytes.Buffer
	f := (&Fake{}).Script(ok("reply-secret-text"))
	s := NewService(Options{Provider: f, Log: slog.New(slog.NewTextHandler(&logs, nil)), RPM: 6000, Store: NewMemStore()})
	req := user("document-secret-text")
	req.CacheKey = "k"
	if _, err := s.Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if out := logs.String(); strings.Contains(out, "secret-text") || !strings.Contains(out, "cache=miss") || !strings.Contains(out, "tokens_in") {
		t.Fatalf("unexpected log line: %s", out)
	}
}
