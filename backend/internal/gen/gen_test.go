package gen

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func load(t *testing.T) Model {
	t.Helper()
	raw, err := os.ReadFile("testdata/po.model.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run with -update and read the diff)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden file:\n%s", name, got)
	}
}

func TestGolden(t *testing.T) {
	m := load(t)
	golden(t, "er", ERDiagram(m))
	golden(t, "ddl", GenerateDDL(m).SQL)
	golden(t, "modules", ModuleDiagram(m))
	for _, stack := range Stacks {
		n, err := FolderTree(m, stack, "")
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "tree-"+stack, n.Text())
	}
	eps, _ := Endpoints(m, []ActionProposal{{Entity: "PurchaseOrder", Name: "Approve", PermissionAction: "approve"}})
	b, _ := json.MarshalIndent(eps, "", " ")
	golden(t, "endpoints", string(b)+"\n")
}

// Structural check of Mermaid output. Real rendering is checked by the frontend (spec 07).
var (
	erLine   = regexp.MustCompile(`^(erDiagram|    \w+ \{|    \}|        \w+ \w+( PK| FK)?( "[^"\n]*")?|    \w+ (\|\||\}o)--o(\||\{) \w+ : "[^"\n]+")$`)
	flowLine = regexp.MustCompile(`^(flowchart LR|    subgraph \w+\["[^"\n\[\]{}]*"\]|    end|        \w+\["[^"\n\[\]{}]*"\]|    \w+ (-->|<-->)(\|"[^"\n|]*"\|)? \w+)$`)
)

func checkMermaid(t *testing.T, src string, re *regexp.Regexp) {
	t.Helper()
	for _, l := range strings.Split(strings.TrimRight(src, "\n"), "\n") {
		if !re.MatchString(l) {
			t.Errorf("line is not valid Mermaid: %q", l)
		}
	}
}

func TestMermaidIsWellFormedEvenForHostileNames(t *testing.T) {
	m := load(t)
	m.Entities[0].Name = `Bad "Name" {x}`
	m.Entities[0].Module = `Mod "] <b>`
	m.Entities[0].Fields[0].Name = "2nd field!"
	m.Relationships = append(m.Relationships, Relationship{From: m.Entities[0].Name, To: "Vendor", Cardinality: "one_to_many", Label: "a \"b\" | c"})
	checkMermaid(t, ERDiagram(m), erLine)
	checkMermaid(t, ModuleDiagram(m), flowLine)
	checkMermaid(t, ERDiagram(load(t)), erLine)
	checkMermaid(t, ModuleDiagram(load(t)), flowLine)
}

func TestDDLRules(t *testing.T) {
	d := GenerateDDL(load(t))
	for _, want := range []string{
		`create table "purchase_orders"`,
		`"vendor_id" uuid not null`,
		`"status" text check ("status" in ('Draft', 'Pending Approval', 'Approved', 'O''Brien'))`, // quote escaped
		`"total_amount" numeric(18,2),  -- assumed: inferred from the document`,
		`create table "items_vendors"`, // junction for the many-to-many
		`-- assumed: guess`,
		`foreign key ("purchase_order_id") references "purchase_orders"`,
		`-- assumed: mentioned only in a diagram (entity ApprovalLog)`,
	} {
		if !strings.Contains(d.SQL, want) && !strings.Contains(d.SQL, strings.Replace(want, "items_vendors", "item_vendor", 1)) {
			t.Errorf("DDL lacks %q", want)
		}
	}
	// one FK per reference/relationship pair, not two (PurchaseOrder.vendor + Vendor->PurchaseOrder)
	if n := strings.Count(d.SQL, `("vendor_id") references`); n != 1 {
		t.Errorf("want 1 vendor_id FK, got %d", n)
	}
}

func TestEndpointActionsAreValidated(t *testing.T) {
	m := load(t)
	eps, warns := Endpoints(m, []ActionProposal{
		{Entity: "PurchaseOrder", Name: "submit", Description: "Send for approval", PermissionAction: "edit"},
		{Entity: "purchaseorder", Name: "Approve It", PermissionAction: "approve"},
		{Entity: "Spaceship", Name: "launch"},
		{Entity: "Vendor", Name: "!!!"},
		{Entity: "PurchaseOrder", Name: "submit"},
		{Entity: "Vendor", Name: "block", PermissionAction: "sudo"},
	})
	got := map[string]Endpoint{}
	for _, e := range eps {
		got[e.Method+" "+e.Path] = e
	}
	if _, ok := got["POST /purchase-orders/{id}/submit"]; !ok {
		t.Error("submit action missing")
	}
	if e := got["POST /purchase-orders/{id}/approve-it"]; strings.Join(e.Roles, ",") != "Approver" {
		t.Errorf("approve roles: %v", e.Roles)
	}
	if _, ok := got["POST /vendors/{id}/block"]; !ok {
		t.Error("block should be kept with the bad permission cleared")
	}
	if len(warns) != 4 {
		t.Errorf("want 4 warnings (unknown entity, bad name, duplicate, bad permission), got %v", warns)
	}
	for k := range got {
		if strings.Contains(k, "spaceship") {
			t.Error("action for unknown entity kept")
		}
	}
	if len(eps) != 8*5+3 {
		t.Errorf("want 40 CRUD + 3 actions, got %d", len(eps))
	}
}

func TestFolderTreeModuleFilterAndStacks(t *testing.T) {
	m := load(t)
	n, err := FolderTree(m, "go", "inventory")
	if err != nil {
		t.Fatal(err)
	}
	txt := n.Text()
	if !strings.Contains(txt, "goods_receipt.go") || strings.Contains(txt, "purchase_order") {
		t.Errorf("module filter wrong:\n%s", txt)
	}
	if _, err := FolderTree(m, "cobol", ""); err == nil {
		t.Error("unknown stack accepted")
	}
}

func TestModuleRows(t *testing.T) {
	rows := ModuleRows(load(t))
	got := map[string]ModuleRow{}
	for _, r := range rows {
		got[r.Name] = r
	}
	p := got["Procurement"]
	if p.Entities != 5 || p.Screens != 2 || strings.Join(p.Roles, ",") != "Approver,Requester" {
		t.Errorf("Procurement row: %+v", p)
	}
	if inv := got["Inventory"]; inv.Entities != 2 || strings.Join(inv.Roles, ",") != "Storekeeper" {
		t.Errorf("Inventory row: %+v", inv)
	}
	if got["Unassigned"].Entities != 1 {
		t.Errorf("Unassigned row: %+v", got["Unassigned"])
	}
}
