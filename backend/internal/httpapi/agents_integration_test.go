//go:build integration

package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"blueprint/internal/agents"
	"blueprint/internal/llm"
)

func tcall(name, args string) llm.Step {
	return llm.Step{Resp: llm.Response{ToolCalls: []llm.ToolCall{{ID: "1", Name: name, Args: json.RawMessage(args)}}, Usage: llm.Usage{InputTokens: 50, OutputTokens: 10}}}
}

func tsay(text string) llm.Step {
	return llm.Step{Resp: llm.Response{Text: text, Usage: llm.Usage{InputTokens: 60, OutputTokens: 20}}}
}

func final(md string, citations ...string) string {
	var cs []string
	for _, c := range citations {
		cs = append(cs, fmt.Sprintf(`{"type":"entity","id":%q}`, c))
	}
	return fmt.Sprintf(`{"answer_markdown":%q,"citations":[%s],"assumptions":[]}`, md, strings.Join(cs, ","))
}

// sseData returns the raw "data:" payloads of every event of a finished stream, by event type.
func sseData(t *testing.T, url, token string) map[string][]string {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string][]string{}
	var typ string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			typ = v
		}
		if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			out[typ] = append(out[typ], v)
		}
	}
	return out
}

type runView struct {
	ID, Agent, Question, Status, Error string
	JobID                              string `json:"job_id"`
	Version                            int
	Answer                             struct {
		AnswerMarkdown string `json:"answer_markdown"`
		Citations      []struct{ Type, ID string }
		Assumptions    []string
		Partial        bool
	}
	TokensIn     int64    `json:"tokens_in"`
	TokensOut    int64    `json:"tokens_out"`
	SkillsLoaded []string `json:"skills_loaded"`
}

func (a *analysisEnv) ask(agent, question string) string {
	a.t.Helper()
	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/"+agent+"/ask", a.token, map[string]any{"question": question})
	if code != 202 {
		a.t.Fatalf("ask %d %s", code, b)
	}
	var r struct {
		RunID string `json:"run_id"`
	}
	json.Unmarshal(b, &r)
	return r.RunID
}

func (a *analysisEnv) waitAgentRun(id, want string) runView {
	a.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, b := a.do("GET", "/api/agent-runs/"+id, a.token, nil)
		var v runView
		if code == 200 && json.Unmarshal(b, &v) == nil && v.Status == want {
			return v
		}
		time.Sleep(25 * time.Millisecond)
	}
	a.t.Fatalf("agent run %s never reached %q", id, want)
	return runView{}
}

// analyzed returns an env whose project already has a finished model (version 1).
func analyzed(t *testing.T, arts ...agents.Artifact) *analysisEnv {
	a := newAnalysisEnv(t, 0, true, arts...)
	_, v := a.analyze()
	a.waitRun(v, "done")
	return a
}

func (a *analysisEnv) model() (vendorID string, evidenceID string) {
	a.t.Helper()
	_, b := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
	var m struct {
		Entities []struct {
			ID, Name string
			Evidence []struct{ ID string }
		}
	}
	json.Unmarshal(b, &m)
	for _, e := range m.Entities {
		if e.Name == "Vendor" {
			return e.ID, e.Evidence[0].ID
		}
	}
	a.t.Fatal("no Vendor in model")
	return "", ""
}

func TestCountingQuestionEqualsTheSQLCountEvenWhenTheModelGuesses(t *testing.T) {
	a := analyzed(t)
	_, b := a.do("GET", "/api/projects/"+a.pid+"/model/entities/count", a.token, nil)
	var sql struct{ Count int }
	json.Unmarshal(b, &sql)
	if sql.Count != 7 {
		t.Fatalf("sql count %d", sql.Count)
	}
	// the scripted model answers from "memory" both times and never calls a tool
	a.agentFake.Script(tsay(final("There are 99 entities.")), tsay(final("Surely 99 entities.")))
	id := a.ask("backend", "Please tell me how many entities there are in this model.")
	run := a.waitAgentRun(id, "done")
	want := fmt.Sprintf("There are %d entities", sql.Count)
	if !strings.Contains(run.Answer.AnswerMarkdown, want) || strings.Contains(run.Answer.AnswerMarkdown, "99") {
		t.Fatalf("answer %q, want it to say %q", run.Answer.AnswerMarkdown, want)
	}
	if run.Version != 1 || run.Agent != "backend" || run.TokensIn == 0 || run.TokensOut == 0 || run.JobID == "" {
		t.Fatalf("run %+v", run)
	}
}

