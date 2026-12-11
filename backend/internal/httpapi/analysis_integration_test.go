//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"blueprint/internal/agents"
	"blueprint/internal/analyst"
	"blueprint/internal/jobs"
	"blueprint/internal/llm"
	"blueprint/internal/skills"
	"blueprint/internal/store"
)

type analysisEnv struct {
	*env
	fake      *llm.Fake // answers the analyst
	agentFake *llm.Fake // answers the agents; tests script it
	token     string
	pid       string
	// startWorker runs a worker with the given lease; the returned func stops it (idempotent). Cleanup stops all.
	startWorker func(lease time.Duration) (stop func())
	stopWorker  func()
}

// newAnalysisEnv runs a worker with the analyst handler, the fake provider, and the real
// database (including the real llm cache and usage tables).
func newAnalysisEnv(t *testing.T, budget int64, withFixtures bool, arts ...agents.Artifact) *analysisEnv {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	if code, b := e.upload(tok, pid, "po.md", sample(t)); code != 201 {
		t.Fatalf("upload %d %s", code, b)
	}
	cfg := analyst.Config{Concurrency: 4, BatchTokens: 500, MaxFailedFraction: 0.25, MergeThreshold: 0.8}
	fake := &llm.Fake{Dir: t.TempDir()}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := llm.NewService(llm.Options{Provider: withPerms{fake, permsReply(t)}, Store: e.st, Log: log, RPM: 60000, Burst: 100, Budget: budget})
	h := &analyst.Handler{Store: e.st, LLM: client, Cfg: cfg, Log: log}
	agentFake := &llm.Fake{}
	agentClient := llm.NewService(llm.Options{Provider: agentFake, Log: log, RPM: 60000, Burst: 100})
	reg := agents.Default().All()
	for i := range reg {
		reg[i].Artifacts = nil // tests choose their own artifacts, all registered on "backend"
	}
	reg[0].Artifacts = arts
	sk, err := skills.Default()
	if err != nil {
		t.Fatal(err)
	}
	ah := &agents.Handlers{Store: e.st, LLM: agentClient, Registry: agents.NewRegistry(reg...), Skills: sk, Log: log,
		Limits: agents.Limits{MaxIterations: 6, TokenCap: 100000}, ToolTimeout: 5 * time.Second, Concurrency: 3}
	start := func(lease time.Duration) func() {
		ctx, cancel := context.WithCancel(context.Background())
		w := &jobs.Worker{Store: e.st, Handlers: map[string]jobs.Handler{"analyze": h.Handle, "agent_ask": ah.Ask, "run_all": ah.RunAll}, Concurrency: 3,
			PollInterval: 20 * time.Millisecond, BackoffBase: 10 * time.Millisecond, Lease: lease, Log: log}
		done := make(chan struct{})
		go func() { _ = w.Run(ctx); close(done) }()
		var once sync.Once
		stop := func() { once.Do(func() { cancel(); <-done }) }
		t.Cleanup(stop)
		return stop
	}
	a := &analysisEnv{e, fake, agentFake, tok, pid, start, start(time.Minute)}
	if withFixtures {
		a.installFixtures(cfg.BatchTokens, nil)
	}
	return a
}

// installFixtures scripts the fake analyst with testdata/analyst/po/map-<batch>.json for the
// project's current chunks. mutate may edit each batch's model before it is stored.
func (a *analysisEnv) installFixtures(batchChars int, mutate func(batch int, m map[string]any)) {
	a.t.Helper()
	chunks, err := a.st.ChunksForProject(context.Background(), a.pid)
	if err != nil {
		a.t.Fatal(err)
	}
	for _, b := range analyst.MakeBatches(chunks, batchChars) {
		content, err := os.ReadFile(filepath.Join("..", "..", "testdata", "analyst", "po", fmt.Sprintf("map-%d.json", b.Index)))
		if err != nil {
			a.t.Fatal(err)
		}
		if mutate != nil {
			var m map[string]any
			if err := json.Unmarshal(content, &m); err != nil {
				a.t.Fatal(err)
			}
			mutate(b.Index, m)
			content, _ = json.Marshal(m)
		}
		path := a.fake.FixturePath(analyst.MapRequest(b))
		os.MkdirAll(filepath.Dir(path), 0o755)
		resp, _ := json.Marshal(llm.Response{Text: string(content), Usage: llm.Usage{InputTokens: 100, OutputTokens: 200}})
		os.WriteFile(path, resp, 0o644)
	}
}

