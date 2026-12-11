package eval

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"blueprint/internal/gen"
)

const expJSON = `{"document":"d.md",
 "entities":[{"name":"Vendor","aliases":["Supplier"],"key_fields":["email","paymentTerms"]},{"name":"PurchaseOrder","key_fields":["poNumber","status"]},{"name":"Item"}],
 "optional_entities":[{"name":"ApprovalLog"}],
 "relationships":[{"from":"PurchaseOrder","to":"Vendor"},{"from":"PurchaseOrder","to":"Item"}],
 "roles":["Requester","ProcurementManager"],
 "screens":[{"name":"Dashboard"},{"name":"PurchaseOrderForm"}]}`

func TestScore(t *testing.T) {
	var exp Expected
	if err := json.Unmarshal([]byte(expJSON), &exp); err != nil {
		t.Fatal(err)
	}
	ev := []gen.Evidence{{Quote: "q"}}
	m := gen.Model{
		Modules: []gen.Module{{Name: "Procurement", Status: "assumed"}},
		Entities: []gen.Entity{
			{Name: "supplier", Status: "stated", Evidence: ev, Fields: []gen.Field{{Name: "Email"}, {Name: "payment terms days"}}},
			{Name: "PurchaseOrder", Status: "stated", Evidence: ev, Fields: []gen.Field{{Name: "po number"}}},
			{Name: "ApprovalLog", Status: "assumed"}, // optional: not hallucinated
			{Name: "Spaceship", Status: "assumed"},   // hallucinated
		},
		Relationships: []gen.Relationship{{From: "Supplier", To: "PurchaseOrder", Status: "stated", Evidence: ev}}, // reversed + alias
		Roles:         []gen.Role{{Name: "Procurement Manager", Status: "stated", Evidence: ev}, {Name: "Wizard", Status: "assumed"}},
		Screens:       []gen.Screen{{Name: "Purchase Order Dashboard", Status: "stated", Evidence: ev}},
	}
	r := Score(exp, m)
	if r.Entities != 4 || r.HallucEntities != 1 {
		t.Errorf("entities %d, hallucinated %d", r.Entities, r.HallucEntities)
	}
	if want := 2.0 / 4; r.EntityPrecision != want || r.EntityRecall != 2.0/3 {
		t.Errorf("P %v R %v", r.EntityPrecision, r.EntityRecall)
	}
	if r.Fields != (Ratio{3, 4}) { // email, paymentTerms(Days) and poNumber found; status missing
		t.Errorf("fields %v", r.Fields)
	}
	if r.Relationships != (Ratio{1, 2}) {
		t.Errorf("relationships %v", r.Relationships)
	}
	if r.Roles != (Ratio{1, 2}) || r.HallucRoles != 1 {
		t.Errorf("roles %v halluc %d", r.Roles, r.HallucRoles)
	}
	if r.Screens != (Ratio{1, 2}) || r.HallucScreens != 0 {
		t.Errorf("screens %v halluc %d", r.Screens, r.HallucScreens)
	}
	if r.Items != 9 || r.WithEvidence != 5 || r.Assumed != 4 {
		t.Errorf("items %d evidence %d assumed %d", r.Items, r.WithEvidence, r.Assumed)
	}
	if len(r.Missing) != 1 || r.Missing[0] != "Item" {
		t.Errorf("missing %v", r.Missing)
	}
}

func TestEmptyModelScoresZeroWithoutDividingByZero(t *testing.T) {
	var exp Expected
	json.Unmarshal([]byte(expJSON), &exp)
	r := Score(exp, gen.Model{})
	if r.EntityF1 != 0 || r.EntityRecall != 0 || r.Fields.Found != 0 {
		t.Errorf("%+v", r)
	}
	md := Markdown([][]Result{{{Sample: "x", Stats: map[string]Count{}}}}, "m", time.Unix(0, 0))
	if !strings.Contains(md, "| x |") || !strings.Contains(md, "0.00 (0.00-0.00)") {
		t.Errorf("markdown:\n%s", md)
	}
}

func TestPermissionsRestrictionsAndRegression(t *testing.T) {
	exp := Expected{
		Permissions:  []struct{ Role, Action, Subject string }{{"Picker", "create", "StockMovement"}, {"Receiver", "create", "StockMovement"}},
		Restrictions: []struct{ Role, Entity, Field string }{{"Picker", "Product", "unitCost"}},
	}
	m := gen.Model{
		Permissions:       []gen.Permission{{Role: "picker", Action: "create", Subject: "Stock Movement"}, {Role: "Picker", Action: "delete", Subject: "Product"}},
		FieldRestrictions: []gen.FieldRestriction{{Role: "Picker", Entity: "Product", Field: "unitCost"}},
	}
	r := Score(exp, m)
	if c := r.Stats["permissions"]; c != (Count{1, 2, 2}) {
		t.Errorf("permissions %+v", c)
	}
	if c := r.Stats["restrictions"]; c != (Count{1, 1, 1}) || c.F1() != 1 {
		t.Errorf("restrictions %+v", c)
	}
}

func TestRegressionsCompareMeansWithTheObservedSpread(t *testing.T) {
	run := func(tp, got int) []Result { // roles F1 for a label count of 10
		return []Result{{Stats: map[string]Count{"roles": {tp, got, 10}}}}
	}
	base := map[string]float64{"roles": 1}
	// mean 0.90, range 0.10 to 1.00: a 0.10 drop is inside the spread, so no regression
	if bad := Regressions(base, [][]Result{run(10, 10), run(10, 10), run(1, 1)}, 0.05); len(bad) != 0 {
		t.Errorf("wide spread should tolerate %v", bad)
	}
	// three equal runs at F1 0.90 (tolerance falls back to the 0.05 floor): a real drop
	if bad := Regressions(base, [][]Result{run(9, 9), run(9, 9), run(9, 9)}, 0.05); len(bad) != 1 || !strings.HasPrefix(bad[0], "roles") {
		t.Errorf("regressions %v", bad)
	}
	if m := F1s([][]Result{run(10, 10), run(5, 10)})["roles"]; m != 0.75 {
		t.Errorf("mean F1 %v", m)
	}
}
