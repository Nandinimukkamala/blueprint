//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"blueprint/internal/agents"
	"blueprint/internal/llm"
)

// realArtifacts are the built-in backend and architecture artifacts; the endpoints
// artifact always runs before the module summary so the scripted fake answers the right call.
func realArtifacts() []agents.Artifact {
	var arts []agents.Artifact
	for _, name := range []string{"backend", "architecture"} {
		ag, _ := agents.Default().Agent(name)
		arts = append(arts, ag.Artifacts...)
	}
	endpointsDone := make(chan struct{})
	for i, a := range arts {
		gen := a.Generate
		switch a.Kind {
		case "endpoints":
			arts[i].Generate = func(ctx context.Context, d agents.Deps) ([]agents.Output, error) {
				defer close(endpointsDone)
				return gen(ctx, d)
			}
		case "module_summary":
			arts[i].Generate = func(ctx context.Context, d agents.Deps) ([]agents.Output, error) {
				select {
				case <-endpointsDone:
				case <-ctx.Done():
				}
				return gen(ctx, d)
			}
		}
	}
	return arts
}

func TestRunAllBuildsEveryBackendAndArchitectureArtifactAndTheDDLRuns(t *testing.T) {
	a := analyzed(t, realArtifacts()...)
	a.agentFake.Script(
		tsay(`{"actions":[{"entity":"PurchaseOrder","name":"submit","description":"Send for approval","permission_action":"approve"},{"entity":"Spaceship","name":"launch","description":"x"}]}`),
		tsay(`{"modules":[{"name":"procurement","description":"Buying things from vendors."},{"name":"Nowhere","description":"ignored"}]}`),
	)
	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/run-all", a.token, nil)
	var ra struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(b, &ra)
	if code != 202 {
		t.Fatalf("run-all %d %s", code, b)
	}
	events := readSSE(t, a.srv.URL+"/api/jobs/"+ra.JobID+"/events", a.token, "")
	if !strings.HasSuffix(events[len(events)-1], ":done") {
		t.Fatalf("events: %v", events)
	}
	for _, e := range events {
		if strings.HasSuffix(e, ":artifact_failed") {
			t.Fatalf("an artifact failed: %v", sseData(t, a.srv.URL+"/api/jobs/"+ra.JobID+"/events", a.token)["artifact_failed"])
		}
	}
	_, b = a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil)
	var list []struct {
		ID, Kind, Name string
		Version        int
	}
	json.Unmarshal(b, &list)
	byKey := map[string]string{}
	for _, x := range list {
		if x.Version != 1 {
			t.Errorf("%s is not tied to model version 1", x.Kind)
		}
		byKey[x.Kind+"/"+x.Name] = x.ID
	}
	for _, k := range []string{"entity_catalog/", "er_diagram/", "ddl/", "endpoints/", "folder_tree/go", "folder_tree/spring_boot", "module_diagram/", "module_summary/"} {
		if byKey[k] == "" {
			t.Errorf("artifact %s missing; have %v", k, byKey)
		}
	}
	get := func(key string) string {
		_, b := a.do("GET", "/api/artifacts/"+byKey[key], a.token, nil)
		return string(b)
	}

	// the AI's unknown-entity action was dropped with a warning, the valid one kept
	ep := get("endpoints/")
	if !strings.Contains(ep, "/purchase-orders/{id}/submit") || strings.Contains(ep, "spaceship") || !strings.Contains(ep, "unknown entity") {
		t.Errorf("endpoints: %s", ep)
	}
	if ms := get("module_summary/"); !strings.Contains(ms, "Buying things from vendors.") || !strings.Contains(ms, `"ai"`) || !strings.Contains(ms, "ignored description") {
		t.Errorf("module summary: %s", ms)
	}
	if cat := get("entity_catalog/"); !strings.Contains(cat, `"total":7`) && !strings.Contains(cat, `"total": 7`) {
		t.Errorf("catalog total: %.300s", cat)
	}

	// the stored DDL runs on a real Postgres (in a scratch schema that is rolled back)
	var art struct {
		Content struct {
			SQL    string   `json:"sql"`
			Tables []string `json:"tables"`
		}
	}
	if err := json.Unmarshal([]byte(get("ddl/")), &art); err != nil || art.Content.SQL == "" {
		t.Fatalf("ddl artifact: %v", err)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `create schema ddl_check; set local search_path = ddl_check`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, art.Content.SQL); err != nil {
		t.Fatalf("generated DDL failed: %v\n%s", err, art.Content.SQL)
	}
	var tables, fks int
	if err := tx.QueryRow(ctx, `select (select count(*) from information_schema.tables where table_schema='ddl_check'),
		(select count(*) from information_schema.table_constraints where table_schema='ddl_check' and constraint_type='FOREIGN KEY')`).Scan(&tables, &fks); err != nil {
		t.Fatal(err)
	}
	if tables != len(art.Content.Tables) || tables < 7 || fks < 5 {
		t.Errorf("tables=%d (listed %d) fks=%d", tables, len(art.Content.Tables), fks)
	}
}

