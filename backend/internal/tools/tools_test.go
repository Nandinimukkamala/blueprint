package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"blueprint/internal/store"
)

const (
	vendorID = "11111111-1111-1111-1111-111111111111"
	itemID   = "22222222-2222-2222-2222-222222222222"
	poID     = "33333333-3333-3333-3333-333333333333"
	evID     = "44444444-4444-4444-4444-444444444444"
	foreign  = "99999999-9999-9999-9999-999999999999"
)

func testModel() json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{
	"version": 1,
	"modules": [{"id":"m1","name":"Procurement","status":"stated"},{"id":"m2","name":"Inventory","status":"stated"}],
	"entities": [
	  {"id":%q,"name":"Vendor","aliases":["Supplier"],"module":"Procurement","status":"stated","fields":[{"name":"vendorCode","status":"stated"},{"name":"email","status":"assumed"}],"evidence":[{"id":%q,"quote":"q"}]},
	  {"id":%q,"name":"Item","aliases":[],"module":"Procurement","status":"assumed","fields":[]},
	  {"id":%q,"name":"GoodsReceipt","aliases":[],"module":"Inventory","status":"stated","fields":[{"name":"receiptNumber","status":"stated"}]}],
	"relationships": [{"id":"r1","from":"Vendor","to":"GoodsReceipt","cardinality":"one_to_many","label":"","status":"stated"}],
	"roles": [{"id":"ro1","name":"Approver","status":"stated"},{"id":"ro2","name":"Admin","status":"stated"}],
	"screens": [{"id":"s1","name":"VendorMaster","kind":"list","entity":"Vendor","module":"Procurement","status":"stated"}],
	"permissions": [{"id":"p1","role":"Approver","action":"approve","subject_type":"entity","subject":"Vendor","status":"stated"}]
	}`, vendorID, evID, itemID, poID))
}

func newBox(t *testing.T) (*Toolbox, *MemReader) {
	r := &MemReader{Model: testModel(),
		Evidence: map[string]store.EvidenceInfo{evID: {ID: evID, Quote: "q", Document: "d.md"}},
		Chunks:   []store.ChunkHit{{ChunkID: "c1", Document: "d.md", Snippet: "Each vendor has a vendor code"}},
		IDs:      map[string]bool{"entity:" + vendorID: true}}
	return New(r, "project-a", "run-a", time.Second), r
}

func call(t *testing.T, tb *Toolbox, name, args string) (Result, error) {
	t.Helper()
	return tb.Call(context.Background(), name, json.RawMessage(args))
}

func TestEveryToolRejectsIdArgumentsSoNoToolCanReachAnotherProject(t *testing.T) {
	tb, _ := newBox(t)
	valid := map[string]string{"get_entity": `"name":"Vendor"`, "get_screen": `"name":"VendorMaster"`,
		"search_docs": `"query":"vendor"`, "get_evidence": `"id":"` + evID + `"`, "count_items": `"kind":"roles"`}
	for _, name := range tb.Names() {
		ok := valid[name]
		if _, err := tb.Call(context.Background(), name, json.RawMessage("{"+ok+"}")); errors.Is(err, ErrBadArgs) || errors.Is(err, ErrUnknownTool) {
			t.Fatalf("%s: baseline arguments {%s} were rejected: %v", name, ok, err)
		}
		for _, bad := range []string{"project_id", "run_id", "user_id", "project", "tenant_id"} {
			args := fmt.Sprintf(`{%q: %q}`, bad, foreign)
			if ok != "" {
				args = fmt.Sprintf(`{%s, %q: %q}`, ok, bad, foreign)
			}
			if !json.Valid([]byte(args)) {
				t.Fatalf("test bug: %s is not valid JSON", args)
			}
			if _, err := tb.Call(context.Background(), name, json.RawMessage(args)); !errors.Is(err, ErrBadArgs) {
				t.Errorf("%s accepted an extra %q argument: args=%s err=%v", name, bad, args, err)
			}
		}
	}
}

func TestArgumentValidation(t *testing.T) {
	tb, _ := newBox(t)
	tests := []struct {
		name, tool, args string
		want             error
	}{
		{"unknown tool", "drop_table", `{}`, ErrUnknownTool},
		{"missing required", "get_entity", `{}`, ErrBadArgs},
		{"wrong type", "list_entities", `{"limit":"ten"}`, ErrBadArgs},
		{"limit too big", "list_entities", `{"limit":101}`, ErrBadArgs},
		{"negative offset", "list_entities", `{"offset":-1}`, ErrBadArgs},
		{"bad enum", "list_entities", `{"status":"maybe"}`, ErrBadArgs},
		{"bad kind", "count_items", `{"kind":"users"}`, ErrBadArgs},
		{"not json", "list_roles", `{nope`, ErrBadArgs},
		{"empty args are fine", "list_roles", ``, nil},
		{"valid", "list_entities", `{"module":"Procurement","limit":5}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := call(t, tb, tt.tool, tt.args)
			if !errors.Is(err, tt.want) && !(tt.want == nil && err == nil) {
				t.Fatalf("err=%v want %v", err, tt.want)
			}
		})
	}
}