func TestSSEShowsToolCallsInOrderAndEndsWithDone(t *testing.T) {
	a := analyzed(t)
	a.agentFake.Script(tcall("list_roles", `{}`), tcall("count_items", `{"kind":"screens"}`), tsay(final("There are 6 screens.")))
	id := a.ask("frontend", "Please tell me how many screens there are.")
	events := readSSE(t, a.srv.URL+"/api/agent-runs/"+id+"/events", a.token, "")
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, strings.SplitN(e, ":", 2)[1])
	}
	if got, want := strings.Join(kinds, " "), "log tool_call tool_result tool_call tool_result done"; got != want {
		t.Fatalf("events %q, want %q", got, want)
	}
	run := a.waitAgentRun(id, "done")
	if run.Answer.AnswerMarkdown != "There are 6 screens." {
		t.Fatalf("%+v", run.Answer)
	}
	// resume after the first tool_result
	resumed := readSSE(t, a.srv.URL+"/api/agent-runs/"+id+"/events", a.token, strings.SplitN(events[2], ":", 2)[0])
	if len(resumed) != len(events)-3 {
		t.Fatalf("resume: %v", resumed)
	}
}

func TestAnswerCitationsAreCheckedAgainstTheStoredModel(t *testing.T) {
	a := analyzed(t)
	vendorID, _ := a.model()
	a.agentFake.Script(tcall("get_entity", `{"name":"Supplier"}`),
		tsay(final("Vendor (also called Supplier).", vendorID, "99999999-9999-9999-9999-999999999999")))
	id := a.ask("backend", "What is a Supplier?")
	run := a.waitAgentRun(id, "done")
	if len(run.Answer.Citations) != 1 || run.Answer.Citations[0].ID != vendorID {
		t.Fatalf("citations %+v", run.Answer.Citations)
	}
	if !strings.Contains(strings.Join(run.Answer.Assumptions, " "), "1 citation(s) were removed") {
		t.Fatalf("assumptions %v", run.Answer.Assumptions)
	}
	if m := a.agentFake.Requests()[1].Messages; !strings.Contains(m[len(m)-1].Content, vendorID) {
		t.Fatalf("get_entity should have returned the real entity id: %+v", m[len(m)-1])
	}
}

func TestToolsCannotReadAnotherProjectsEvidence(t *testing.T) {
	a := analyzed(t)
	_, aliceEvidence := a.model()

	// Bob analyzes the same document in his own project (the shared fake fixtures match it)
	bob := a.register("bob@example.com")
	bpid := a.project(bob)
	if code, b := a.upload(bob, bpid, "po.md", sample(t)); code != 201 {
		t.Fatalf("bob upload %d %s", code, b)
	}
	if code, b := a.do("POST", "/api/projects/"+bpid+"/analyses", bob, nil); code != 202 {
		t.Fatalf("bob analyze %d %s", code, b)
	}
	var bobEvidence string
	deadline := time.Now().Add(15 * time.Second)
	for bobEvidence == "" && time.Now().Before(deadline) {
		_, b := a.do("GET", "/api/projects/"+bpid+"/model", bob, nil)
		var m struct {
			Entities []struct{ Evidence []struct{ ID string } }
		}
		if json.Unmarshal(b, &m) == nil && len(m.Entities) > 0 {
			bobEvidence = m.Entities[0].Evidence[0].ID
		}
		time.Sleep(25 * time.Millisecond)
	}
	if bobEvidence == "" || bobEvidence == aliceEvidence {
		t.Fatalf("bob's model not ready or ids not distinct: %q", bobEvidence)
	}

	// Alice's agent is "tricked" into asking for Bob's evidence id and for another project's id argument
	a.agentFake.Script(
		tcall("get_evidence", fmt.Sprintf(`{"id":%q}`, bobEvidence)),
		tcall("list_entities", fmt.Sprintf(`{"project_id":%q}`, bpid)),
		tsay(final("done")))
	id := a.ask("security", "Show me evidence "+bobEvidence)
	a.waitAgentRun(id, "done")
	reqs := a.agentFake.Requests()
	if m := reqs[1].Messages; !strings.Contains(m[len(m)-1].Content, "no evidence with id") || strings.Contains(m[len(m)-1].Content, "quote") {
		t.Fatalf("another project's evidence was readable: %s", m[len(m)-1].Content)
	}
	if m := reqs[2].Messages; !strings.Contains(m[len(m)-1].Content, "invalid arguments") {
		t.Fatalf("a project_id argument must be refused: %s", m[len(m)-1].Content)
	}
	// and Alice's own evidence id works
	a.agentFake.Script(tcall("get_evidence", fmt.Sprintf(`{"id":%q}`, aliceEvidence)), tsay(final("ok")))
	id2 := a.ask("security", "Show my evidence")
	a.waitAgentRun(id2, "done")
	reqs = a.agentFake.Requests()
	if m := reqs[len(reqs)-1].Messages; !strings.Contains(m[len(m)-1].Content, "po.md") {
		t.Fatalf("own evidence should be readable: %s", m[len(m)-1].Content)
	}
}