// frontendSecurityArtifacts are the built-in frontend and security artifacts; the security
// review runs after the UI specs so the scripted fake answers the right calls.
func frontendSecurityArtifacts() []agents.Artifact {
	var arts []agents.Artifact
	for _, name := range []string{"frontend", "security"} {
		ag, _ := agents.Default().Agent(name)
		arts = append(arts, ag.Artifacts...)
	}
	uiDone := make(chan struct{})
	for i, a := range arts {
		gen := a.Generate
		switch a.Kind {
		case "ui_spec":
			arts[i].Generate = func(ctx context.Context, d agents.Deps) ([]agents.Output, error) {
				defer close(uiDone)
				return gen(ctx, d)
			}
		case "security_findings":
			arts[i].Generate = func(ctx context.Context, d agents.Deps) ([]agents.Output, error) {
				select {
				case <-uiDone:
				case <-ctx.Done():
				}
				return gen(ctx, d)
			}
		}
	}
	return arts
}

func TestRunAllBuildsUISpecsAndSecurityFindingsFromTheRealModelAndDocuments(t *testing.T) {
	a := analyzed(t, frontendSecurityArtifacts()...)
	spec := `{"screen":"x","title":"Screen","layout":[{"type":"section","title":"Main","fields":[{"label":"Name","widget":"text","entity_field":"Vendor.name"},{"label":"Nope","widget":"text","entity_field":"Vendor.nope"}]}]}`
	var steps []llm.Step
	for i := 0; i < 6; i++ { // the sample has 6 screens
		steps = append(steps, tsay(spec))
	}
	// the review cites text that is not in any excerpt: the finding must be dropped
	steps = append(steps, tsay(`{"findings":[{"severity":"high","subject":"E1","message":"Something.","recommendation":"Fix.","document":"D1","quote":"this text is not in the documents"}]}`))
	a.agentFake.Script(steps...)

	code, b := a.do("POST", "/api/projects/"+a.pid+"/agents/run-all", a.token, nil)
	var ra struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(b, &ra)
	if code != 202 {
		t.Fatalf("run-all %d %s", code, b)
	}
	events := readSSE(t, a.srv.URL+"/api/jobs/"+ra.JobID+"/events", a.token, "")
	for _, e := range events {
		if strings.HasSuffix(e, ":artifact_failed") {
			t.Fatalf("an artifact failed: %v", sseData(t, a.srv.URL+"/api/jobs/"+ra.JobID+"/events", a.token)["artifact_failed"])
		}
	}
	_, b = a.do("GET", "/api/projects/"+a.pid+"/artifacts", a.token, nil)
	var list []struct {
		ID, Kind, Name string
		Version        int
	}
	json.Unmarshal(b, &list)
	ids := map[string]string{}
	uiSpecs := 0
	for _, x := range list {
		ids[x.Kind+"/"+x.Name] = x.ID
		if x.Kind == "ui_spec" {
			uiSpecs++
		}
		if x.Version != 1 {
			t.Errorf("%s is not tied to model version 1", x.Kind)
		}
	}
	if uiSpecs != 6 || ids["screen_list/"] == "" || ids["security_findings/"] == "" {
		t.Fatalf("artifacts: %v", ids)
	}
	get := func(id string) string {
		_, b := a.do("GET", "/api/artifacts/"+id, a.token, nil)
		return string(b)
	}
	if s := get(ids["ui_spec/PurchaseOrderForm"]); !strings.Contains(s, `"custom":true`) || !strings.Contains(s, `"generated_by":"ai"`) {
		t.Errorf("ui spec: %.600s", s)
	}
	sf := get(ids["security_findings/"])
	for _, want := range []string{"does not review application code", "dropped AI finding"} {
		if !strings.Contains(sf, want) && !strings.Contains(sf, strings.ReplaceAll(want, `":"`, `": "`)) {
			t.Errorf("security findings lack %q: %.1500s", want, sf)
		}
	}
	if strings.Contains(sf, `"rule":"R8"`) || strings.Contains(sf, `"rule": "R8"`) {
		t.Error("the Storekeeper price restriction is recorded as a field restriction, so R8 must not report it")
	}
	if strings.Contains(sf, `"rule":"LLM"`) || strings.Contains(sf, `"rule": "LLM"`) {
		t.Error("an AI finding with an unsupported quote was kept")
	}

	// Q&A: a security answer always carries the disclaimer, even when the model forgot it
	a.agentFake.Script(tsay(final("No findings to report.")))
	id := a.ask("security", "Any security issues?")
	if v := a.waitAgentRun(id, "done"); !strings.Contains(v.Answer.AnswerMarkdown, "does not review application code") {
		t.Errorf("answer lacks the disclaimer: %s", v.Answer.AnswerMarkdown)
	}
}
