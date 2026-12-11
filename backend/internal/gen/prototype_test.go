package gen

import (
	"strings"
	"testing"
)

func poModel(withTransitions bool) Model {
	ev := func(q string) []Evidence { return []Evidence{{ID: "ev", ChunkID: "c", Quote: q}} }
	m := Model{
		Roles: []Role{{Name: "Requester"}, {Name: "Approver"}, {Name: "Storekeeper"}},
		Entities: []Entity{{Name: "PurchaseOrder", Fields: []Field{
			{Name: "status", Type: "enum", EnumValues: []string{"Draft", "Pending Approval", "Approved", "Rejected"}},
			{Name: "totalAmount", Type: "decimal"}, {Name: "poDate", Type: "date"}}}},
		Screens: []Screen{{Name: "PurchaseOrderForm", Kind: "form", Entity: "PurchaseOrder"}, {Name: "ApprovalQueue", Kind: "list"}},
		Permissions: []Permission{
			{Role: "Requester", SubjectType: "entity", Subject: "PurchaseOrder", Action: "create", Evidence: ev("A Requester creates a PO")},
			{Role: "Requester", SubjectType: "entity", Subject: "PurchaseOrder", Action: "edit", Evidence: ev("A Requester submits it")},
			{Role: "Approver", SubjectType: "entity", Subject: "PurchaseOrder", Action: "approve", Evidence: ev("Approver: approves or rejects purchase orders")},
		},
		FieldRestrictions: []FieldRestriction{{Role: "Storekeeper", Entity: "PurchaseOrder", Field: "totalAmount", Restriction: "hidden"}},
	}
	if withTransitions {
		m.Transitions = []Transition{
			{Entity: "PurchaseOrder", Field: "status", From: "Draft", To: "Pending Approval", Action: "Submit", Role: "Requester", Status: "stated"},
			{Entity: "PurchaseOrder", Field: "status", From: "Pending Approval", To: "Approved", Action: "Approve", Role: "Approver", Status: "stated"},
			{Entity: "PurchaseOrder", Field: "status", From: "Pending Approval", To: "Rejected", Action: "Reject", Role: "Approver", Status: "stated"},
		}
	}
	return m
}

func TestPrototypeScenarioPlaysAndBlocksWithAQuote(t *testing.T) {
	p := BuildPrototype(poModel(true))
	if len(p.Scenarios) != 1 {
		t.Fatalf("scenarios: %+v", p.Scenarios)
	}
	steps := p.Scenarios[0].Steps
	got := []string{}
	for _, s := range steps {
		got = append(got, s.Role+":"+s.Action+":"+s.To)
	}
	if want := "Requester:Create:Draft Requester:Submit:Pending Approval Approver:Approve:Approved"; strings.Join(got, " ") != want {
		t.Fatalf("steps %v", got)
	}
	approve := steps[2].Roles
	if !approve["Approver"].Allowed || approve["Storekeeper"].Allowed || approve["Requester"].Allowed {
		t.Fatalf("verdicts %+v", approve)
	}
	if q := approve["Storekeeper"].Evidence; q == nil || !strings.Contains(q.Quote, "approves or rejects") {
		t.Fatalf("blocked step needs the source quote: %+v", approve["Storekeeper"])
	}
	if h := p.Hidden["PurchaseOrder"]["Storekeeper"]; len(h) != 1 || h[0] != "totalAmount" {
		t.Fatalf("hidden %v", h)
	}
	if !strings.Contains(p.Markdown, "Negative case") || !strings.Contains(p.Markdown, PrototypeNote) {
		t.Fatalf("markdown:\n%s", p.Markdown)
	}
}

func TestPrototypeAssumesForwardOrderWhenNothingIsStated(t *testing.T) {
	p := BuildPrototype(poModel(false))
	mc := p.Machines[0]
	if len(mc.Transitions) != 3 || mc.Transitions[0].Status != "assumed" || mc.Transitions[2].To != "Rejected" {
		t.Fatalf("machine %+v", mc)
	}
	if len(p.Scenarios) != 1 || !p.Scenarios[0].Steps[1].Assumed {
		t.Fatalf("assumed steps must be marked: %+v", p.Scenarios)
	}
}

func TestPrototypeIsDeterministicAndSamplesFollowTypes(t *testing.T) {
	a, b := BuildPrototype(poModel(true)), BuildPrototype(poModel(true))
	if a.Markdown != b.Markdown || a.Samples["PurchaseOrder"]["totalAmount"] != b.Samples["PurchaseOrder"]["totalAmount"] {
		t.Fatal("same model must give the same prototype")
	}
	s := a.Samples["PurchaseOrder"]
	if s["status"] != "Draft" || !strings.Contains(s["totalAmount"], ".") || !strings.HasPrefix(s["poDate"], "2026-") {
		t.Fatalf("samples %v", s)
	}
}

func TestFlowLinksMatchByNameOrNotAtAll(t *testing.T) {
	m := poModel(true) // Submit leads to "Pending Approval" and Approve to "Approved": both meet ApprovalQueue; Reject shares nothing
	ls := FlowLinks(m, Machines(m))
	if len(ls) != 2 || ls[0].Action != "Submit" || ls[1].Action != "Approve" || ls[1].Target != "ApprovalQueue" || ls[1].Basis != "name" {
		t.Fatalf("links %+v", ls)
	}
}
