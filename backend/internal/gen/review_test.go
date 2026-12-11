package gen

import "testing"

func TestReviewQueueProgressAndNewItems(t *testing.T) {
	base := Model{Entities: []Entity{{Name: "Vendor", Module: "P", Fields: []Field{{Name: "n"}}}, {Name: "Item", Module: "P", Fields: []Field{{Name: "n"}}}},
		Relationships: []Relationship{{From: "Vendor", To: "Item"}}}
	before := base
	before.Entities = append(append([]Entity{}, base.Entities...), Entity{Name: "Invoice", Module: "P", Status: "assumed", Fields: []Field{{Name: "n"}}}, Entity{Name: "Draft", Module: "P", Status: "assumed", Fields: []Field{{Name: "n"}}})
	before.Relationships = append(base.Relationships, Relationship{From: "Invoice", To: "Vendor"}, Relationship{From: "Draft", To: "Item"})
	after := before
	after.Entities = []Entity{before.Entities[0], before.Entities[1], {Name: "Invoice", Module: "P", Status: "stated", Fields: []Field{{Name: "n"}}}, before.Entities[3]}

	r := ReviewQueue(before, after, nil, &base)
	if len(r.Items) != 1 || r.Items[0].Name != "Draft" || !r.Items[0].New {
		t.Fatalf("items %+v", r.Items)
	}
	if r.Overall.Total != 2 || r.Overall.Reviewed != 1 || len(r.Modules) != 1 || r.Modules[0].Reviewed != 1 {
		t.Errorf("progress %+v %+v", r.Overall, r.Modules)
	}
	if r2 := ReviewQueue(before, after, nil, nil); r2.Items[0].New {
		t.Error("nothing is new without a baseline")
	}
}
