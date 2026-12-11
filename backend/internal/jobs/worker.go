// Package jobs runs the Postgres-backed queue: claim, execute, retry with backoff.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"blueprint/internal/obs"
	"blueprint/internal/store"
)

// ErrPermanent marks an error that retrying cannot fix (the job fails at once).
var ErrPermanent = errors.New("permanent failure")

// Permanent wraps err so the worker fails the job without further attempts.
func Permanent(err error) error { return fmt.Errorf("%w: %w", ErrPermanent, err) }

// Emit records a job event (progress, log, ...) visible on the SSE stream.
type Emit func(ctx context.Context, typ string, data any)

// Handler runs one job attempt. Returning an error triggers retry/backoff.
type Handler func(ctx context.Context, j store.Job, emit Emit) error

type Worker struct {
	Store        *store.Store
	Handlers     map[string]Handler
	Concurrency  int
	PollInterval time.Duration
	BackoffBase  time.Duration // delay after first failure, doubled each attempt
	Lease        time.Duration // running jobs older than this are considered abandoned
	Grace        time.Duration // on shutdown, how long in-flight jobs may keep running before they are released
	Log          *slog.Logger
	Metrics      *obs.Metrics // nil = no metrics
}

// Run blocks until ctx is cancelled and all in-flight jobs have returned.
// On shutdown it stops claiming, lets running jobs finish for Grace, then cancels them and puts them back in
// the queue without using up an attempt. Events are written synchronously, so there is nothing left to flush.
func (w *Worker) Run(ctx context.Context) error {
	hctx, stopHandlers := context.WithCancel(context.WithoutCancel(ctx))
	defer stopHandlers()
	go func() {
		select {
		case <-ctx.Done():
			select {
			case <-time.After(w.Grace):
				stopHandlers()
			case <-hctx.Done():
			}
		case <-hctx.Done():
		}
	}()
	var g errgroup.Group
	g.SetLimit(w.Concurrency)
	for i := 0; i < w.Concurrency; i++ {
		g.Go(func() error { w.loop(ctx, hctx); return nil })
	}
	return g.Wait()
}

func (w *Worker) loop(ctx, hctx context.Context) {
	for ctx.Err() == nil {
		j, err := w.Store.Claim(ctx, w.Lease)
		if errors.Is(err, store.ErrNotFound) {
			select {
			case <-ctx.Done():
			case <-time.After(w.PollInterval):
			}
			continue
		}
		if err != nil {
			w.Log.Error("claiming job", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(w.PollInterval):
			}
			continue
		}
		w.execute(hctx, j)
	}
}

func (w *Worker) execute(ctx context.Context, j store.Job) {
	// Bookkeeping must survive shutdown of ctx, so use a detached context for it.
	ctx = obs.With(obs.WithMetrics(ctx, w.Metrics), "job_id", j.ID, "job_kind", j.Kind)
	bg := context.WithoutCancel(ctx)
	began := time.Now()
	outcome := "error"
	defer func() { w.Metrics.Job(j.Kind, outcome, time.Since(began)) }()
	emit := func(c context.Context, typ string, data any) {
		if err := w.Store.AddEvent(context.WithoutCancel(c), j.ID, typ, data); err != nil {
			w.Log.Error("adding event", "job", j.ID, "err", err)
		}
	}
	emit(bg, "log", map[string]any{"msg": "started", "attempt": j.Attempts})
	rctx, stopRun := context.WithCancel(ctx)
	stopBeat := w.heartbeat(bg, j.ID, stopRun)
	err := w.run(rctx, j, emit)
	stopBeat()
	stopRun()
	if _, status, serr := w.Store.EventsAfter(bg, j.ID, 1<<62); serr == nil && status == "cancelled" {
		outcome = "cancelled"
		return // cancelled by the user: CancelJob already recorded it
	}
	if err != nil && ctx.Err() != nil { // shutdown grace ran out: hand the job to the next worker
		outcome = "released"
		emit(bg, "log", map[string]any{"msg": "released on shutdown", "attempt": j.Attempts})
		if rerr := w.Store.ReleaseJob(bg, j.ID); rerr != nil {
			w.Log.Error("releasing job", "job", j.ID, "err", rerr)
		}
		return
	}
	if err == nil {
		outcome = "done"
		emit(bg, "done", map[string]any{})
		if err := w.Store.CompleteJob(bg, j.ID); err != nil {
			w.Log.Error("completing job", "job", j.ID, "err", err)
		}
		return
	}
	// Emit before changing status so a stream that sees a final status has already seen this event.
	fj := j // copy used for the retry decision; j keeps the true attempt number for the event
	if errors.Is(err, ErrPermanent) {
		fj.Attempts = fj.MaxAttempts
	}
	retry := fj.Attempts < fj.MaxAttempts
	// Emit before changing status so a stream that sees a final status has already seen this event.
	emit(bg, "error", map[string]any{"msg": err.Error(), "attempt": j.Attempts, "will_retry": retry})
	if _, ferr := w.Store.FailAttempt(bg, fj, err.Error(), w.BackoffBase<<(j.Attempts-1)); ferr != nil {
		w.Log.Error("recording failure", "job", j.ID, "err", ferr)
	}
	w.Log.WarnContext(ctx, "job attempt failed", "job", j.ID, "kind", j.Kind, "attempt", j.Attempts, "will_retry", retry)
}

// heartbeat refreshes the job lock while the handler runs, so a long job is not
// mistaken for an abandoned one. The returned func stops it and waits.
func (w *Worker) heartbeat(ctx context.Context, id string, onCancelled func()) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(min(w.Lease/3, 2*time.Second)) // also the cancel check
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				running, err := w.Store.TouchJob(ctx, id)
				if err != nil && ctx.Err() == nil {
					w.Log.Warn("refreshing job lock", "job", id, "err", err)
				} else if err == nil && !running {
					onCancelled()
					return
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}

// run calls the handler, converting panics into errors.
func (w *Worker) run(ctx context.Context, j store.Job, emit Emit) (err error) {
	h, ok := w.Handlers[j.Kind]
	if !ok {
		return fmt.Errorf("no handler for job kind %q", j.Kind)
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("job panicked: %v", r)
		}
	}()
	return h(ctx, j, emit)
}
