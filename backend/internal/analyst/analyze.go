// Package analyst turns document chunks into a validated, evidence-linked project model.
package analyst

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"blueprint/internal/jobs"
	"blueprint/internal/llm"
	"blueprint/internal/model"
	"blueprint/internal/obs"
	"blueprint/internal/scope"
	"blueprint/internal/skills"
	"blueprint/internal/store"
)

// procurementKeywords decide, in code, whether the procurement skill goes into the merge prompt.
var procurementKeywords = []string{"purchase order", "purchasing", "procurement", "vendor", "supplier", "inventory", "goods receipt", "invoice"}

const batchAttempts = 2 // each batch is tried this many times before it counts as failed

type Config struct {
	Concurrency       int
	BatchTokens       int // estimated tokens of document text per batch
	MaxFailedFraction float64
	MergeThreshold    float64
	Skills            *skills.Set // optional; nil = skills off
	Maps              MapStore    // optional; nil = every batch goes to the model (no reuse between analyses)
	Model             string      // provider and model name; part of the reuse key, so another model never reuses these outputs
}

// MapStore keeps the raw map output of a batch, keyed by the prompt version, the model and the batch's chunk
// hashes, so a re-analysis only sends batches whose text changed.
type MapStore interface {
	MapOutputGet(ctx context.Context, projectID, key string) ([]byte, bool, error)
	MapOutputPut(ctx context.Context, projectID, key string, output []byte) error
}

// Hooks receive progress and warnings; both may be called from several goroutines.
type Hooks struct {
	Progress func(stage string, done, total int)
	Warn     func(msg string)
	Partial  func(Partial) // after each finished map batch: what has been found so far (before merging)
}

// Partial is the running tally the UI shows while the analysis is still reading.
type Partial struct {
	Done     int            `json:"done"`
	Total    int            `json:"total"`
	Counts   map[string]int `json:"counts"`
	Entities []string       `json:"entities"` // distinct names, sorted, at most 50
	Items    []PartialItem  `json:"items"`    // what this batch found (a delta; names are pre-merge and may be folded later)
}

// PartialItem is one item a finished batch found, with the verified quote positions the document view highlights.
type PartialItem struct {
	Type   string        `json:"type"` // entity | role | screen | relationship
	Name   string        `json:"name"`
	From   string        `json:"from,omitempty"`
	To     string        `json:"to,omitempty"`
	Status string        `json:"status"`
	Spans  []PartialSpan `json:"spans"`
}