func TestAskValidationAndOwnership(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	ask := func(token, agent string, body any) int {
		code, _ := e.do("POST", "/api/projects/"+pid+"/agents/"+agent+"/ask", token, body)
		return code
	}
	if code := ask(tok, "backend", map[string]any{"question": "hi"}); code != 409 {
		t.Fatalf("no model yet: %d, want 409", code)
	}
	if code := ask(tok, "backend", map[string]any{"question": "   "}); code != 400 {
		t.Fatalf("blank question: %d", code)
	}
	if code := ask(tok, "backend", map[string]any{"question": strings.Repeat("x", 2001)}); code != 400 {
		t.Fatalf("long question: %d", code)
	}
	if code := ask(tok, "backend", map[string]any{"question": "hi", "extra": 1}); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
	if code := ask(tok, "wizard", map[string]any{"question": "hi"}); code != 404 {
		t.Fatalf("unknown agent: %d", code)
	}
	bob := e.register("bob@example.com")
	if code := ask(bob, "backend", map[string]any{"question": "hi"}); code != 404 {
		t.Fatalf("other user's project: %d", code)
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/agents/run-all", bob, nil); code != 404 {
		t.Fatalf("run-all on other user's project: %d", code)
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/agents/run-all", tok, nil); code != 409 {
		t.Fatalf("run-all without a model: %d", code)
	}
	if code, b := e.do("GET", "/api/projects/"+pid+"/artifacts", tok, nil); code != 200 || strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("artifacts before any model: %d %s", code, b)
	}
}

func TestAgentRunsAndArtifactsAreOwnerScoped(t *testing.T) {
	good := agents.Artifact{Kind: "demo", Generate: func(context.Context, agents.Deps) ([]agents.Output, error) {
		return []agents.Output{{Content: json.RawMessage(`{"ok":true}`)}}, nil
	}}
	a := analyzed(t, good)
	a.agentFake.Script(tsay(final("hello")))
	id := a.ask("backend", "Say hello")
	a.waitAgentRun(id, "done")
	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/run-all", a.token, nil)
	var ra struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(b, &ra)
	if code != 202 {
		t.Fatalf("run-all %d %s", code, b)
	}
	readSSE(t, a.srv.URL+"/api/jobs/"+ra.JobID+"/events", a.token, "")
	_, b = a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil)
	var arts []struct{ ID string }
	json.Unmarshal(b, &arts)
	if len(arts) != 1 {
		t.Fatalf("artifacts %s", b)
	}

	bob := a.register("bob@example.com")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/agent-runs/" + id},
		{"GET", "/api/agent-runs/" + id + "/events"},
		{"GET", "/api/projects/" + a.pid + "/artifacts"},
		{"GET", "/api/artifacts/" + arts[0].ID},
		{"GET", "/api/jobs/" + ra.JobID + "/events"},
	} {
		if code, _ := a.do(c.method, c.path, bob, nil); code != 404 {
			t.Errorf("%s %s as another user: %d, want 404", c.method, c.path, code)
		}
	}
	if code, _ := a.do("GET", "/api/artifacts/"+arts[0].ID, a.token, nil); code != 200 {
		t.Errorf("owner lost access: %d", code)
	}
	if code, _ := a.do("GET", "/api/artifacts/not-a-uuid", a.token, nil); code != 404 {
		t.Errorf("bad id: %d", code)
	}
}

