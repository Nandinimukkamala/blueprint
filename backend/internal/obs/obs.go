// Package obs holds metrics (Prometheus), a small in-process tracer and the slog context fields.
// Nothing here ever sees prompt text, document text or keys: callers pass only names, counts and durations.
package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"blueprint/internal/scope"
)

// Metrics owns one registry per process. A nil *Metrics is valid and records nothing.
type Metrics struct {
	reg       *prometheus.Registry
	jobSecs   *prometheus.HistogramVec
	stageSecs *prometheus.HistogramVec
	llmSecs   *prometheus.HistogramVec
	llmTokens *prometheus.CounterVec
	llmCalls  *prometheus.CounterVec
	llmRetry  prometheus.Counter
	llm429    prometheus.Counter
	sse       prometheus.Gauge
	httpSecs  *prometheus.HistogramVec
}

func NewMetrics() *Metrics {
	r := prometheus.NewRegistry()
	b := prometheus.DefBuckets
	slow := []float64{.1, .5, 1, 2, 5, 10, 30, 60, 120, 300}
	m := &Metrics{reg: r,
		jobSecs:   prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "blueprint_job_seconds", Help: "Job duration by kind and outcome.", Buckets: slow}, []string{"kind", "outcome"}),
		stageSecs: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "blueprint_stage_seconds", Help: "Analysis stage duration.", Buckets: slow}, []string{"stage"}),
		llmSecs:   prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "blueprint_llm_seconds", Help: "LLM call latency (cache misses only).", Buckets: slow}, []string{"model"}),
		llmTokens: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "blueprint_llm_tokens_total", Help: "LLM tokens."}, []string{"model", "direction"}),
		llmCalls:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "blueprint_llm_calls_total", Help: "LLM requests by cache result (hit/miss); hit ratio = hit / sum."}, []string{"model", "cache"}),
		llmRetry:  prometheus.NewCounter(prometheus.CounterOpts{Name: "blueprint_llm_retries_total", Help: "Provider attempts that were retried."}),
		llm429:    prometheus.NewCounter(prometheus.CounterOpts{Name: "blueprint_llm_rate_limited_total", Help: "Provider responses with HTTP 429."}),
		sse:       prometheus.NewGauge(prometheus.GaugeOpts{Name: "blueprint_sse_connections", Help: "Open SSE streams."}),
		httpSecs:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "blueprint_http_seconds", Help: "HTTP latency by route pattern.", Buckets: b}, []string{"method", "route", "status"}),
	}
	r.MustRegister(m.jobSecs, m.stageSecs, m.llmSecs, m.llmTokens, m.llmCalls, m.llmRetry, m.llm429, m.sse, m.httpSecs)
	return m
}

// QueueDepth registers a gauge read from fn at scrape time (queued jobs).
func (m *Metrics) QueueDepth(fn func() float64) {
	if m != nil {
		m.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "blueprint_queue_depth", Help: "Jobs waiting to run."}, fn))
	}
}

func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return http.NotFoundHandler()
	}
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}

func (m *Metrics) Job(kind, outcome string, d time.Duration) {
	if m != nil {
		m.jobSecs.WithLabelValues(kind, outcome).Observe(d.Seconds())
	}
}

func (m *Metrics) Stage(stage string, d time.Duration) {
	if m != nil {
		m.stageSecs.WithLabelValues(stage).Observe(d.Seconds())
	}
}

func (m *Metrics) LLMCall(model string, cacheHit bool, in, out int64, d time.Duration) {
	if m == nil {
		return
	}
	if cacheHit {
		m.llmCalls.WithLabelValues(model, "hit").Inc()
		return
	}
	m.llmCalls.WithLabelValues(model, "miss").Inc()
	m.llmSecs.WithLabelValues(model).Observe(d.Seconds())
	m.llmTokens.WithLabelValues(model, "input").Add(float64(in))
	m.llmTokens.WithLabelValues(model, "output").Add(float64(out))
}

func (m *Metrics) LLMRetry(rateLimited bool) {
	if m == nil {
		return
	}
	m.llmRetry.Inc()
	if rateLimited {
		m.llm429.Inc()
	}
}

// SSE counts an open stream; call the returned func when it ends.
func (m *Metrics) SSE() (done func()) {
	if m == nil {
		return func() {}
	}
	m.sse.Inc()
	return m.sse.Dec
}

func (m *Metrics) HTTP(method, route, status string, d time.Duration) {
	if m != nil {
		m.httpSecs.WithLabelValues(method, route, status).Observe(d.Seconds())
	}
}

// ---- context plumbing ----

type ctxKey int

const (
	metricsKey ctxKey = iota
	fieldsKey
	spanKey
	traceKey
)

func WithMetrics(ctx context.Context, m *Metrics) context.Context {
	return context.WithValue(ctx, metricsKey, m)
}

