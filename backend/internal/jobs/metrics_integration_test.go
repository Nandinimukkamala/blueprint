//go:build integration

package jobs

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"blueprint/internal/obs"
	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

func TestJobMetricsAndQueueDepth(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	id, err := st.Enqueue(ctx, "", "noop", map[string]any{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := st.QueueDepth(ctx); err != nil || n != 1 {
		t.Fatalf("queue depth %d %v", n, err)
	}
	m := obs.NewMetrics()
	wctx, cancel := context.WithCancel(ctx)
	w := &Worker{Store: st, Handlers: map[string]Handler{"noop": func(context.Context, store.Job, Emit) error { return nil }},
		Concurrency: 1, PollInterval: 10 * time.Millisecond, BackoffBase: 10 * time.Millisecond, Lease: time.Minute,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: m}
	done := make(chan struct{})
	go func() { _ = w.Run(wctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitStatus(t, st, id, "done")
	deadline := time.Now().Add(2 * time.Second) // the metric is recorded just after the status flips
	for {
		rec := httptest.NewRecorder()
		m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
		if strings.Contains(rec.Body.String(), `blueprint_job_seconds_count{kind="noop",outcome="done"} 1`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job metric missing:\n%s", rec.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n, _ := st.QueueDepth(ctx); n != 0 {
		t.Fatalf("queue depth after run %d", n)
	}
}
