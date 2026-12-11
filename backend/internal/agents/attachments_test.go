package agents

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"blueprint/internal/llm"
	"blueprint/internal/store"
	"blueprint/internal/tools"
)

const previewID = "33333333-3333-3333-3333-333333333333"

func attachToolbox() *tools.Toolbox {
	r := &tools.MemReader{Model: model(), Previews: []store.ArtifactRef{{ID: previewID, Name: "PurchaseOrderForm"}}}
	return tools.New(r, "project-a", "run-a", time.Second)
}

func askWith(t *testing.T, tb *tools.Toolbox, f *llm.Fake, q string) Answer {
	t.Helper()
	svc := llm.NewService(llm.Options{Provider: f, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), RPM: 60000, Burst: 100})
	out, err := (&Runner{LLM: svc, Limits: defaultLimits}).Ask(context.Background(), agent(), tb, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out.Answer
}

func TestAnswerSchemaAcceptsAttachmentsAndRejectsBadKinds(t *testing.T) {
	ok := `{"answer_markdown":"x","citations":[],"attachments":[{"kind":"ui_spec","ref":"a"}],"assumptions":[]}`
	if _, err := parseAnswer(ok); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"answer_markdown":"x","citations":[],"attachments":[{"kind":"video","ref":"a"}],"assumptions":[]}`,
		`{"answer_markdown":"x","citations":[],"attachments":[{"kind":"stat"}],"assumptions":[]}`,
	} {
		if _, err := parseAnswer(bad); err == nil {
			t.Fatalf("should be rejected: %s", bad)
		}
	}
	if _, err := parseAnswer(`{"answer_markdown":"x","citations":[],"assumptions":[]}`); err != nil {
		t.Fatal("attachments are optional:", err)
	}
}

func TestInvalidAttachmentRefsAreDropped(t *testing.T) {
	good := `{"kind":"ui_spec","ref":"` + previewID + `"}`
	bad := `{"kind":"ui_spec","ref":"44444444-4444-4444-4444-444444444444"}`
	noStat := `{"kind":"stat","ref":"entities"}` // never counted in this run
	f := (&llm.Fake{}).Script(say(`{"answer_markdown":"x","citations":[],"attachments":[` + good + `,` + bad + `,` + noStat + `],"assumptions":[]}`))
	a := askWith(t, attachToolbox(), f, "show me the form")
	if len(a.Attachments) != 1 || a.Attachments[0].Ref != previewID {
		t.Fatalf("attachments %+v", a.Attachments)
	}
	if !strings.Contains(strings.Join(a.Assumptions, " "), "2 attachment(s) were removed") {
		t.Fatalf("assumptions %v", a.Assumptions)
	}
}

func TestStatAttachmentCarriesTheSQLCount(t *testing.T) {
	f := (&llm.Fake{}).Script(call("count_items", `{"kind":"entities"}`),
		say(`{"answer_markdown":"x","citations":[],"attachments":[{"kind":"stat","ref":"entities"}],"assumptions":[]}`))
	a := askWith(t, attachToolbox(), f, "Tell me about the model size")
	if len(a.Attachments) != 1 || a.Attachments[0].Value == nil || *a.Attachments[0].Value != 3 {
		t.Fatalf("attachments %+v", a.Attachments)
	}
}

func TestBareCountQuestionIsAnsweredWithoutTheModel(t *testing.T) {
	f := &llm.Fake{} // no script: any model call fails the test
	a := askWith(t, attachToolbox(), f, "How many entities?")
	if len(f.Requests()) != 0 || len(a.Attachments) != 1 || a.Attachments[0].Kind != "stat" || *a.Attachments[0].Value != 3 {
		t.Fatalf("calls=%d answer=%+v", len(f.Requests()), a)
	}
	for _, q := range []string{"How many entities are in Procurement?", "How many entities and roles?", "Why are there so many entities?"} {
		if bareCountKind(q) != "" {
			t.Fatalf("%q is not a bare count", q)
		}
	}
}

func TestMatchScreens(t *testing.T) {
	names := []string{"PurchaseOrderForm", "PurchaseOrderList", "ItemMasterList", "VendorMaster", "Dashboard"}
	cases := []struct {
		q     string
		exact string
		cands []string
	}{
		{"purchaseorderform", "PurchaseOrderForm", nil},
		{"Purchase Order Form", "PurchaseOrderForm", nil},
		{"PO form", "PurchaseOrderForm", nil},
		{"dashboard", "Dashboard", nil},
		{"master", "", []string{"ItemMasterList", "VendorMaster"}},
		{"purchase order", "", []string{"PurchaseOrderForm", "PurchaseOrderList"}},
		{"the master screen", "", []string{"ItemMasterList", "VendorMaster"}},
		{"invoice", "", nil},
	}
	for _, c := range cases {
		exact, cands := matchScreens(names, c.q)
		if exact != c.exact || !reflect.DeepEqual(cands, c.cands) {
			t.Errorf("%q: got %q %v", c.q, exact, cands)
		}
	}
}

func TestFrontendUsesGetUISpecAndEveryAgentCanFindArtifacts(t *testing.T) {
	for _, a := range Default().All() {
		has := func(n string) bool {
			for _, x := range a.Tools {
				if x == n {
					return true
				}
			}
			return false
		}
		if !has("find_artifact") || (a.Name == "frontend") != has("get_ui_spec") {
			t.Errorf("%s tools %v", a.Name, a.Tools)
		}
		if !strings.Contains(a.SystemPrompt, "attach") {
			t.Errorf("%s prompt does not mention attachments", a.Name)
		}
	}
}