func (a *analysisEnv) analyze() (jobID string, version int) {
	a.t.Helper()
	code, b := a.do("POST", "/api/projects/"+a.pid+"/analyses", a.token, nil)
	if code != 202 {
		a.t.Fatalf("start analysis %d %s", code, b)
	}
	var r struct {
		JobID   string `json:"job_id"`
		Version int
	}
	json.Unmarshal(b, &r)
	return r.JobID, r.Version
}

type analysisRow struct {
	Version int
	Status  string
	Error   string
	Summary struct {
		Counts map[string]int
		Tokens struct {
			LLMCalls  int `json:"llm_calls"`
			CacheHits int `json:"cache_hits"`
		}
		Reused int `json:"reused_batches"`
	}
}

func (a *analysisEnv) waitRun(version int, want string) analysisRow {
	a.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last []byte
	for time.Now().Before(deadline) {
		_, b := a.do("GET", "/api/projects/"+a.pid+"/analyses", a.token, nil)
		last = b
		var page struct{ Items []analysisRow }
		json.Unmarshal(b, &page)
		for _, r := range page.Items {
			if r.Version == version && r.Status == want {
				return r
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	a.t.Fatalf("run %d never reached %q: %s", version, want, last)
	return analysisRow{}
}

func TestAnalysisEndToEnd(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)

	// nothing analyzed yet
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model/entities/count", a.token, nil); code != 404 {
		t.Fatalf("count before any analysis: %d, want 404", code)
	}
	jobID, version := a.analyze()
	if version != 1 {
		t.Fatalf("version %d", version)
	}
	events := readSSE(t, a.srv.URL+"/api/jobs/"+jobID+"/events", a.token, "")
	if joined := strings.Join(events, " "); !strings.Contains(joined, "progress") || !strings.HasSuffix(joined, "done") {
		t.Fatalf("job events: %v", events)
	}
	row := a.waitRun(1, "done")
	if row.Summary.Counts["entities"] != 7 || row.Summary.Tokens.LLMCalls != 4 {
		t.Fatalf("summary: %+v", row.Summary)
	}

	// thin slice: the count is a SQL COUNT over the persisted run
	code, b := a.do("GET", "/api/projects/"+a.pid+"/model/entities/count", a.token, nil)
	var cnt struct{ Version, Count int }
	json.Unmarshal(b, &cnt)
	if code != 200 || cnt.Count != 7 || cnt.Version != 1 {
		t.Fatalf("count %d %s", code, b)
	}

	// full model with statuses and evidence ids
	code, b = a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
	var m struct {
		Entities []struct {
			Name     string
			Aliases  []string
			Status   string
			Module   string
			Fields   []struct{ Name, Type string }
			Evidence []struct{ ID, Quote string }
		}
		Modules, Roles, Screens, Relationships, Permissions []json.RawMessage
		FieldRestrictions                                   []struct {
			Role, Entity, Field, Restriction string
			Evidence                         []struct{ Quote string }
		} `json:"field_restrictions"`
	}
	if code != 200 || json.Unmarshal(b, &m) != nil {
		t.Fatalf("model %d %s", code, b)
	}
	if len(m.Entities) != 7 || len(m.Modules) != 2 || len(m.Roles) != 5 || len(m.Screens) != 6 || len(m.Relationships) != 6 || len(m.Permissions) != 7 {
		t.Fatalf("model sizes: entities=%d modules=%d roles=%d screens=%d rels=%d perms=%d", len(m.Entities), len(m.Modules), len(m.Roles), len(m.Screens), len(m.Relationships), len(m.Permissions))
	}
	if len(m.FieldRestrictions) != 4 {
		t.Fatalf("field restrictions: %+v", m.FieldRestrictions)
	}
	for _, r := range m.FieldRestrictions {
		if r.Role != "Storekeeper" || r.Restriction != "hidden" || len(r.Evidence) == 0 || !strings.Contains(r.Evidence[0].Quote, "must not be visible") {
			t.Errorf("restriction %+v", r)
		}
	}
	var vendorEvidence string
	for _, e := range m.Entities {
		if e.Status != "stated" || e.Module == "" || len(e.Fields) == 0 || len(e.Evidence) == 0 {
			t.Errorf("entity %s incomplete: %+v", e.Name, e)
		}
		if e.Name == "Vendor" {
			vendorEvidence = e.Evidence[0].ID
			if strings.Join(e.Aliases, ",") != "Supplier" {
				t.Errorf("Vendor aliases %v", e.Aliases)
			}
		}
	}

	// evidence resolves to the document, the chunk and the quote's position
	code, b = a.do("GET", "/api/evidence/"+vendorEvidence, a.token, nil)
	var ev store.EvidenceDetail
	json.Unmarshal(b, &ev)
	runes := []rune(ev.ChunkText)
	if code != 200 || ev.Document != "po.md" || ev.QuoteStart < 0 || !strings.Contains(strings.Join(strings.Fields(string(runes[ev.QuoteStart:ev.QuoteEnd])), " "), strings.Join(strings.Fields(ev.Quote), " ")) {
		t.Fatalf("evidence %d: %+v", code, ev)
	}

	// re-running with no document change: a new version, zero map calls (both batches come from the stored map
	// outputs; only the permissions pass, whose input is the merged model, is answered from the LLM cache)
	callsBefore := a.fake.Calls()
	_, v2 := a.analyze()
	row2 := a.waitRun(v2, "done")
	if v2 != 2 || row2.Summary.Tokens.LLMCalls != 0 || row2.Summary.Tokens.CacheHits != 2 || row2.Summary.Reused != 2 || a.fake.Calls() != callsBefore {
		t.Fatalf("rerun: version=%d summary=%+v provider calls %d -> %d", v2, row2.Summary, callsBefore, a.fake.Calls())
	}
	for _, v := range []string{"", "?version=1", "?version=2"} {
		if code, b := a.do("GET", "/api/projects/"+a.pid+"/model/entities/count"+v, a.token, nil); code != 200 || !strings.Contains(string(b), `"count":7`) {
			t.Fatalf("count%s: %d %s", v, code, b)
		}
	}
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model?version=99", a.token, nil); code != 404 {
		t.Fatalf("unknown version: %d", code)
	}
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model?version=abc", a.token, nil); code != 400 {
		t.Fatalf("bad version: %d", code)
	}
}

