package gen

import "testing"

func TestDiff(t *testing.T) {
	f := func(n, typ string) Field { return Field{Name: n, Type: typ} }
	a := Model{
		Entities:      []Entity{{Name: "Vendor", Fields: []Field{f("email", "string"), f("phone", "string")}}, {Name: "Item"}},
		Relationships: []Relationship{{From: "PurchaseOrder", To: "Vendor"}, {From: "Item", To: "Vendor"}},
		Roles:         []Role{{Name: "Admin"}},
	}
	b := Model{
		Entities:      []Entity{{Name: "vendor", Fields: []Field{f("Email", "text"), f("phone", "string")}}, {Name: "Item"}, {Name: "Invoice"}},
		Relationships: []Relationship{{From: "Vendor", To: "PurchaseOrder"}}, // reversed direction = same pair; Item–Vendor removed
		Roles:         []Role{{Name: "Admin"}},
	}
	d := Diff(a, b)
	if len(d.Entities) != 1 || d.Entities[0].Kind != "added" || d.Entities[0].Name != "Invoice" {
		t.Errorf("entities: %+v", d.Entities)
	}
	if len(d.Fields) != 1 || d.Fields[0].Kind != "changed" || d.Fields[0].Parent != "vendor" || len(d.Fields[0].Details) != 1 {
		t.Errorf("fields: %+v", d.Fields)
	}
	if len(d.Relationships) != 1 || d.Relationships[0].Kind != "removed" {
		t.Errorf("relationships: %+v", d.Relationships)
	}
	if len(d.Roles) != 0 || len(d.Permissions) != 0 || len(d.Screens) != 0 {
		t.Errorf("expected no other changes: %+v", d)
	}
}