func decode(t *testing.T, res Result) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Content), &m); err != nil {
		t.Fatalf("not json: %v\n%s", err, res.Content)
	}
	return m
}

func TestListEntitiesFiltersAndPages(t *testing.T) {
	tb, _ := newBox(t)
	res, _ := call(t, tb, "list_entities", `{"module":"procurement"}`)
	if m := decode(t, res); m["total"] != float64(2) {
		t.Fatalf("module filter (case-insensitive): %v", m)
	}
	res, _ = call(t, tb, "list_entities", `{"status":"assumed"}`)
	if m := decode(t, res); m["total"] != float64(1) || m["items"].([]any)[0].(map[string]any)["name"] != "Item" {
		t.Fatalf("status filter: %v", m)
	}
	res, _ = call(t, tb, "list_entities", `{"limit":1,"offset":1}`)
	m := decode(t, res)
	if len(m["items"].([]any)) != 1 || m["more_available"] != true || m["total"] != float64(3) {
		t.Fatalf("paging: %v", m)
	}
}

func TestGetEntityByAliasAndMissing(t *testing.T) {
	tb, _ := newBox(t)
	res, err := call(t, tb, "get_entity", `{"name":"supplier"}`)
	if err != nil || decode(t, res)["name"] != "Vendor" {
		t.Fatalf("alias lookup: %v %v", res, err)
	}
	if _, err := call(t, tb, "get_entity", `{"name":"Spaceship"}`); err == nil || !strings.Contains(err.Error(), "no entity named") {
		t.Fatalf("err=%v", err)
	}
}

func TestResultsAreSizeLimited(t *testing.T) {
	var ents []string
	for i := 0; i < 200; i++ {
		ents = append(ents, fmt.Sprintf(`{"id":"e%d","name":"Entity%d","module":"M","status":"stated","aliases":[],"description":%q,"fields":[]}`, i, i, strings.Repeat("long description ", 20)))
	}
	r := &MemReader{Model: json.RawMessage(`{"entities":[` + strings.Join(ents, ",") + `]}`)}
	tb := New(r, "p", "r", time.Second)
	res, err := call(t, tb, "list_entities", `{"limit":100}`)
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, res)
	if len(res.Content) > maxResultBytes || m["truncated"] != true || m["more_available"] != true || !res.Truncated || m["total"] != float64(200) {
		t.Fatalf("size %d, truncated=%v more=%v items=%d", len(res.Content), m["truncated"], m["more_available"], len(m["items"].([]any)))
	}

	// one huge entity: evidence dropped and fields trimmed, flagged
	var fields []string
	for i := 0; i < 400; i++ {
		fields = append(fields, fmt.Sprintf(`{"name":"field%d","type":"string","status":"stated"}`, i))
	}
	r = &MemReader{Model: json.RawMessage(`{"entities":[{"id":"e","name":"Big","aliases":[],"fields":[` + strings.Join(fields, ",") + `],"evidence":[{"id":"x","quote":"q"}]}]}`)}
	res, _ = call(t, New(r, "p", "r", time.Second), "get_entity", `{"name":"Big"}`)
	if len(res.Content) > maxResultBytes || decode(t, res)["truncated"] != true {
		t.Fatalf("big entity not limited: %d bytes", len(res.Content))
	}
}

