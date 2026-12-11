//go:build integration

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

func startWorker(t *testing.T, st *store.Store, h map[string]Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := &Worker{Store: st, Handlers: h, Concurrency: 2, PollInterval: 20 * time.Millisecond,
		BackoffBase: 10 * time.Millisecond, Lease: time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func waitStatus(t *testing.T, st *store.Store, id, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, status, err := st.EventsAfter(context.Background(), id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if status == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s never reached %q", id, want)
}

func types(t *testing.T, st *store.Store, id string) []string {
	evs, _, err := st.EventsAfter(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestWorker(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	var flaky, always, panics atomic.Int32
	startWorker(t, st, map[string]Handler{
		"ok": func(ctx context.Context, j store.Job, emit Emit) error {
			emit(ctx, "progress", map[string]int{"pct": 50})
			return nil
		},
		"flaky": func(ctx context.Context, j store.Job, emit Emit) error {
			if flaky.Add(1) < 2 {
				return errors.New("boom")
			}
			return nil
		},
		"always": func(ctx context.Context, j store.Job, emit Emit) error { always.Add(1); return errors.New("nope") },
		"panic":  func(ctx context.Context, j store.Job, emit Emit) error { panics.Add(1); panic("kaboom") },
	})
	ctx := context.Background()

	t.Run("success emits events in order", func(t *testing.T) {
		id, _ := st.Enqueue(ctx, "", "ok", map[string]any{}, 3)
		waitStatus(t, st, id, "done")
		if got := types(t, st, id); !equal(got, []string{"log", "progress", "done"}) {
			t.Fatalf("events %v", got)
		}
	})
	t.Run("transient failure is retried then succeeds", func(t *testing.T) {
		id, _ := st.Enqueue(ctx, "", "flaky", map[string]any{}, 3)
		waitStatus(t, st, id, "done")
		if got := types(t, st, id); !equal(got, []string{"log", "error", "log", "done"}) {
			t.Fatalf("events %v", got)
		}
	})
	t.Run("permanent failure is retried max_attempts then failed", func(t *testing.T) {
		id, _ := st.Enqueue(ctx, "", "always", map[string]any{}, 3)
		waitStatus(t, st, id, "dead")
		if always.Load() != 3 {
			t.Fatalf("ran %d times, want 3", always.Load())
		}
	})
	t.Run("panic is contained and retried", func(t *testing.T) {
		id, _ := st.Enqueue(ctx, "", "panic", map[string]any{}, 2)
		waitStatus(t, st, id, "dead")
		if panics.Load() != 2 {
			t.Fatalf("ran %d times, want 2", panics.Load())
		}
	})
	t.Run("unknown kind fails", func(t *testing.T) {
		id, _ := st.Enqueue(ctx, "", "nope", map[string]any{}, 1)
		waitStatus(t, st, id, "dead")
	})
}

func TestClaimRecoversAbandonedJob(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	id, _ := st.Enqueue(ctx, "", "ok", map[string]any{}, 3)
	j, err := st.Claim(ctx, time.Minute)
	if err != nil || j.ID != id {
		t.Fatalf("claim: %v", err)
	}
	if _, err := st.Claim(ctx, time.Minute); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("running job claimed twice: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	j2, err := st.Claim(ctx, 10*time.Millisecond) // lease expired: worker "crashed"
	if err != nil || j2.ID != id || j2.Attempts != 2 {
		t.Fatalf("not recovered: %+v %v", j2, err)
	}
}

func TestHeartbeatKeepsALongJobFromBeingRunTwice(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	var runs atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	w := &Worker{Store: st, Concurrency: 3, PollInterval: 10 * time.Millisecond, BackoffBase: 10 * time.Millisecond,
		Lease: 150 * time.Millisecond, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]Handler{"slow": func(ctx context.Context, j store.Job, emit Emit) error {
			runs.Add(1)
			time.Sleep(700 * time.Millisecond) // several leases long
			return nil
		}}}
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	id, _ := st.Enqueue(context.Background(), "", "slow", map[string]any{}, 3)
	waitStatus(t, st, id, "done")
	if runs.Load() != 1 {
		t.Fatalf("handler ran %d times; a live job must not be reclaimed", runs.Load())
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	var runs atomic.Int32
	startWorker(t, st, map[string]Handler{"doomed": func(ctx context.Context, j store.Job, emit Emit) error {
		runs.Add(1)
		return Permanent(errors.New("cannot work"))
	}})
	id, _ := st.Enqueue(context.Background(), "", "doomed", map[string]any{}, 5)
	waitStatus(t, st, id, "dead")
	time.Sleep(100 * time.Millisecond)
	if runs.Load() != 1 {
		t.Fatalf("ran %d times, want 1", runs.Load())
	}
	evs, _, _ := st.EventsAfter(context.Background(), id, 0)
	var data struct {
		Attempt   int
		WillRetry bool `json:"will_retry"`
	}
	last := evs[len(evs)-1]
	if json.Unmarshal(last.Data, &data) != nil || last.Type != "error" || data.WillRetry || data.Attempt != 1 {
		t.Fatalf("last event %+v (%s)", last, last.Data)
	}
}

func TestCancelStopsARunningHandlerAndIsNeverRetried(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	var runs atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	w := &Worker{Store: st, Concurrency: 1, PollInterval: 10 * time.Millisecond, BackoffBase: 10 * time.Millisecond,
		Lease: 60 * time.Millisecond, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]Handler{"slow": func(ctx context.Context, j store.Job, emit Emit) error {
			runs.Add(1)
			close(started)
			<-ctx.Done() // a well-behaved handler returns when its context ends
			close(stopped)
			return ctx.Err()
		}}}
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	u, err := st.CreateUser(context.Background(), "c@example.com", "x")
	if err != nil {
		t.Fatal(err)
	}
	uid := u.ID
	p, err := st.CreateProject(context.Background(), uid, "p", "")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := st.Enqueue(context.Background(), p.ID, "slow", map[string]any{}, 5)
	<-started
	if err := st.CancelJob(context.Background(), uid, id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler was not stopped")
	}
	time.Sleep(200 * time.Millisecond)
	if _, status, _ := st.EventsAfter(context.Background(), id, 0); status != "cancelled" || runs.Load() != 1 {
		t.Fatalf("status %s, runs %d: a cancelled job must stay cancelled and not rerun", status, runs.Load())
	}
	if err := st.CancelJob(context.Background(), uid, id); !errors.Is(err, store.ErrNotCancellable) {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestExhaustedJobIsDeadAndReapedWhenAbandoned(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	id, _ := st.Enqueue(ctx, "", "ok", map[string]any{}, 1)
	if _, err := st.Claim(ctx, time.Minute); err != nil { // the only attempt, then the worker vanishes
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if _, err := st.Claim(ctx, 10*time.Millisecond); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("exhausted job must not run again: %v", err)
	}
	if _, status, _ := st.EventsAfter(ctx, id, 0); status != "dead" {
		t.Fatalf("status %q, want dead", status)
	}
}

// On shutdown the worker stops claiming, and a job that outlives the grace period is released with its attempt refunded.
func TestShutdownReleasesAJobThatOutlivesTheGrace(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	bg := context.Background()
	started := make(chan struct{}, 1)
	h := map[string]Handler{"slow": func(ctx context.Context, j store.Job, emit Emit) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}, "ok": func(context.Context, store.Job, Emit) error { return nil }}
	id, _ := st.Enqueue(bg, "", "slow", map[string]any{}, 3)
	ctx, cancel := context.WithCancel(bg)
	w := &Worker{Store: st, Handlers: h, Concurrency: 1, PollInterval: 10 * time.Millisecond, BackoffBase: time.Second,
		Lease: time.Minute, Grace: 100 * time.Millisecond, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop after the grace period")
	}
	j, err := st.Claim(bg, time.Minute) // released: claimable at once, and this is attempt 1 again
	if err != nil || j.ID != id || j.Attempts != 1 {
		t.Fatalf("released job: %+v %v", j, err)
	}
	if got := types(t, st, id); !equal(got, []string{"log", "log"}) {
		t.Fatalf("events %v", got)
	}
	// a quick job finishes inside the grace period and is not released
	id2, _ := st.Enqueue(bg, "", "ok", map[string]any{}, 3)
	ctx2, cancel2 := context.WithCancel(bg)
	w2 := &Worker{Store: st, Handlers: h, Concurrency: 1, PollInterval: 10 * time.Millisecond, Lease: time.Minute, Grace: time.Second, Log: w.Log}
	done2 := make(chan struct{})
	go func() { _ = w2.Run(ctx2); close(done2) }()
	waitStatus(t, st, id2, "done")
	cancel2()
	<-done2
}
