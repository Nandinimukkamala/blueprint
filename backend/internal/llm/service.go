package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"blueprint/internal/obs"
	"blueprint/internal/scope"
)

// Options configures a Service. Zero values get safe defaults.
type Options struct {
	Provider    Provider
	Store       Store // nil disables cache, usage and budget
	Log         *slog.Logger
	RPM         int                                              // default 60
	Burst       int                                              // default 1
	Concurrency int                                              // default 8
	Timeout     time.Duration                                    // per attempt, default 60s
	MaxTries    int                                              // default 4
	Backoff     time.Duration                                    // base delay, default 500ms
	Budget      int64                                            // tokens per project per day, 0 = unlimited
	Secrets     []string                                         // redacted from returned errors and logs
	Sleep       func(ctx context.Context, d time.Duration) error // test hook
}

// Service wraps a Provider with cache, budget, rate limit, concurrency cap and retries.
// One Service must be shared by all callers so the limits are global.
type Service struct {
	o       Options
	limiter *rate.Limiter
	ctl     *aimd // adaptive cap on calls in flight, at most Options.Concurrency
}

func NewService(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.RPM <= 0 {
		o.RPM = 60
	}
	if o.Burst <= 0 {
		o.Burst = 1
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 8
	}
	if o.Timeout <= 0 {
		o.Timeout = 60 * time.Second
	}
	if o.MaxTries <= 0 {
		o.MaxTries = 4
	}
	if o.Backoff <= 0 {
		o.Backoff = 500 * time.Millisecond
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	return &Service{o: o, limiter: rate.NewLimiter(rate.Limit(float64(o.RPM)/60), o.Burst), ctl: newAIMD(o.Concurrency, time.Second)}
}

func (s *Service) Generate(ctx context.Context, req Request) (Response, error) {
	start := time.Now()
	pid := scope.ProjectID(ctx)
	ctx, span := obs.Start(ctx, "llm.call") // attrs are model, tokens and cache flag only, never prompt text
	defer span.End()
	span.Set("model", s.o.Provider.Name())
	m := obs.MetricsFrom(ctx)

	key := ""
	if s.o.Store != nil && req.CacheKey != "" {
		key = cacheKey(s.o.Provider.Name(), req)
		if !req.BypassCache {
			if resp, ok := s.cacheGet(ctx, key, req.Accept); ok {
				span.Set("cache_hit", true)
				m.LLMCall(s.o.Provider.Name(), true, 0, 0, 0)
				s.o.Log.InfoContext(ctx, "llm call", "model", s.o.Provider.Name(), "cache", "hit", "key", req.CacheKey, "ms", time.Since(start).Milliseconds())
				return resp, nil
			}
		}
	}
	if err := s.checkBudget(ctx, pid); err != nil {
		return Response{}, err
	}
	resp, err := s.callWithRetry(ctx, req)
	if err != nil {
		return Response{}, s.redact(err)
	}
	if s.o.Store != nil && pid != "" {
		if err := s.o.Store.LLMAddUsage(context.WithoutCancel(ctx), pid, resp.Usage.InputTokens, resp.Usage.OutputTokens); err != nil {
			s.o.Log.Warn("recording llm usage failed", "err", s.redact(err))
		}
	}
	if key != "" && (req.Accept == nil || req.Accept(resp) == nil) {
		if b, err := json.Marshal(resp); err == nil {
			if err := s.o.Store.LLMCachePut(context.WithoutCancel(ctx), key, b); err != nil {
				s.o.Log.Warn("writing llm cache failed", "err", s.redact(err))
			}
		}
	}
	span.Set("cache_hit", false)
	span.Set("tokens_in", resp.Usage.InputTokens)
	span.Set("tokens_out", resp.Usage.OutputTokens)
	m.LLMCall(s.o.Provider.Name(), false, resp.Usage.InputTokens, resp.Usage.OutputTokens, time.Since(start))
	s.o.Log.InfoContext(ctx, "llm call", "model", s.o.Provider.Name(), "cache", "miss", "key", req.CacheKey,
		"tokens_in", resp.Usage.InputTokens, "tokens_out", resp.Usage.OutputTokens, "ms", time.Since(start).Milliseconds())
	return resp, nil
}

func (s *Service) cacheGet(ctx context.Context, key string, accept func(Response) error) (Response, bool) {
	b, ok, err := s.o.Store.LLMCacheGet(ctx, key)
	if err != nil || !ok {
		if err != nil {
			s.o.Log.Warn("reading llm cache failed", "err", s.redact(err))
		}
		return Response{}, false
	}
	var resp Response
	if json.Unmarshal(b, &resp) != nil || (accept != nil && accept(resp) != nil) {
		return Response{}, false // corrupt or no longer acceptable: treat as a miss
	}
	resp.Cached = true
	return resp, true
}

func (s *Service) checkBudget(ctx context.Context, pid string) error {
	if s.o.Store == nil || s.o.Budget <= 0 || pid == "" {
		return nil
	}
	used, err := s.o.Store.LLMTokensToday(ctx, pid)
	if err != nil {
		// shortcut: fail open; the budget is cost control, not security. Make it fail closed if it becomes a hard quota.
		s.o.Log.Warn("reading llm usage failed, allowing call", "err", s.redact(err))
		return nil
	}
	if used >= s.o.Budget {
		return ErrBudgetExceeded
	}
	return nil
}

func (s *Service) callWithRetry(ctx context.Context, req Request) (Response, error) {
	me := new(byte)
	for try := 1; ; try++ {
		if err := s.limiter.Wait(ctx); err != nil {
			return Response{}, err
		}
		if err := s.ctl.acquire(ctx, me, s.o.Sleep); err != nil {
			return Response{}, err
		}
		cctx, cancel := context.WithTimeout(ctx, s.o.Timeout)
		resp, err := s.o.Provider.Call(cctx, req)
		cancel()
		s.ctl.release(err == nil)
		if err == nil {
			return resp, nil
		}
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		st := statsFrom(ctx)
		var ae *APIError
		limited := errors.As(err, &ae) && ae.Status == 429
		timedOut := ae == nil && retryable(err) // a deadline or network timeout, not an HTTP error
		if limited {
			st.RateLimited.Add(1)
		}
		if timedOut {
			st.Timeouts.Add(1)
		}
		if limited || timedOut {
			var wait time.Duration
			if ae != nil {
				wait = ae.RetryAfter
			}
			if s.ctl.cut(wait, me) {
				st.Throttled.Add(1)
			}
		}
		if !retryable(err) || try >= s.o.MaxTries {
			return Response{}, fmt.Errorf("llm call failed after %d attempt(s): %w", try, err)
		}
		st.Retries.Add(1)
		obs.MetricsFrom(ctx).LLMRetry(limited)
		wait := s.delay(try, err)
		s.o.Log.WarnContext(ctx, "llm call failed, retrying", "model", s.o.Provider.Name(), "attempt", try, "wait_ms", wait.Milliseconds(), "err", s.redact(err))
		if err := s.o.Sleep(ctx, wait); err != nil {
			return Response{}, err
		}
	}
}

// delay is exponential backoff with jitter, but never shorter than the server's Retry-After.
func (s *Service) delay(try int, err error) time.Duration {
	d := s.o.Backoff << (try - 1)
	d = d/2 + time.Duration(rand.Int64N(int64(d/2)+1)) // jitter in [d/2, d]
	var ae *APIError
	if errors.As(err, &ae) && ae.RetryAfter > d {
		d = ae.RetryAfter
	}
	return d
}

func retryable(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status == 0 || ae.Status == 429 || ae.Status >= 500
	}
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type redactedErr struct {
	msg   string
	inner error
}

func (e *redactedErr) Error() string { return e.msg }
func (e *redactedErr) Unwrap() error { return e.inner }

// redact removes configured secrets from an error's text while keeping its chain for errors.Is/As.
func (s *Service) redact(err error) error {
	msg := err.Error()
	out := msg
	for _, sec := range s.o.Secrets {
		if sec != "" {
			out = strings.ReplaceAll(out, sec, "[REDACTED]")
		}
	}
	if out == msg {
		return err
	}
	return &redactedErr{out, err}
}

// cacheKey = sha256(provider+model, system, messages, tools, schema, params, CacheKey).
func cacheKey(provider string, r Request) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	_ = enc.Encode([]any{provider, r.System, r.Messages, r.Tools, r.JSONSchema, r.MaxTokens, r.Temperature, r.CacheKey})
	return hex.EncodeToString(h.Sum(nil))
}

// Limit is the current adaptive cap on calls in flight (for diagnostics and tests).
func (s *Service) Limit() int { return s.ctl.current() }
