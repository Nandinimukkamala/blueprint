package store

import (
	"encoding/json"
	"strings"
	"testing"
)

const doc = `{"entities":[{"name":"Invoice","status":"assumed","assumption_reason":"guess","module":null,"fields":[{"name":"amount","type":"string","status":"assumed"}]},
 {"name":"Vendor","status":"stated","fields":[]}],
 "relationships":[{"from":"Invoice","to":"Vendor","cardinality":"one_to_many","status":"assumed"}],
 "roles":[],"modules":[],"screens":[{"name":"InvoiceForm","entity":"Invoice","status":"stated"}],
 "permissions":[{"role":"A","subject_type":"entity","subject":"Invoice","action":"view","status":"assumed"}]}`

func apply(t *testing.T, ovs ...Override) map[string]any {
	t.Helper()
	out, err := ApplyOverrides(json.RawMessage(doc), ovs)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	return m
}

func TestConfirmMakesItStatedAndEditChangesIt(t *testing.T) {
	m := apply(t, Override{"entity", "Invoice", "confirm", ""}, Override{"field", "Invoice.amount", "edit", "decimal"},
		Override{"relationship", "Invoice>Vendor", "edit", "one_to_one"})
	e := m["entities"].([]any)[0].(map[string]any)
	f := e["fields"].([]any)[0].(map[string]any)
	r := m["relationships"].([]any)[0].(map[string]any)
	if e["status"] != "stated" || e["assumption_reason"] != nil || f["type"] != "decimal" || f["status"] != "stated" || r["cardinality"] != "one_to_one" {
		t.Fatalf("%v %v %v", e, f, r)
	}
}

func TestRejectRemovesItAndWhatHangsOffIt(t *testing.T) {
	m := apply(t, Override{"entity", "Invoice", "reject", ""})
	if len(m["entities"].([]any)) != 1 || len(m["relationships"].([]any)) != 0 || len(m["permissions"].([]any)) != 0 {
		t.Fatalf("%v", m)
	}
	if m["screens"].([]any)[0].(map[string]any)["entity"] != nil {
		t.Fatal("screen should lose its entity")
	}
}

func TestOverrideValidation(t *testing.T) {
	bad := []Override{{"nope", "x", "confirm", ""}, {"entity", "x", "burn", ""}, {"entity", " ", "confirm", ""}, {"field", "a.b", "edit", "text"},
		{"relationship", "a>b", "edit", "many"}, {"entity", "x", "edit", ""}, {"permission", "x", "edit", "y"}, {"entity", "x", "edit", strings.Repeat("a", 3000)}}
	for _, o := range bad {
		if o.Validate() == nil {
			t.Errorf("%+v should be invalid", o)
		}
	}
	if (Override{"field", "a.b", "edit", "decimal"}).Validate() != nil {
		t.Error("valid override rejected")
	}
}