func MetricsFrom(ctx context.Context) *Metrics { m, _ := ctx.Value(metricsKey).(*Metrics); return m }

// With adds log fields (request_id, job_id, ...) that LogHandler prints on every record logged with this ctx.
func With(ctx context.Context, kv ...any) context.Context {
	old, _ := ctx.Value(fieldsKey).([]any)
	return context.WithValue(ctx, fieldsKey, append(append([]any(nil), old...), kv...))
}

// LogHandler wraps h and adds the context fields, the project id and the trace id to each record.
type LogHandler struct{ slog.Handler }

func (h LogHandler) Handle(ctx context.Context, r slog.Record) error {
	if kv, ok := ctx.Value(fieldsKey).([]any); ok {
		r.Add(kv...)
	}
	if id := scope.ProjectID(ctx); id != "" {
		r.Add("project_id", id)
	}
	if t, ok := ctx.Value(traceKey).(*Trace); ok {
		r.Add("trace_id", t.ID)
	}
	return h.Handler.Handle(ctx, r)
}
func (h LogHandler) WithAttrs(a []slog.Attr) slog.Handler { return LogHandler{h.Handler.WithAttrs(a)} }
func (h LogHandler) WithGroup(n string) slog.Handler      { return LogHandler{h.Handler.WithGroup(n)} }

// ---- tracing ----

// Span is one finished or running step. Attrs hold only names, counts and flags, never text from documents or prompts.
type Span struct {
	ID      int            `json:"id"`
	Parent  int            `json:"parent"` // 0 = root
	Name    string         `json:"name"`
	StartMS int64          `json:"start_ms"` // since the trace started
	MS      int64          `json:"ms"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	t       *Trace
	start   time.Time
}

// Trace is one analysis: a root span with stage and batch spans, and LLM calls below the batches.
// It is small enough to store in the run summary.
type Trace struct {
	ID    string  `json:"id"`
	Spans []*Span `json:"spans"`
	mu    sync.Mutex
	begin time.Time
	m     *Metrics
}

// StartTrace begins a trace (a root span named name) on ctx. Stage spans also feed the stage histogram.
func StartTrace(ctx context.Context, name string) (context.Context, *Trace) {
	var id [16]byte
	_, _ = rand.Read(id[:])
	t := &Trace{ID: hex.EncodeToString(id[:]), begin: time.Now(), m: MetricsFrom(ctx)}
	ctx = context.WithValue(ctx, traceKey, t)
	ctx, _ = t.start(ctx, name, false)
	return ctx, t
}

func (t *Trace) start(ctx context.Context, name string, stage bool) (context.Context, *Span) {
	parent, _ := ctx.Value(spanKey).(*Span)
	t.mu.Lock()
	s := &Span{ID: len(t.Spans) + 1, Name: name, t: t, start: time.Now()}
	s.StartMS = s.start.Sub(t.begin).Milliseconds()
	if parent != nil {
		s.Parent = parent.ID
	}
	if stage {
		s.Attrs = map[string]any{"stage": true}
	}
	t.Spans = append(t.Spans, s)
	t.mu.Unlock()
	return context.WithValue(ctx, spanKey, s), s
}

// Start adds a child span to the trace on ctx. Without a trace it is a no-op span.
func Start(ctx context.Context, name string) (context.Context, *Span) {
	t, _ := ctx.Value(traceKey).(*Trace)
	if t == nil {
		return ctx, &Span{}
	}
	return t.start(ctx, name, false)
}

// Stage is Start for a pipeline stage: its duration is also recorded in blueprint_stage_seconds.
func Stage(ctx context.Context, name string) (context.Context, *Span) {
	t, _ := ctx.Value(traceKey).(*Trace)
	if t == nil {
		return ctx, &Span{}
	}
	return t.start(ctx, name, true)
}

// Set records an attribute; use only names, counts and flags.
func (s *Span) Set(k string, v any) {
	if s.t == nil {
		return
	}
	s.t.mu.Lock()
	if s.Attrs == nil {
		s.Attrs = map[string]any{}
	}
	s.Attrs[k] = v
	s.t.mu.Unlock()
}

func (s *Span) End() {
	if s.t == nil {
		return
	}
	d := time.Since(s.start)
	s.t.mu.Lock()
	s.MS = d.Milliseconds()
	_, isStage := s.Attrs["stage"]
	s.t.mu.Unlock()
	if isStage {
		s.t.m.Stage(s.Name, d)
	}
}

// TraceFrom returns the trace on ctx, or nil.
func TraceFrom(ctx context.Context) *Trace { t, _ := ctx.Value(traceKey).(*Trace); return t }

// Snapshot copies the spans for storing. Spans still open have ms 0.
func (t *Trace) Snapshot() *Trace {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := &Trace{ID: t.ID, Spans: make([]*Span, len(t.Spans))}
	for i, s := range t.Spans {
		c := *s
		c.t = nil
		out.Spans[i] = &c
	}
	return out
}