func TestAnalysisFailsClearlyWhenOverBudget(t *testing.T) {
	a := newAnalysisEnv(t, 100, true)
	if err := a.st.LLMAddUsage(context.Background(), a.pid, 1000, 0); err != nil {
		t.Fatal(err)
	}
	jobID, v := a.analyze()
	row := a.waitRun(v, "failed")
	if !strings.Contains(row.Error, "budget") || a.fake.Calls() != 0 {
		t.Fatalf("error %q, provider calls %d", row.Error, a.fake.Calls())
	}
	var job store.Job
	var err error
	for i := 0; i < 100; i++ { // the run is failed just before the job is dead-lettered
		if job, err = a.st.JobForOwner(context.Background(), a.userID(), jobID); err != nil || job.Status != "running" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || job.Status != "dead" || job.Attempts != 1 {
		t.Fatalf("a budget failure must not be retried: %+v %v", job, err)
	}
}

func (a *analysisEnv) userID() string {
	_, b := a.do("GET", "/api/me", a.token, nil)
	var u struct{ ID string }
	json.Unmarshal(b, &u)
	return u.ID
}

func TestAnalysisRunIsMarkedFailedAfterTheLastAttempt(t *testing.T) {
	a := newAnalysisEnv(t, 0, false) // no fixtures: every model call fails
	_, v := a.analyze()
	row := a.waitRun(v, "failed")
	if !strings.Contains(row.Error, "batches failed") {
		t.Fatalf("error: %q", row.Error)
	}
	// the failed run must not hide the earlier result: nothing finished, so reads are 404, not a broken model
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil); code != 404 {
		t.Fatalf("model of a failed run: %d", code)
	}
}