func TestRunAllWithOneFailingArtifactStillCompletesTheOthers(t *testing.T) {
	out := func(names ...string) func(context.Context, agents.Deps) ([]agents.Output, error) {
		return func(_ context.Context, d agents.Deps) ([]agents.Output, error) {
			if d.ProjectID == "" || d.RunID == "" || d.Tools == nil {
				return nil, errors.New("deps not bound")
			}
			var o []agents.Output
			for _, n := range names {
				o = append(o, agents.Output{Name: n, Content: json.RawMessage(fmt.Sprintf(`{"name":%q}`, n))})
			}
			return o, nil
		}
	}
	arts := []agents.Artifact{
		{Kind: "first", Generate: out("")},
		{Kind: "broken", Generate: func(context.Context, agents.Deps) ([]agents.Output, error) {
			return nil, errors.New("generator exploded")
		}},
		{Kind: "per_screen", Generate: out("Dashboard", "VendorMaster")},
		{Kind: "panics", Generate: func(context.Context, agents.Deps) ([]agents.Output, error) { panic("boom") }},
		{Kind: "bad_json", Generate: func(context.Context, agents.Deps) ([]agents.Output, error) {
			return []agents.Output{{Content: json.RawMessage(`{not json`)}}, nil
		}},
	}
	a := analyzed(t, arts...)
	var lastJob string
	run := func() []string {
		code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/run-all", a.token, nil)
		var r struct {
			JobID   string `json:"job_id"`
			Version int
		}
		json.Unmarshal(b, &r)
		if code != 202 || r.Version != 1 {
			t.Fatalf("run-all %d %s", code, b)
		}
		lastJob = r.JobID
		return readSSE(t, a.srv.URL+"/api/jobs/"+r.JobID+"/events", a.token, "")
	}
	events := run()
	failures := strings.Join(sseData(t, a.srv.URL+"/api/jobs/"+lastJob+"/events", a.token)["artifact_failed"], "\n")
	count := func(kind string) (n int) {
		for _, e := range events {
			if strings.HasSuffix(e, ":"+kind) {
				n++
			}
		}
		return
	}
	if count("artifact_done") != 2 || count("artifact_failed") != 3 || !strings.HasSuffix(events[len(events)-1], ":done") {
		t.Fatalf("events: %v", events)
	}
	_, b := a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil)
	var list []struct {
		ID, Agent, Kind, Name string
		Version               int
	}
	json.Unmarshal(b, &list)
	var got []string
	for _, x := range list {
		got = append(got, x.Agent+"/"+x.Kind+"/"+x.Name)
		if x.Version != 1 {
			t.Errorf("artifact %s is not tied to model version 1", x.Kind)
		}
	}
	if strings.Join(got, " ") != "backend/first/ backend/per_screen/Dashboard backend/per_screen/VendorMaster" {
		t.Fatalf("stored artifacts: %v", got)
	}
	// the failures are reported with their messages
	for _, want := range []string{"generator exploded", "panicked", "invalid JSON", `"kind": "broken"`, `"agent": "backend"`} {
		if !strings.Contains(failures, want) {
			t.Errorf("failure %q not reported in:\n%s", want, failures)
		}
	}
	// running it again replaces rather than duplicates
	run()
	_, b = a.do("GET", "/api/projects/"+a.pid+"/artifacts?version=1", a.token, nil)
	var again []struct{ ID string }
	json.Unmarshal(b, &again)
	if len(again) != 3 {
		t.Fatalf("second run-all duplicated artifacts: %s", b)
	}
	if code, b := a.do("GET", "/api/artifacts/"+list[0].ID, a.token, nil); code != 200 || !strings.Contains(string(b), `"content"`) {
		t.Fatalf("artifact content: %d %s", code, b)
	}
}

