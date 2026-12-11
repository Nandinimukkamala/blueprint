package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Step is one scripted fake reply: either a Response or an Err.
type Step struct {
	Resp Response
	Err  error
}

// Fake is a deterministic Provider for tests. Scripted steps are consumed first,
// in order; after that replies come from fixtures at
// <Dir>/<CacheKey>/<PromptHash(req)>.json containing a Response as JSON.
type Fake struct {
	Dir   string        // fixtures root, e.g. testdata/llm
	Delay time.Duration // simulated latency per call

	mu        sync.Mutex
	script    []Step
	calls     int
	inFlight  int
	maxFlight int
	times     []time.Time
	reqs      []Request
}

func (f *Fake) Name() string { return "fake" }

// Script appends scripted replies (e.g. failures to test retries, tool calls to test agent loops).
func (f *Fake) Script(steps ...Step) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append(f.script, steps...)
	return f
}

func (f *Fake) Calls() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

// MaxInFlight is the highest number of simultaneous Call invocations seen.
func (f *Fake) MaxInFlight() int { f.mu.Lock(); defer f.mu.Unlock(); return f.maxFlight }

// Requests returns every request received, in order.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.reqs...)
}

// CallTimes returns the start time of each call.
func (f *Fake) CallTimes() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Time(nil), f.times...)
}

func (f *Fake) Call(ctx context.Context, req Request) (Response, error) {
	f.mu.Lock()
	f.calls++
	f.times = append(f.times, time.Now())
	f.reqs = append(f.reqs, req)
	f.inFlight++
	f.maxFlight = max(f.maxFlight, f.inFlight)
	var step *Step
	if len(f.script) > 0 {
		step, f.script = &f.script[0], f.script[1:]
	}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.inFlight--; f.mu.Unlock() }()

	if f.Delay > 0 {
		select {
		case <-time.After(f.Delay):
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}
	if step != nil {
		return step.Resp, step.Err
	}
	return f.fixture(req)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// FixturePath is where the fake looks for req's reply.
func (f *Fake) FixturePath(req Request) string {
	ns := unsafeName.ReplaceAllString(req.CacheKey, "_")
	if ns == "" {
		ns = "_nokey"
	}
	if ns[0] == '.' { // never "." or ".."
		ns = "_" + ns
	}
	return filepath.Join(f.Dir, ns, PromptHash(req)+".json")
}

func (f *Fake) fixture(req Request) (Response, error) {
	path := f.FixturePath(req)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Response{}, fmt.Errorf("fake llm: no fixture for cache key %q and prompt hash %s: create %s containing {\"text\": \"...\"}",
			req.CacheKey, PromptHash(req), path)
	}
	if err != nil {
		return Response{}, fmt.Errorf("fake llm: reading fixture: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(b, &resp); err != nil {
		return Response{}, fmt.Errorf("fake llm: fixture %s is not valid: %w", path, err)
	}
	if resp.Usage == (Usage{}) { // rough estimate so budget tests behave sensibly
		resp.Usage = Usage{InputTokens: int64(len(req.System)+totalLen(req.Messages)) / 4, OutputTokens: int64(len(resp.Text)) / 4}
	}
	return resp, nil
}

func totalLen(ms []Message) int {
	n := 0
	for _, m := range ms {
		n += len(m.Content)
	}
	return n
}

// PromptHash identifies a prompt (system + messages) for fixture lookup.
func PromptHash(req Request) string {
	h := sha256.New()
	_ = json.NewEncoder(h).Encode([]any{req.System, req.Messages})
	return hex.EncodeToString(h.Sum(nil))[:16]
}