func TestAnalysisNeedsDocuments(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	if code, b := e.do("POST", "/api/projects/"+pid+"/analyses", tok, nil); code != 409 || !strings.Contains(string(b), "no_documents") {
		t.Fatalf("%d %s", code, b)
	}
	// a document that failed to parse does not count
	e.upload(tok, pid, "bad.pdf", []byte("%PDF-1.4 not really"))
	if code, _ := e.do("POST", "/api/projects/"+pid+"/analyses", tok, nil); code != 409 {
		t.Fatalf("failed document counted: %d", code)
	}
}

func TestAnalysisEndpointsAreOwnerScoped(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)
	_, v := a.analyze()
	a.waitRun(v, "done")
	_, b := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
	var m struct {
		Entities []struct{ Evidence []struct{ ID string } }
	}
	json.Unmarshal(b, &m)
	evID := m.Entities[0].Evidence[0].ID

	bob := a.register("bob@example.com")
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/projects/" + a.pid + "/analyses"},
		{"GET", "/api/projects/" + a.pid + "/analyses"},
		{"GET", "/api/projects/" + a.pid + "/model"},
		{"GET", "/api/projects/" + a.pid + "/model?version=1"},
		{"GET", "/api/projects/" + a.pid + "/model/entities/count"},
		{"GET", "/api/evidence/" + evID},
	} {
		if code, body := a.do(c.method, c.path, bob, nil); code != 404 {
			t.Errorf("%s %s as another user: %d %s, want 404", c.method, c.path, code, body)
		}
	}
	if code, _ := a.do("GET", "/api/evidence/"+evID, a.token, nil); code != 200 {
		t.Errorf("owner lost access to evidence: %d", code)
	}
	if code, _ := a.do("GET", "/api/evidence/not-a-uuid", a.token, nil); code != 404 {
		t.Errorf("bad evidence id: %d", code)
	}
}

// withPerms answers the analyst's permissions pass (its prompt depends on the reduced model, so it
// has no hash-named fixture) and sends every other request to the fake.
type withPerms struct {
	llm.Provider
	text string
}

func (w withPerms) Call(ctx context.Context, req llm.Request) (llm.Response, error) {
	if req.CacheKey == "analyst.permissions.v1" {
		return llm.Response{Text: w.text}, nil
	}
	if req.CacheKey == "analyst.transitions.v1" {
		b, err := os.ReadFile("../../testdata/analyst/po/transitions.json")
		if err != nil {
			return llm.Response{}, err
		}
		return llm.Response{Text: transReply(req.Messages[0].Content, string(b))}, nil
	}
	return w.Provider.Call(ctx, req)
}

// transReply fills the {{label:text}} markers of a transitions reply with the label of the prompt
// line that contains text (the labels depend on which chunks match, so they cannot be fixed).
func transReply(prompt, reply string) string {
	return regexp.MustCompile(`\{\{label:([^}]*)\}\}`).ReplaceAllStringFunc(reply, func(m string) string {
		text := m[len("{{label:") : len(m)-2]
		label := ""
		for _, line := range strings.Split(prompt, "\n") {
			if strings.HasPrefix(line, "[c") {
				label = line[1:strings.Index(line, "]")]
			}
			if label != "" && strings.Contains(line, text) {
				return label
			}
		}
		return "c0"
	})
}

func permsReply(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/analyst/po/perms.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A worker that dies mid-job (here: claims it and vanishes) must not lose the analysis or create a second version.
func TestAnalysisSurvivesAWorkerThatDiesHoldingTheJob(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)
	a.stopWorker()
	jobID, v := a.analyze()
	if j, err := a.st.Claim(context.Background(), 200*time.Millisecond); err != nil || j.ID != jobID { // the "crashed" worker: takes the job, never reports back
		t.Fatalf("claim: %+v %v", j, err)
	}
	if code, _ := a.do("POST", "/api/projects/"+a.pid+"/analyses", a.token, nil); code != 409 {
		t.Fatalf("a held job still counts as running, got %d", code)
	}
	time.Sleep(300 * time.Millisecond)
	a.startWorker(200 * time.Millisecond) // a new worker finds the expired lease
	a.waitRun(v, "done")
	_, b := a.do("GET", "/api/projects/"+a.pid+"/analyses", a.token, nil)
	var page struct{ Items []analysisRow }
	json.Unmarshal(b, &page)
	rows := page.Items
	if len(rows) != 1 || rows[0].Version != v {
		t.Fatalf("want one version %d, got %s", v, b)
	}
}