type PartialSpan struct {
	ChunkID string `json:"chunk_id"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

func partialItems(m model.Model) []PartialItem {
	spans := func(ev []model.Evidence) []PartialSpan {
		out := []PartialSpan{}
		for _, e := range ev {
			if e.Located {
				out = append(out, PartialSpan{e.ChunkID, e.Start, e.End})
			}
		}
		return out
	}
	var out []PartialItem
	for _, e := range m.Entities {
		out = append(out, PartialItem{Type: "entity", Name: e.Name, Status: e.Status, Spans: spans(e.Evidence)})
	}
	for _, r := range m.Roles {
		out = append(out, PartialItem{Type: "role", Name: r.Name, Status: r.Status, Spans: spans(r.Evidence)})
	}
	for _, x := range m.Screens {
		out = append(out, PartialItem{Type: "screen", Name: x.Name, Status: x.Status, Spans: spans(x.Evidence)})
	}
	for _, r := range m.Relationships {
		out = append(out, PartialItem{Type: "relationship", Name: r.From + ">" + r.To, From: r.From, To: r.To, Status: r.Status, Spans: spans(r.Evidence)})
	}
	return out
}

type Summary struct {
	Counts   map[string]int `json:"counts"`
	Assumed  map[string]int `json:"assumed"`
	Warnings []string       `json:"warnings"`
	Batches  int            `json:"batches"`
	Failed   int            `json:"failed_batches"`
	Tokens   struct {
		Input     int64 `json:"input"`
		Output    int64 `json:"output"`
		LLMCalls  int64 `json:"llm_calls"`
		CacheHits int64 `json:"cache_hits"`
		// Provider attempts that failed and were tried again, how many of those were HTTP 429 or timeouts, and
		// how often the adaptive concurrency limit was halved because of them.
		Retries     int64 `json:"retries"`
		RateLimited int64 `json:"rate_limited"`
		Timeouts    int64 `json:"timeouts"`
		Throttled   int64 `json:"throttled"`
	} `json:"tokens"`
	Trace  *obs.Trace `json:"trace,omitempty"` // stage and batch timeline; the persist step is not in it (it runs after the summary is built)
	Reused int        `json:"reused_batches"`  // batches whose stored output was reused instead of calling the model
}

// counter wraps a client to total tokens and calls (cache hits cost nothing).
type counter struct {
	llm.Client
	in, out, calls, hits atomic.Int64
}

func (c *counter) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	resp, err := c.Client.Generate(ctx, req)
	if err != nil {
		return resp, err
	}
	if resp.Cached {
		c.hits.Add(1)
	} else {
		c.calls.Add(1)
		c.in.Add(resp.Usage.InputTokens)
		c.out.Add(resp.Usage.OutputTokens)
	}
	return resp, nil
}

// Run extracts, verifies, reduces and validates a model from chunks. It does no
// database work, so it can be tested with the fake provider alone.
func Run(ctx context.Context, client llm.Client, chunks []store.ChunkRef, cfg Config, h Hooks) (model.Model, Summary, error) {
	var mu sync.Mutex
	var warnings []string
	warn := func(msg string) {
		mu.Lock()
		warnings = append(warnings, msg)
		mu.Unlock()
		if h.Warn != nil {
			h.Warn(msg)
		}
	}
	progress := func(stage string, done, total int) {
		if h.Progress != nil {
			h.Progress(stage, done, total)
		}
	}
	cnt := &counter{Client: client}
	stats := &llm.Stats{}
	ctx = llm.WithStats(ctx, stats)
	ctx, tr := obs.StartTrace(ctx, "analysis")
	root := tr.Spans[0]
	defer root.End()
	var reused atomic.Int64
	var ru *mapReuse
	if cfg.Maps != nil {
		ru = &mapReuse{store: cfg.Maps, projectID: scope.ProjectID(ctx), model: cfg.Model}
	}

	_, planSp := obs.Stage(ctx, "plan")
	batches := MakeBatches(chunks, cfg.BatchTokens)
	planSp.Set("batches", len(batches))
	planSp.End()
	progress("plan", 1, 1)
	if len(batches) == 0 {
		return model.Model{}, Summary{}, errors.New("no document text to analyze")
	}

	parts := make([]model.Model, len(batches)) // indexed by batch: output order never depends on timing
	failed := make([]error, len(batches))
	var done atomic.Int64
	seen := map[string]map[string]string{"entities": {}, "roles": {}, "screens": {}} // lower-cased name -> name
	mapCtx, mapSp := obs.Stage(ctx, "map")
	g, gctx := errgroup.WithContext(mapCtx)
	g.SetLimit(cfg.Concurrency)
	for _, b := range batches {
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return err // the run is already stopping: do not start (and pay for) another batch
			}
			bctx, bsp := obs.Start(gctx, "batch")
			bsp.Set("index", b.Index)
			bsp.Set("chunks", len(b.Chunks))
			m, wasReused, err := extract(bctx, cnt, b, warn, ru)
			bsp.Set("reused", wasReused)
			bsp.Set("ok", err == nil)
			bsp.End()
			if wasReused {
				reused.Add(1)
			}
			if err != nil {
				if errors.Is(err, llm.ErrBudgetExceeded) || gctx.Err() != nil {
					return err // cannot be fixed by retrying this batch: stop the run
				}
				failed[b.Index] = err
			} else {
				parts[b.Index] = m
			}
			mu.Lock() // one lock keeps the tally and its event in order
			if err == nil && h.Partial != nil {
				for _, e := range m.Entities {
					seen["entities"][strings.ToLower(e.Name)] = e.Name
				}
				for _, r := range m.Roles {
					seen["roles"][strings.ToLower(r.Name)] = r.Name
				}
				for _, x := range m.Screens {
					seen["screens"][strings.ToLower(x.Name)] = x.Name
				}
			}
			n := int(done.Add(1))
			progress("map", n, len(batches))
			if err == nil && h.Partial != nil {
				names := make([]string, 0, len(seen["entities"]))
				for _, v := range seen["entities"] {
					names = append(names, v)
				}
				sort.Strings(names)
				p := Partial{Done: n, Total: len(batches), Entities: names[:min(len(names), 50)],
					Counts: map[string]int{"entities": len(names), "roles": len(seen["roles"]), "screens": len(seen["screens"])},
					Items:  partialItems(parts[b.Index])}
				h.Partial(p)
			}
			mu.Unlock()
			return nil
		})
	}
	err := g.Wait()
	mapSp.End()
	if err != nil {
		return model.Model{}, Summary{}, err
	}
	nFailed := 0
	for i, err := range failed {
		if err != nil {
			nFailed++
			warn(fmt.Sprintf("batch %d of %d skipped after %d attempts: %v", i+1, len(batches), batchAttempts, err))
		}
	}
	if nFailed == len(batches) || float64(nFailed)/float64(len(batches)) > cfg.MaxFailedFraction {
		return model.Model{}, Summary{}, fmt.Errorf("analysis failed: %d of %d batches failed (limit %.0f%%)", nFailed, len(batches), cfg.MaxFailedFraction*100)
	}

	progress("reduce", 0, 1)
	redCtx, redSp := obs.Stage(ctx, "reduce")
	var all strings.Builder
	for _, c := range chunks {
		all.WriteString(c.Text + "\n")
	}
	r := &reducer{client: cnt, threshold: cfg.MergeThreshold, warn: warn, domain: cfg.Skills.Domain("procurement-erp-domain", procurementKeywords, all.String())}
	m, err := r.reduce(redCtx, parts)
	redSp.End()
	if err != nil {
		return model.Model{}, Summary{}, fmt.Errorf("merging batches: %w", err)
	}
	progress("reduce", 1, 1)
	_, valSp := obs.Stage(ctx, "validate")
	m = validate(m, warn)
	valSp.End()
	progress("validate", 1, 1)
	permCtx, permSp := obs.Stage(ctx, "permissions")
	m, err = permissionsPass(permCtx, cnt, m, chunks, warn)
	permSp.End()
	if err != nil {
		return model.Model{}, Summary{}, fmt.Errorf("permissions pass: %w", err)
	}
	progress("permissions", 1, 1)
	trCtx, trSp := obs.Stage(ctx, "transitions")
	m, err = transitionsPass(trCtx, cnt, m, chunks, warn)
	trSp.End()
	if err != nil {
		return model.Model{}, Summary{}, fmt.Errorf("transitions pass: %w", err)
	}

	s := Summary{Batches: len(batches), Failed: nFailed, Warnings: warnings}
	sort.Strings(s.Warnings)
	s.Counts, s.Assumed = count(m)
	s.Tokens.Input, s.Tokens.Output, s.Tokens.LLMCalls, s.Tokens.CacheHits = cnt.in.Load(), cnt.out.Load(), cnt.calls.Load(), cnt.hits.Load()
	s.Tokens.Retries, s.Tokens.RateLimited, s.Tokens.Timeouts, s.Tokens.Throttled = stats.Retries.Load(), stats.RateLimited.Load(), stats.Timeouts.Load(), stats.Throttled.Load()
	s.Reused = int(reused.Load())
	root.End()
	s.Trace = tr.Snapshot()
	if len(s.Warnings) > 100 {
		s.Warnings = s.Warnings[:100]
	}
	return m, s, nil
}

// mapReuse builds the reuse key of a batch and reads and writes its stored output.
type mapReuse struct {
	store            MapStore
	projectID, model string
}

// mapVersion changes whenever the map prompt changes, which retires every stored output.
var mapVersion = func() string {
	sum := sha256.Sum256([]byte(mapSystem + mapRules))
	return mapCacheKey + ":" + hex.EncodeToString(sum[:6])
}()

func (r *mapReuse) key(b Batch) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s", mapVersion, r.model)
	for _, c := range b.Chunks {
		fmt.Fprintf(h, "\x00%s", ChunkHash(c))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// extract runs one batch, retrying it on its own if the model call or validation fails. If the batch's stored
// output exists (same text, prompt and model) it is used instead of calling the model; the quotes are still
// verified against the current chunk text. reused reports that.
func extract(ctx context.Context, c llm.Client, b Batch, warn func(string), ru *mapReuse) (m model.Model, reused bool, err error) {
	req, labels := buildMapRequest(b)
	key := ""
	if ru != nil {
		key = ru.key(b)
		if out, ok, err := ru.store.MapOutputGet(ctx, ru.projectID, key); err == nil && ok {
			// The stored JSON was schema-validated before it was stored; a decode failure just means "not reusable".
			var raw rawExtraction
			if json.Unmarshal(out, &raw) == nil {
				return newVerifier(labels, warn).convert(raw), true, nil
			}
		}
	}
	var last error
	for attempt := 1; attempt <= batchAttempts; attempt++ {
		raw, err := llm.GenerateJSON[rawExtraction](ctx, c, req, extractionSchema())
		if err == nil {
			if key != "" {
				if out, err := json.Marshal(raw); err == nil {
					_ = ru.store.MapOutputPut(ctx, ru.projectID, key, out) // best effort: a failed write only costs a repeat call later
				}
			}
			return newVerifier(labels, warn).convert(raw), false, nil
		}
		if errors.Is(err, llm.ErrBudgetExceeded) || ctx.Err() != nil {
			return model.Model{}, false, err
		}
		last = err
	}
	return model.Model{}, false, last
}

func count(m model.Model) (counts, assumed map[string]int) {
	counts = map[string]int{"modules": len(m.Modules), "entities": len(m.Entities), "relationships": len(m.Relationships),
		"roles": len(m.Roles), "screens": len(m.Screens), "permissions": len(m.Permissions),
		"field_restrictions": len(m.FieldRestrictions), "transitions": len(m.Transitions)}
	assumed = map[string]int{}
	add := func(kind, status string) {
		if status == model.Assumed {
			assumed[kind]++
		}
	}
	fields := 0
	for _, x := range m.Modules {
		add("modules", x.Status)
	}
	for _, x := range m.Entities {
		add("entities", x.Status)
		for _, f := range x.Fields {
			fields++
			add("fields", f.Status)
		}
	}
	for _, x := range m.Relationships {
		add("relationships", x.Status)
	}
	for _, x := range m.Roles {
		add("roles", x.Status)
	}
	for _, x := range m.Screens {
		add("screens", x.Status)
	}
	for _, x := range m.Permissions {
		add("permissions", x.Status)
	}
	for _, x := range m.FieldRestrictions {
		add("field_restrictions", x.Status)
	}
	for _, x := range m.Transitions {
		add("transitions", x.Status)
	}
	counts["fields"] = fields
	return counts, assumed
}

// Handler is the job handler for kind "analyze".
type Handler struct {
	Store *store.Store
	LLM   llm.Client
	Cfg   Config
	Log   *slog.Logger
}

func (h *Handler) Handle(ctx context.Context, j store.Job, emit jobs.Emit) error {
	var p struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.RunID == "" {
		return jobs.Permanent(errors.New("analyze job has no run_id"))
	}
	projectID, status, err := h.Store.RunProject(ctx, p.RunID)
	if err != nil {
		return jobs.Permanent(fmt.Errorf("loading run: %w", err))
	}
	if projectID != j.ProjectID {
		return jobs.Permanent(errors.New("run does not belong to the job's project"))
	}
	if status != "running" {
		return nil // already finished by an earlier attempt
	}
	err = h.run(scope.WithProjectID(ctx, j.ProjectID), p.RunID, j.ProjectID, emit)
	if err == nil {
		return nil
	}
	budget := errors.Is(err, llm.ErrBudgetExceeded)
	if budget {
		err = fmt.Errorf("%w; try again tomorrow or raise PROJECT_TOKEN_BUDGET", err)
	}
	if ctx.Err() == nil && (budget || j.Attempts >= j.MaxAttempts) {
		if ferr := h.Store.FailRun(context.WithoutCancel(ctx), p.RunID, err.Error()); ferr != nil {
			h.Log.Error("marking run failed", "run", p.RunID, "err", ferr)
		}
	}
	if budget {
		return jobs.Permanent(err)
	}
	return err
}

func (h *Handler) run(ctx context.Context, runID, projectID string, emit jobs.Emit) error {
	chunks, err := h.Store.ChunksForProject(ctx, projectID)
	if err != nil {
		return err
	}
	cfg := h.Cfg
	cfg.Maps = h.Store
	m, sum, err := Run(ctx, h.LLM, chunks, cfg, Hooks{
		Progress: func(stage string, done, total int) {
			emit(ctx, "progress", map[string]any{"stage": stage, "done": done, "total": total})
		},
		Warn:    func(msg string) { emit(ctx, "warning", map[string]any{"msg": msg}) },
		Partial: func(p Partial) { emit(ctx, "model_partial", p) },
	})
	if err != nil {
		return err
	}
	emit(ctx, "progress", map[string]any{"stage": "persist", "done": 0, "total": 1})
	t0 := time.Now()
	if _, err := h.Store.PersistRun(ctx, runID, m, sum); err != nil {
		return err
	}
	obs.MetricsFrom(ctx).Stage("persist", time.Since(t0))
	emit(ctx, "progress", map[string]any{"stage": "persist", "done": 1, "total": 1})
	return nil
}
