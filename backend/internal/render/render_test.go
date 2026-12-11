package render

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"blueprint/internal/gen"
)

const fixtures = "../../../frontend/fixtures/uispec"

func files(t *testing.T, dir string) []string {
	t.Helper()
	fs, err := filepath.Glob(filepath.Join(fixtures, dir, "*.json"))
	if err != nil || len(fs) == 0 {
		t.Fatalf("no fixtures in %s: %v", dir, err)
	}
	return fs
}

func TestSharedFixturesValidAndInvalid(t *testing.T) {
	for _, f := range files(t, "valid") {
		b, _ := os.ReadFile(f)
		if err := Validate(b); err != nil {
			t.Errorf("%s should be valid: %v", filepath.Base(f), err)
		}
	}
	want := map[string]string{"missing-field.json": "title", "unknown-widget.json": "widget", "unknown-block.json": ""}
	for _, f := range files(t, "invalid") {
		b, _ := os.ReadFile(f)
		err := Validate(b)
		if err == nil {
			t.Errorf("%s should be invalid", filepath.Base(f))
			continue
		}
		if w := want[filepath.Base(f)]; w != "" && !strings.Contains(err.Error(), w) {
			t.Errorf("%s: error should mention %q: %v", filepath.Base(f), w, err)
		}
	}
}

func TestSchemaRejectsMoreMistakes(t *testing.T) {
	for name, spec := range map[string]string{
		"empty layout":      `{"screen":"S","title":"T","layout":[]}`,
		"bad chart type":    `{"screen":"S","title":"T","layout":[{"type":"chart","title":"c","chart_type":"pie","series":["a"]}]}`,
		"section columns 9": `{"screen":"S","title":"T","layout":[{"type":"section","title":"c","columns":9,"fields":[]}]}`,
		"extra property":    `{"screen":"S","title":"T","layout":[{"type":"action_bar","actions":[{"label":"x"}],"onclick":"alert(1)"}]}`,
		"not an object":     `[]`,
	} {
		if Validate([]byte(spec)) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func model(t *testing.T) gen.Model {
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

func TestPrepareFlagsUnresolvedFieldsAndFixesRolesAndScreenName(t *testing.T) {
	b, _ := os.ReadFile(filepath.Join(fixtures, "valid", "purchase-order-form.json"))
	var spec map[string]any
	json.Unmarshal(b, &spec)
	spec["screen"] = "something else"
	b, _ = json.Marshal(spec)
	out, warns, err := Prepare(b, model(t), "PurchaseOrderForm")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `"screen":"PurchaseOrderForm"`) {
		t.Error("screen name not forced")
	}
	// poNumber resolves (custom cleared); approvalNote does not (custom set); the model-set custom on a real field is cleared
	if strings.Count(s, `"custom":true`) != 1 || !strings.Contains(s, `"entity_field":"PurchaseOrder.approvalNote"`) {
		t.Errorf("custom flags wrong: %s", s)
	}
	// "Requester" is a role in the model: kept
	if !strings.Contains(s, `"role":"Requester"`) {
		t.Error("valid role removed")
	}
	if len(warns) != 2 { // screen renamed + approvalNote
		t.Errorf("warnings: %v", warns)
	}
	// unknown role is removed
	b = []byte(strings.Replace(string(b), `"role":"Requester"`, `"role":"Wizard"`, 1))
	out, warns, err = Prepare(b, model(t), "PurchaseOrderForm")
	if err != nil || strings.Contains(string(out), "Wizard") || !strings.Contains(strings.Join(warns, "|"), "Wizard") {
		t.Errorf("role not removed: %v %v %s", err, warns, out)
	}
	if _, _, err := Prepare([]byte(`{"screen":"x"}`), model(t), "x"); err == nil {
		t.Error("invalid spec prepared")
	}
}

func TestFallbackIsAlwaysValid(t *testing.T) {
	m := model(t)
	for _, s := range []gen.Screen{
		{Name: "VendorMaster", Kind: "list", Entity: "Vendor", Fields: []gen.ScreenField{{Label: "Name", EntityField: "name"}, {Label: "Email", EntityField: "email", Widget: "bogus"}}},
		{Name: "Dashboard", Kind: "dashboard"},
		{Name: "PurchaseOrderForm", Kind: "form", Entity: "PurchaseOrder", Fields: []gen.ScreenField{{Label: "Vendor", EntityField: "vendor", Required: true}}},
		{Name: "EmptyForm", Kind: "form"},
		{Name: "EmptyList", Kind: "list"},
	} {
		raw := Fallback(m, s)
		if err := Validate(raw); err != nil {
			t.Errorf("%s: fallback invalid: %v\n%s", s.Name, err, raw)
		}
	}
	if raw := string(Fallback(m, gen.Screen{Name: "F", Kind: "form", Entity: "PurchaseOrder", Fields: []gen.ScreenField{{Label: "Vendor", EntityField: "vendor", Required: true}}})); !strings.Contains(raw, `"widget":"select"`) || !strings.Contains(raw, `"entity_field":"PurchaseOrder.vendor"`) {
		t.Errorf("widget should follow the entity field type: %s", raw)
	}
}