func TestRunAllFailsTheJobOnlyWhenEveryArtifactFails(t *testing.T) {
	bad := func(kind string) agents.Artifact {
		return agents.Artifact{Kind: kind, Generate: func(context.Context, agents.Deps) ([]agents.Output, error) { return nil, errors.New("nope") }}
	}
	a := analyzed(t, bad("a"), bad("b"))
	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/run-all", a.token, nil)
	var r struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(b, &r)
	if code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	events := readSSE(t, a.srv.URL+"/api/jobs/"+r.JobID+"/events", a.token, "")
	if !strings.HasSuffix(events[len(events)-1], ":error") {
		t.Fatalf("events: %v", events)
	}
	if _, b := a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil); strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("artifacts: %s", b)
	}
}

// The count rule is only as good as the SQL behind the count tools, so run every query of the
// tools against Postgres and compare it with the model document the same database returns.
func TestToolSQLMatchesThePersistedModel(t *testing.T) {
	a := analyzed(t)
	ctx := context.Background()
	owner := a.userID()
	runID, _, err := a.st.ResolveRun(ctx, owner, a.pid, 0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.st.ModelJSONRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Modules       []map[string]any
		Entities      []map[string]any
		Relationships []map[string]any
		Roles         []map[string]any
		Screens       []map[string]any
		Permissions   []map[string]any
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	fields := 0
	for _, e := range m.Entities {
		fields += len(e["fields"].([]any))
	}
	want := map[string]int{"entities": len(m.Entities), "modules": len(m.Modules), "relationships": len(m.Relationships),
		"roles": len(m.Roles), "screens": len(m.Screens), "permissions": len(m.Permissions), "fields": fields}
	if want["entities"] != 7 || want["roles"] != 5 || want["screens"] != 6 || want["modules"] != 2 || want["relationships"] != 6 || want["permissions"] != 7 || fields == 0 {
		t.Fatalf("unexpected persisted model sizes: %v", want)
	}
	for kind, n := range want {
		got, ok, err := a.st.CountItems(ctx, runID, kind, "", "")
		if err != nil || !ok || got != n {
			t.Errorf("CountItems(%s) = %d ok=%v err=%v, want %d", kind, got, ok, err, n)
		}
		if got, ok, err := a.st.CountItems(ctx, runID, kind, "", "assumed"); err != nil || !ok || got != 0 {
			t.Errorf("CountItems(%s, assumed) = %d ok=%v err=%v, want 0 for the clean sample", kind, got, ok, err)
		}
		if got, ok, err := a.st.CountItems(ctx, runID, kind, "", "stated"); err != nil || !ok || got != n {
			t.Errorf("CountItems(%s, stated) = %d ok=%v err=%v, want %d", kind, got, ok, err, n)
		}
	}
	// module filters: any letter case, and unsupported kinds are refused rather than ignored
	for _, mod := range []string{"Procurement", "procurement", "PROCUREMENT"} {
		if n, ok, err := a.st.CountItems(ctx, runID, "entities", mod, ""); err != nil || !ok || n != 5 {
			t.Errorf("entities in %q = %d ok=%v err=%v, want 5", mod, n, ok, err)
		}
	}
	if n, _, _ := a.st.CountItems(ctx, runID, "entities", "inventory", ""); n != 2 {
		t.Errorf("entities in inventory = %d, want 2", n)
	}
	// screens get their module from their entity: the Dashboard has none, GoodsReceiptForm is Inventory
	for mod, wantN := range map[string]int{"Procurement": 4, "inventory": 1} {
		derived := 0
		for _, sc := range m.Screens {
			if mm, _ := sc["module"].(string); strings.EqualFold(mm, mod) {
				derived++
			}
		}
		if n, _, _ := a.st.CountItems(ctx, runID, "screens", mod, ""); n != wantN || derived != wantN {
			t.Errorf("screens in %s: sql=%d model document=%d, want %d", mod, n, derived, wantN)
		}
	}
	if n, _, _ := a.st.CountItems(ctx, runID, "entities", "NoSuchModule", ""); n != 0 {
		t.Errorf("unknown module = %d, want 0", n)
	}
	if _, ok, _ := a.st.CountItems(ctx, runID, "roles", "Procurement", ""); ok {
		t.Error("a module filter on roles must be refused")
	}
	if _, ok, _ := a.st.CountItems(ctx, runID, "users", "", ""); ok {
		t.Error("unknown kinds must be refused")
	}

	// full-text search over the real chunks
	hits, err := a.st.SearchChunks(ctx, a.pid, "vendor code", 5)
	if err != nil || len(hits) == 0 || hits[0].Document != "po.md" || !strings.Contains(strings.ToLower(hits[0].Snippet), "vendor") {
		t.Fatalf("search: %+v %v", hits, err)
	}
	if hits, err := a.st.SearchChunks(ctx, a.pid, `"unbalanced quote OR (`, 5); err != nil || len(hits) != 0 {
		t.Fatalf("arbitrary user text must not break the query: %v %v", hits, err)
	}
	if hits, _ := a.st.SearchChunks(ctx, "00000000-0000-0000-0000-000000000000", "vendor", 5); len(hits) != 0 {
		t.Fatalf("search leaked across projects: %+v", hits)
	}

	// every citation type resolves for real ids, and only within its own model version
	ids := map[string]string{
		"entity":   m.Entities[0]["id"].(string),
		"field":    m.Entities[0]["fields"].([]any)[0].(map[string]any)["id"].(string),
		"screen":   m.Screens[0]["id"].(string),
		"role":     m.Roles[0]["id"].(string),
		"evidence": m.Entities[0]["evidence"].([]any)[0].(map[string]any)["id"].(string),
	}
	for typ, id := range ids {
		if ok, err := a.st.CitationExists(ctx, runID, typ, id); err != nil || !ok {
			t.Errorf("CitationExists(%s) = %v %v, want true", typ, ok, err)
		}
		if ok, _ := a.st.CitationExists(ctx, runID, "role", id); ok && typ != "role" {
			t.Errorf("a %s id must not pass as a role", typ)
		}
	}
	if ok, _ := a.st.CitationExists(ctx, runID, "entity", "99999999-9999-9999-9999-999999999999"); ok {
		t.Error("unknown id accepted")
	}
	_, v2 := a.analyze()
	a.waitRun(v2, "done")
	run2, _, _ := a.st.ResolveRun(ctx, owner, a.pid, v2)
	if ok, _ := a.st.CitationExists(ctx, run2, "entity", ids["entity"]); ok {
		t.Error("an id from model version 1 must not be citable in version 2")
	}
	if _, err := a.st.EvidenceInRun(ctx, run2, ids["evidence"]); err == nil {
		t.Error("evidence from version 1 must not be readable in version 2")
	}
}

func TestCountQuestionWithAnyLetterCaseOfTheModuleStillMatchesSQL(t *testing.T) {
	a := analyzed(t)
	a.agentFake.Script(tcall("count_entities", `{"module":"procurement"}`), tsay(final("Procurement has 5 entities.")))
	id := a.ask("architecture", "How many entities are in the procurement module?")
	run := a.waitAgentRun(id, "done")
	if run.Answer.AnswerMarkdown != "Procurement has 5 entities." || len(run.Answer.Assumptions) != 0 {
		t.Fatalf("a correct answer must not be overwritten: %+v", run.Answer)
	}
}

func TestLoadedSkillsArePersistedAndStreamed(t *testing.T) {
	a := analyzed(t)
	a.agentFake.Script(tcall("load_skill", `{"name":"go-folder-conventions"}`), tcall("load_skill", `{"name":"ui-spec-guidelines"}`), tsay(final("Use one package per module.")))
	id := a.ask("backend", "Propose a folder structure")
	run := a.waitAgentRun(id, "done")
	if len(run.SkillsLoaded) != 1 || run.SkillsLoaded[0] != "go-folder-conventions" {
		t.Fatalf("skills_loaded %v (the frontend skill must be refused for the backend agent)", run.SkillsLoaded)
	}
	if ev := sseData(t, a.srv.URL+"/api/agent-runs/"+id+"/events", a.token); len(ev["skill_loaded"]) != 1 {
		t.Fatalf("events %v", ev)
	}
}

func TestAskAsRoleHidesThatRolesRestrictedFieldsFromTheAgent(t *testing.T) {
	a := analyzed(t)
	seen := func(role string) string {
		a.agentFake.Script(tcall("get_entity", `{"name":"PurchaseOrderLine"}`), tsay(final("ok")))
		before := len(a.agentFake.Requests())
		body := map[string]any{"question": "Describe the purchase order line.", "as_role": role}
		code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/backend/ask", a.token, body)
		if code != 202 {
			t.Fatalf("ask %d %s", code, b)
		}
		var r struct {
			RunID string `json:"run_id"`
		}
		json.Unmarshal(b, &r)
		a.waitAgentRun(r.RunID, "done")
		var all strings.Builder
		for _, req := range a.agentFake.Requests()[before:] {
			for _, m := range req.Messages {
				all.WriteString(m.Content)
			}
		}
		return all.String()
	}
	if s := seen("Storekeeper"); strings.Contains(s, "unitPrice") || !strings.Contains(s, "quantity") {
		t.Errorf("Storekeeper must not be shown unitPrice (but other fields stay): %.800s", s)
	}
	if s := seen(""); !strings.Contains(s, "unitPrice") {
		t.Errorf("without a role the whole entity is shown: %.800s", s)
	}
}

func TestAskAutoRoutesAndRecordsTheAgent(t *testing.T) {
	a := analyzed(t)
	a.agentFake.Script(tsay(final("It is a form.")), tsay(final("Seven.")))
	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/auto/ask", a.token, map[string]any{"question": "Show me the PO form"})
	if code != 202 {
		t.Fatalf("ask %d %s", code, b)
	}
	var r struct {
		RunID string `json:"run_id"`
		Agent string `json:"agent"`
	}
	json.Unmarshal(b, &r)
	if r.Agent != "frontend" {
		t.Fatalf("routed to %q", r.Agent)
	}
	if run := a.waitAgentRun(r.RunID, "done"); run.Agent != "frontend" {
		t.Fatalf("stored agent %q", run.Agent)
	}
	// no keyword: the selected lens decides
	code, b = a.do("POST", "/api/projects/"+a.pid+"/agents/auto/ask", a.token, map[string]any{"question": "tell me more", "lens": "risks"})
	json.Unmarshal(b, &r)
	if code != 202 || r.Agent != "security" {
		t.Fatalf("lens routing %d %s", code, b)
	}
}

// A Security question used to end as "I could not finish this answer" when nobody had run "Run all agents":
// find_artifact said "none found". Now the findings are made on the spot from the rule engine and given to the agent up front.
func TestSecurityQuestionWithoutRunAllMakesTheFindingsAndAnswers(t *testing.T) {
	a := analyzed(t)
	a.agentFake.Script(tcall("find_artifact", `{"kind":"security_findings"}`), tsay(final("The design has gaps; see the findings table.")))
	id := a.ask("security", "What are the main security risks in the design?")
	run := a.waitAgentRun(id, "done")
	if run.Answer.Partial || !strings.Contains(run.Answer.AnswerMarkdown, "findings") {
		t.Fatalf("answer: %+v", run.Answer)
	}
	if len(run.SkillsLoaded) != 1 || run.SkillsLoaded[0] != "security-review-checklist" {
		t.Fatalf("the checklist is preloaded: %v", run.SkillsLoaded)
	}
	reqs := a.agentFake.Requests()
	first := reqs[0].Messages[0].Content
	if !strings.Contains(first, "Preloaded context") || !strings.Contains(first, "Security findings artifact id") || !strings.Contains(first, "Question: What are the main") {
		t.Fatalf("first message: %s", first)
	}
	code, b := a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil)
	if code != 200 || !strings.Contains(string(b), "security_findings") {
		t.Fatalf("the findings artifact must now exist: %d %s", code, b)
	}
}