func TestIdempotencyKeyCreatesOneJob(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)
	post := func(key string) (int, string, string) {
		req, _ := http.NewRequest("POST", a.srv.URL+"/api/projects/"+a.pid+"/analyses", nil)
		req.Header.Set("Authorization", "Bearer "+a.token)
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("Idempotent-Replay")
	}
	c1, b1, r1 := post("k-1")
	c2, b2, r2 := post("k-1")
	if c1 != 202 || c2 != 202 || b1 != b2 || r1 != "" || r2 != "true" {
		t.Fatalf("first %d %q %q, second %d %q %q", c1, b1, r1, c2, b2, r2)
	}
	a.waitRun(1, "done")
	// a new key is a new request; the run is done a moment before its job is, so 409 means "not yet"
	var c3 int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if c3, _, _ = post("k-2"); c3 != 409 {
			break
		}
	}
	if c3 != 202 {
		t.Fatalf("new key: %d", c3)
	}
	_, b := a.do("GET", "/api/projects/"+a.pid+"/analyses", a.token, nil)
	var page struct{ Items []analysisRow }
	json.Unmarshal(b, &page)
	rows := page.Items
	if len(rows) != 2 {
		t.Fatalf("want 2 runs, got %s", b)
	}
}

func TestDeadJobCanBeRetriedAndFinishes(t *testing.T) {
	a := newAnalysisEnv(t, 0, false) // no fixtures: attempts run out
	jobID, v := a.analyze()
	a.waitRun(v, "failed")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, st, _ := a.st.EventsAfter(context.Background(), jobID, 0); st == "dead" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, st, _ := a.st.EventsAfter(context.Background(), jobID, 0); st != "dead" {
		t.Fatalf("job status %q, want dead", st)
	}
	a.installFixtures(500, nil)
	if code, b := a.do("POST", "/api/jobs/"+jobID+"/retry", a.token, nil); code != 204 {
		t.Fatalf("retry %d %s", code, b)
	}
	a.waitRun(v, "done")
	if code, _ := a.do("POST", "/api/jobs/"+jobID+"/retry", a.token, nil); code != 409 {
		t.Fatalf("retrying a finished job: %d", code)
	}
}

// Stated transitions are saved with the run, and the prototype derived from the model plays
// "Requester creates, Approver approves" while the Storekeeper is blocked with a source quote.
func TestPrototypeFromTheSampleRun(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)
	a.analyze()
	a.waitRun(1, "done")
	code, b := a.do("GET", "/api/projects/"+a.pid+"/prototype", a.token, nil)
	if code != 200 {
		t.Fatalf("prototype %d %s", code, b)
	}
	var p struct {
		Note      string
		Machines  []struct{ Transitions []struct{ Status string } }
		Scenarios []struct {
			Name  string
			Steps []struct {
				Action, Role string
				Roles        map[string]struct {
					Allowed  bool
					Evidence *struct{ Quote string }
				}
			}
		}
	}
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Note, "not real behavior") || len(p.Scenarios) == 0 {
		t.Fatalf("prototype: %s", b)
	}
	if len(p.Machines) != 1 || len(p.Machines[0].Transitions) != 2 || p.Machines[0].Transitions[0].Status != "stated" {
		t.Fatalf("the PO sample states two transitions (saved with the run): %s", b)
	}
	steps := p.Scenarios[0].Steps
	if steps[0].Action != "Create" || steps[0].Role != "Requester" {
		t.Fatalf("a named role, not Admin, creates it: %+v", steps[0])
	}
	last := steps[len(steps)-1]
	if last.Action != "Approve" || last.Role != "Approver" || !last.Roles["Approver"].Allowed {
		t.Fatalf("last step: %+v", last)
	}
	if v := last.Roles["Storekeeper"]; v.Allowed || v.Evidence == nil || v.Evidence.Quote == "" {
		t.Fatalf("Storekeeper must be blocked with a quote: %+v", v)
	}
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/prototype", "bad-token", nil); code != 401 {
		t.Fatalf("unauthenticated: %d", code)
	}
}
