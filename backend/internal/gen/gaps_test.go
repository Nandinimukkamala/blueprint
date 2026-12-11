package gen

import "testing"

func TestGapsFindUnnamedRecordTransitionsAndMissingPermissions(t *testing.T) {
	ev := func(id, q string) []Evidence { return []Evidence{{ID: id, Quote: q}} }
	m := Model{
		Entities: []Entity{
			{Name: "PurchaseOrder", Module: "Procurement", Status: "stated", Evidence: ev("e1", "A PO has a status."),
				Fields: []Field{{Name: "status", Type: "enum", EnumValues: []string{"Draft", "Pending Approval", "Approved"}, Status: "stated"}}},
			{Name: "ApprovalLog", Module: "Procurement", Status: "assumed", AssumptionReason: "inferred",
				Evidence: ev("e2", "Each approval decision must be recorded with the person who decided and the time."), Fields: []Field{{Name: "by", Type: "string", Status: "stated"}}},
			{Name: "Empty", Module: "Inventory", Status: "stated"},
		},
		Relationships: []Relationship{{From: "PurchaseOrder", To: "ApprovalLog", Status: "stated"}},
		Roles:         []Role{{Name: "Requester", Status: "stated"}},
	}
	r := Gaps(m)
	has := func(rule, subject string) *Gap {
		for i, g := range r.Gaps {
			if g.Rule == rule && g.Subject == subject {
				return &r.Gaps[i]
			}
		}
		return nil
	}
	if g := has("unnamed_record", "ApprovalLog"); g == nil || g.Quote == "" || g.EvidenceID != "e2" {
		t.Fatalf("unnamed record gap missing or without quote: %+v", g)
	}
	if has("no_transitions", "PurchaseOrder") == nil {
		t.Fatal("approval transitions gap missing")
	}
	if has("role_no_permissions", "Requester") == nil || has("no_fields", "Empty") == nil {
		t.Fatal("permission / field gaps missing")
	}
	if r.Gaps[0].Severity != "high" {
		t.Fatalf("most severe first, got %s", r.Gaps[0].Severity)
	}
	scores := map[string]ModuleScore{}
	for _, s := range r.Modules {
		scores[s.Module] = s
	}
	if scores["Inventory"].Score != 0 || scores["Procurement"].Score != 50 {
		t.Fatalf("scores %+v", r.Modules)
	}
}
