package security

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"

	"blueprint/internal/gen"
	"blueprint/internal/llm"
)

var update = flag.Bool("update", false, "rewrite golden file")

func load(t *testing.T) gen.Model {
	t.Helper()
	raw, err := os.ReadFile("../gen/testdata/po.model.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := gen.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// memDocs serves paragraphs; Search matches when a paragraph contains any of the query's quoted or bare terms.
type memDocs struct{ chunks []Excerpt }

func docsFrom(t *testing.T, path string) memDocs {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d memDocs
	for i, p := range strings.Split(string(b), "\n\n") {
		d.chunks = append(d.chunks, Excerpt{ChunkID: "chunk-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Text: p})
	}
	return d
}

func (d memDocs) Chunks(context.Context) ([]Excerpt, error) { return d.chunks, nil }
func (d memDocs) Search(_ context.Context, q string, limit int) ([]Excerpt, error) {
	var terms []string
	for _, w := range strings.Fields(strings.ReplaceAll(q, `"`, "")) {
		if w != "OR" {
			terms = append(terms, strings.ToLower(w))
		}
	}
	var out []Excerpt
	for _, c := range d.chunks {
		for _, t := range terms {
			if strings.Contains(strings.ToLower(c.Text), t) {
				out = append(out, c)
				break
			}
		}
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

const sample = "../../../sample/purchase-order-module.md"

// sampleModel is the sample model plus one permission the documents do not forbid: the
// Approver can also create purchase orders, which is what R5 must catch.
func sampleModel(t *testing.T) gen.Model {
	m := load(t)
	m.Permissions = append(m.Permissions, gen.Permission{Role: "Approver", SubjectType: "entity", Subject: "PurchaseOrder", Action: "create"})
	return m
}

func find(fs []Finding, rule, subject string) *Finding {
	for i := range fs {
		if fs[i].Rule == rule && fs[i].Subject == subject {
			return &fs[i]
		}
	}
	return nil
}

func TestSampleModelProducesTheExpectedFindings(t *testing.T) {
	fs, err := Rules(context.Background(), sampleModel(t), docsFrom(t, sample))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ rule, subject, sev string }{
		{"R3", "Vendor.email", "low"}, {"R3", "Vendor.phone", "low"}, // R3
		{"R5", "PurchaseOrder", "high"}, // R5: Approver creates and approves
		{"R8", "Storekeeper", "medium"}, // R8: "prices and amounts must not be visible"
		{"R1", "PurchaseOrderList", "medium"},
	} {
		f := find(fs, want.rule, want.subject)
		if f == nil {
			t.Errorf("missing %s on %s", want.rule, want.subject)
		} else if f.Severity != want.sev {
			t.Errorf("%s on %s: severity %s, want %s", want.rule, want.subject, f.Severity, want.sev)
		}
	}
	r8 := find(fs, "R8", "Storekeeper")
	if r8 != nil {
		if !strings.Contains(r8.Message, "PurchaseOrderLine.unitPrice") || !strings.Contains(r8.Message, "PurchaseOrder.totalAmount") ||
			len(r8.Evidence) != 1 || !strings.Contains(r8.Evidence[0].Quote, "must not be visible") || r8.SubjectID != "r3" {
			t.Errorf("R8 details: %+v", r8)
		}
	}
	if find(fs, "R7", "Authentication") != nil {
		t.Error("R7 raised although the sample documents sign-in with email and password")
	}
	if find(fs, "R5", "GoodsReceipt") != nil || find(fs, "R6", "Storekeeper") != nil {
		t.Error("false positives")
	}
	b, _ := json.MarshalIndent(Build(fs, nil), "", " ")
	got := string(b) + "\n"
	if *update {
		os.WriteFile("testdata/findings.golden", []byte(got), 0o644)
	}
	want, err := os.ReadFile("testdata/findings.golden")
	if err != nil || string(want) != got {
		t.Errorf("findings differ from testdata/findings.golden (run -update and read the diff): %v\n%s", err, got)
	}
}

func TestR8IsHighWhenAPermissionContradictsTheDocument(t *testing.T) {
	m := load(t)
	m.Permissions = append(m.Permissions, gen.Permission{Role: "Storekeeper", SubjectType: "entity", Subject: "PurchaseOrderLine", Action: "view"})
	fs, _ := Rules(context.Background(), m, docsFrom(t, sample))
	f := find(fs, "R8", "Storekeeper")
	if f == nil || f.Severity != "high" || !strings.Contains(f.Message, "Storekeeper can view PurchaseOrderLine") {
		t.Errorf("%+v", f)
	}
}

func TestAdminRolesAreExemptByDesign(t *testing.T) {
	m := load(t)
	m.Roles = append(m.Roles, gen.Role{ID: "r9", Name: "Admin", Description: "has full access to everything"})
	m.Permissions = append(m.Permissions, gen.Permission{Role: "Admin", SubjectType: "entity", Subject: "PurchaseOrder", Action: "create"},
		gen.Permission{Role: "Admin", SubjectType: "entity", Subject: "PurchaseOrder", Action: "approve"})
	fs, _ := Rules(context.Background(), m, docsFrom(t, sample))
	if find(fs, "R5", "PurchaseOrder") != nil {
		t.Error("admin flagged by R5")
	}
	if find(fs, "R1", "PurchaseOrderList") != nil {
		t.Error("with an admin role every screen is viewable (R1)")
	}
	m.Permissions = nil
	fs, _ = Rules(context.Background(), m, docsFrom(t, sample))
	if find(fs, "R6", "Admin") != nil || find(fs, "R6", "Approver") == nil {
		t.Error("R6 should flag roles without permissions except admin")
	}
}

func TestR2AndR4(t *testing.T) {
	m := load(t)
	for _, r := range []string{"Approver", "Requester", "Storekeeper"} {
		m.Permissions = append(m.Permissions, gen.Permission{Role: r, SubjectType: "entity", Subject: "Item", Action: "edit"})
	}
	m.Relationships = nil // no approval log any more
	fs, _ := Rules(context.Background(), m, docsFrom(t, sample))
	if find(fs, "R2", "Item") == nil {
		t.Error("R2 missing: every role can edit Item")
	}
	if find(fs, "R4", "PurchaseOrder") == nil {
		t.Error("R4 missing: PurchaseOrder has status and amounts but no audit trail")
	}
	if find(fs, "R4", "Vendor") != nil {
		t.Error("R4 on a master-data entity")
	}
}

func TestR7WhenDocumentsSayNothingAboutAuthentication(t *testing.T) {
	d := memDocs{chunks: []Excerpt{{ChunkID: "c", Text: "Vendors have a name and email."}}}
	fs, err := Rules(context.Background(), load(t), d)
	if err != nil || find(fs, "R7", "Authentication") == nil {
		t.Errorf("R7 missing: %v", err)
	}
}

func TestBuildSortsDeduplicatesAndCounts(t *testing.T) {
	a := Finding{Rule: "R3", Severity: "low", Subject: "A", Message: "m"}
	b := Finding{Rule: "R5", Severity: "high", Subject: "B", Message: "m"}
	r := Build([]Finding{a, b, a}, nil)
	if len(r.Findings) != 2 || r.Findings[0].Rule != "R5" || r.Counts["high"] != 1 || r.Counts["low"] != 1 || r.ByRule["R3"] != 1 {
		t.Errorf("%+v", r)
	}
	if !strings.Contains(r.Disclaimer, "does not review application code") {
		t.Error("disclaimer missing")
	}
}

func reply(s string) llm.Step { return llm.Step{Resp: llm.Response{Text: s}} }

func TestReviewDropsFindingsWithUnknownIdsOrUnsupportedQuotes(t *testing.T) {
	m := load(t)
	docs := docsFrom(t, sample)
	good := `{"severity":"high","subject":"E5","message":"Purchase orders are approved without an audit trail.","recommendation":"Log decisions.","document":"D1","quote":"QUOTE"}`
	// find a real excerpt and quote to cite
	ex, _ := docs.Search(context.Background(), reviewQuery, 6)
	quote := strings.Join(strings.Fields(ex[0].Text), " ")[:30]
	good = strings.Replace(good, "QUOTE", quote, 1)
	f := &llm.Fake{}
	f.Script(reply(`{"findings":[` + good + `,
		` + strings.Replace(good, `"E5"`, `"E99"`, 1) + `,
		` + strings.Replace(good, `"D1"`, `"D77"`, 1) + `,
		` + strings.Replace(good, quote, "text that is nowhere in the document", 1) + `]}`))
	out, warns, err := Review(context.Background(), llm.NewService(llm.Options{Provider: f}), m, docs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].SubjectType != "entity" || out[0].SubjectID != "e5" || out[0].Subject != "PurchaseOrder" || out[0].Rule != "LLM" {
		t.Fatalf("kept: %+v", out)
	}
	if out[0].Evidence[0].ChunkID != ex[0].ChunkID {
		t.Errorf("evidence chunk: %+v", out[0].Evidence)
	}
	if len(warns) != 3 {
		t.Errorf("warnings: %v", warns)
	}
	// the model never saw a real id
	req := f.Requests()[0].Messages[0].Content
	if strings.Contains(req, "ev-e") || strings.Contains(req, "f-Vendor") || strings.Contains(req, "chunk-") {
		t.Error("ids in prompt")
	}
}

func TestReviewKeepsRulesWhenTheModelRepliesGarbage(t *testing.T) {
	f := &llm.Fake{}
	f.Script(reply("nope"), reply("nope"), reply("nope"))
	out, warns, err := Review(context.Background(), llm.NewService(llm.Options{Provider: f}), load(t), docsFrom(t, sample))
	if err != nil || len(out) != 0 || len(warns) != 1 {
		t.Errorf("%v %v %v", out, warns, err)
	}
}

func TestADescriptionCannotSwitchFindingsOffByMentioningFullAccess(t *testing.T) {
	m := load(t)
	m.Roles = append(m.Roles, gen.Role{ID: "r9", Name: "Clerk", Description: "cannot have full access to purchase orders"},
		gen.Role{ID: "r10", Name: "Boss", Description: "has full access to everything"})
	m.Permissions = append(m.Permissions, gen.Permission{Role: "Clerk", SubjectType: "entity", Subject: "PurchaseOrder", Action: "create"},
		gen.Permission{Role: "Clerk", SubjectType: "entity", Subject: "PurchaseOrder", Action: "approve"})
	fs, _ := Rules(context.Background(), m, docsFrom(t, sample))
	if f := find(fs, "R5", "PurchaseOrder"); f == nil || !strings.Contains(f.Message, "Clerk") {
		t.Errorf("R5 missing for the clerk: %+v", f)
	}
	if !gen.IsAdmin(gen.Role{Name: "Boss", Description: "has full access to everything"}) || gen.IsAdmin(m.Roles[len(m.Roles)-2]) {
		t.Error("IsAdmin wrong")
	}
}

func TestR8IsSilentWhenAFieldRestrictionIsRecorded(t *testing.T) {
	m := load(t)
	m.FieldRestrictions = []gen.FieldRestriction{{Role: "Storekeeper", Entity: "PurchaseOrderLine", Field: "unitPrice", Restriction: "hidden", Status: "stated"}}
	fs, _ := Rules(context.Background(), m, docsFrom(t, sample))
	if f := find(fs, "R8", "Storekeeper"); f != nil {
		t.Errorf("the restriction is represented, got %+v", f)
	}
}