func TestCountToolsRecordResults(t *testing.T) {
	tb, _ := newBox(t)
	res, err := call(t, tb, "count_entities", `{}`)
	if err != nil || decode(t, res)["count"] != float64(3) {
		t.Fatalf("%v %v", res, err)
	}
	if _, err := call(t, tb, "count_entities", `{"module":"Procurement","status":"assumed"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, tb, "count_items", `{"kind":"roles"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, tb, "count_items", `{"kind":"roles","module":"Procurement"}`); err == nil {
		t.Fatal("module filter on roles must be refused, not silently ignored")
	}
	got := tb.Counts()
	want := []Count{{"entities", "", "", 3}, {"entities", "Procurement", "assumed", 1}, {"roles", "", "", 2}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("counts %v want %v", got, want)
	}
}

func TestEvidenceAndDocsAreScopedByTheToolbox(t *testing.T) {
	tb, _ := newBox(t)
	if _, err := call(t, tb, "get_evidence", fmt.Sprintf(`{"id":%q}`, evID)); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, tb, "get_evidence", fmt.Sprintf(`{"id":%q}`, foreign)); err == nil {
		t.Fatal("evidence from outside this model must not be readable")
	}
	res, err := call(t, tb, "search_docs", `{"query":"vendor code"}`)
	if err != nil || decode(t, res)["total"] != float64(1) {
		t.Fatalf("%v %v", res, err)
	}
}

func TestSlowToolsAreCutOffByTheTimeout(t *testing.T) {
	slow := Tool{Name: "slow", Description: "x", Schema: schema(``),
		Run: func(ctx context.Context, _ json.RawMessage) (Result, error) { <-ctx.Done(); return Result{}, ctx.Err() }}
	tb := New(&MemReader{Model: testModel()}, "p", "r", 50*time.Millisecond, slow)
	start := time.Now()
	_, err := call(t, tb, "slow", `{}`)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}

func TestDefsSkipUnknownNames(t *testing.T) {
	tb, _ := newBox(t)
	defs := tb.Defs([]string{"list_roles", "nope", "count_items"})
	if len(defs) != 2 || defs[0].Name != "list_roles" || len(defs[1].Parameters) == 0 {
		t.Fatalf("%+v", defs)
	}
	for _, d := range tb.Defs(tb.Names()) {
		var s map[string]any
		if json.Unmarshal(d.Parameters, &s) != nil || s["additionalProperties"] != false {
			t.Errorf("tool %s schema must forbid extra arguments", d.Name)
		}
	}
}

func TestFolderTreeToolIsGeneratedFromTheModel(t *testing.T) {
	tb, _ := newBox(t)
	r, err := call(t, tb, "get_folder_tree", `{"module":"inventory"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Content, "goods_receipt.go") || strings.Contains(r.Content, "vendor.go") {
		t.Errorf("module filter wrong: %s", r.Content)
	}
	if _, err := call(t, tb, "get_folder_tree", `{"module":"Nowhere"}`); err == nil {
		t.Error("unknown module accepted")
	}
	if _, err := call(t, tb, "get_folder_tree", `{"stack":"cobol"}`); !errors.Is(err, ErrBadArgs) {
		t.Errorf("unknown stack: %v", err)
	}
}

func TestSearchDocsFallsBackToAnyWordAndNamesTheGap(t *testing.T) {
	tb, _ := newBox(t)
	res, err := call(t, tb, "search_docs", `{"query":"vendor password policy"}`) // no passage has all three words
	if err != nil || !strings.Contains(res.Content, `"matched":"any of the words"`) || !strings.Contains(res.Summary, "1 document") {
		t.Fatalf("fallback: %v %+v", err, res)
	}
	res, err = call(t, tb, "search_docs", `{"query":"authentication session timeout"}`)
	if err != nil || !strings.Contains(res.Content, "documentation gap") || !strings.Contains(res.Summary, "possible documentation gap") {
		t.Fatalf("zero matches must say so: %v %+v", err, res)
	}
}

func TestFindArtifactMakesAMissingOneOnDemand(t *testing.T) {
	tb, r := newBox(t)
	if res, _ := call(t, tb, "find_artifact", `{"kind":"security_findings"}`); res.Summary != "none found" {
		t.Fatalf("without a generator: %+v", res)
	}
	made := 0
	tb.Generate = func(_ context.Context, kind string) error {
		made++
		r.Previews = []store.ArtifactRef{{ID: "art-1", Name: kind}}
		return nil
	}
	res, err := call(t, tb, "find_artifact", `{"kind":"security_findings"}`)
	if err != nil || made != 1 || !strings.Contains(res.Content, "art-1") {
		t.Fatalf("on demand: %v made=%d %+v", err, made, res)
	}
	call(t, tb, "find_artifact", `{"kind":"security_findings"}`) // now stored: no second generation
	if made != 1 {
		t.Fatalf("generated again: %d", made)
	}
	tb.Generate = func(context.Context, string) error { return errors.New("boom") }
	r.Previews = nil
	if res, err := call(t, tb, "find_artifact", `{"kind":"endpoints"}`); err != nil || !strings.Contains(res.Summary, "generation failed") {
		t.Fatalf("a failed generation is a tool result, not an error: %v %+v", err, res)
	}
}
