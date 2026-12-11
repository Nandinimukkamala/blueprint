package analyst

import (
	"context"
	"strings"
	"testing"

	"blueprint/internal/llm"
)

func TestPermissionsPassGolden(t *testing.T) {
	m, _, _, err := runSample(t, nil, testCfg())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"PurchaseOrderLine.unitPrice": true, "PurchaseOrderLine.lineTotal": true, "PurchaseOrder.totalAmount": true, "Item.standardPrice": true}
	for _, r := range m.FieldRestrictions {
		if r.Role != "Storekeeper" || r.Restriction != "hidden" || len(r.Evidence) == 0 {
			t.Errorf("unexpected restriction %+v", r)
		}
		delete(want, r.Entity+"."+r.Field)
	}
	if len(want) > 0 {
		t.Errorf("missing hidden fields for Storekeeper: %v", want)
	}
}

func TestPermissionsPassWarnsOnUnresolvedNames(t *testing.T) {
	chunks := sampleChunks(t)
	f := installFixtures(t, "po", chunks, testCfg(), nil)
	reply := `{"permissions":[
	 {"role":"Auditor","subject_type":"entity","subject":"PurchaseOrder","action":"view","evidence":[]},
	 {"role":"Requester","subject_type":"entity","subject":"Spaceship","action":"edit","evidence":[]}],
	 "field_restrictions":[
	 {"role":"Storekeeper","entity":"PurchaseOrderLine","field":"vendorNote","restriction":"hidden","status":"stated","evidence":[]},
	 {"role":"Storekeeper","entity":"Nothing","field":"x","restriction":"hidden","status":"stated","evidence":[]}]}`
	col := &collector{}
	m, _, err := Run(context.Background(), newClientPerms(f, llm.NewMemStore(), reply), chunks, testCfg(), col.hooks())
	if err != nil {
		t.Fatalf("unresolved names must not fail the run: %v", err)
	}
	w := col.joined()
	for _, s := range []string{`Auditor view entity "PurchaseOrder": unresolved role`, `"Spaceship": unresolved subject`, "PurchaseOrderLine.vendorNote for Storekeeper: unresolved field", "Nothing.x for Storekeeper: unresolved entity"} {
		if !strings.Contains(w, s) {
			t.Errorf("missing warning %q in:\n%s", s, w)
		}
	}
	if len(m.FieldRestrictions) != 0 {
		t.Errorf("nothing resolvable, got %+v", m.FieldRestrictions)
	}
}

func TestPermissionsPassFailureIsAWarning(t *testing.T) {
	chunks := sampleChunks(t)
	f := installFixtures(t, "po", chunks, testCfg(), nil)
	col := &collector{}
	m, _, err := Run(context.Background(), newClientPerms(f, llm.NewMemStore(), "not json"), chunks, testCfg(), col.hooks())
	if err != nil || len(m.Entities) == 0 || !strings.Contains(col.joined(), "permissions pass skipped") {
		t.Fatalf("err=%v warnings=%s", err, col.joined())
	}
}

func TestResolverOrder(t *testing.T) {
	r := newResolver()
	r.canon[key("PurchaseOrder")] = "PurchaseOrder"
	r.aliases[key("PO")] = "PurchaseOrder"
	for in, want := range map[string]string{"purchase orders": "PurchaseOrder", "PO": "PurchaseOrder", "purchase_order": "PurchaseOrder"} {
		if got, ok := r.resolve(in); !ok || got != want {
			t.Errorf("%q -> %q %v", in, got, ok)
		}
	}
	if _, ok := r.resolve("Vendor"); ok {
		t.Error("unrelated name resolved")
	}
}
