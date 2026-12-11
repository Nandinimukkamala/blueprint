package analyst

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"blueprint/internal/llm"
	"blueprint/internal/model"
	"blueprint/internal/store"
)

func TestNames(t *testing.T) {
	tests := []struct{ in, entity, pascal, field string }{
		{"Purchase Orders", "PurchaseOrder", "PurchaseOrders", "purchaseOrders"},
		{"purchase_order_line", "PurchaseOrderLine", "PurchaseOrderLine", "purchaseOrderLine"},
		{"PurchaseOrderLines", "PurchaseOrderLine", "PurchaseOrderLines", "purchaseOrderLines"},
		{"Vendor", "Vendor", "Vendor", "vendor"},
		{"supplier", "Supplier", "Supplier", "supplier"},
		{"Categories", "Category", "Categories", "categories"},
		{"Addresses", "Address", "Addresses", "addresses"},
		{"Boxes", "Box", "Boxes", "boxes"},
		{"Status", "Status", "Status", "status"},
		{"Analysis", "Analysis", "Analysis", "analysis"},
		{"Class", "Class", "Class", "class"},
		{"Vendor Code", "VendorCode", "VendorCode", "vendorCode"},
		{"PO number", "PONumber", "PONumber", "poNumber"},
		{"tax registration number", "TaxRegistrationNumber", "TaxRegistrationNumber", "taxRegistrationNumber"},
		{"Procurement Manager", "ProcurementManager", "ProcurementManager", "procurementManager"},
		{"", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := EntityName(tt.in); got != tt.entity {
				t.Errorf("EntityName = %q, want %q", got, tt.entity)
			}
			if got := PascalCase(tt.in); got != tt.pascal {
				t.Errorf("PascalCase = %q, want %q", got, tt.pascal)
			}
			if got := FieldName(tt.in); got != tt.field {
				t.Errorf("FieldName = %q, want %q", got, tt.field)
			}
		})
	}
}

func TestSimilarity(t *testing.T) {
	if Similarity("Vendor", "vendor") != 1 || Similarity("abc", "xyz") != 0 || Similarity("", "") != 0 {
		t.Fatal("basic similarity")
	}
	// composition pairs (header/line) share most trigrams but are different things:
	// the default threshold must stay above them
	for _, p := range [][2]string{{"PurchaseOrder", "PurchaseOrderLine"}, {"GoodsReceipt", "GoodsReceiptLine"}} {
		if s := Similarity(p[0], p[1]); s < 0.7 || s >= 0.8 {
			t.Errorf("%s vs %s = %.2f; expected in [0.7, 0.8) so the 0.8 default stays above them", p[0], p[1], s)
		}
	}
}

// sections: chunk 0 stands alone, chunks 1 and 2 are two parts of one section that would not fit after chunk 0.
func sections() []store.ChunkRef {
	mk := func(id, path string, tokens int) store.ChunkRef {
		return store.ChunkRef{ID: id, DocumentID: "d", HeadingPath: path, Text: strings.Repeat("x", 4*tokens)}
	}
	return []store.ChunkRef{mk("0", "A", 400), mk("1", "B", 300), mk("2", "B", 300)}
}

func TestMakeBatches(t *testing.T) {
	mk := func(sizes ...int) []store.ChunkRef {
		var out []store.ChunkRef
		for i, n := range sizes {
			out = append(out, store.ChunkRef{ID: fmt.Sprint(i), Text: strings.Repeat("x", 4*n)}) // 4 letters are about 1 token
		}
		return out
	}
	ids := func(bs []Batch) string {
		var parts []string
		for _, b := range bs {
			var in []string
			for _, c := range b.Chunks {
				in = append(in, c.ID)
			}
			parts = append(parts, strings.Join(in, ","))
		}
		return strings.Join(parts, "|")
	}
	defer func(f func(store.ChunkRef) bool) { cutAfter = f }(cutAfter)
	cutAfter = func(store.ChunkRef) bool { return false } // content-defined cuts have their own tests
	limit := 1000 + chunkOverheadTokens*2
	tests := []struct {
		name  string
		in    []store.ChunkRef
		limit int
		want  string
	}{
		{"empty", nil, limit, ""},
		{"one", mk(100), limit, "0"},
		{"fits together", mk(400, 400), limit, "0,1"},
		{"splits when full, order kept", mk(600, 600, 600), limit, "0|1|2"},
		{"oversize chunk gets its own batch", mk(100, 5000, 100), limit, "0|1|2"},
		{"greedy packing", mk(280, 280, 280, 280), limit, "0,1,2|3"},
		{"a section is not split when the limit forces a cut", sections(), limit, "0|1,2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bs := MakeBatches(tt.in, tt.limit)
			if got := ids(bs); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
			for i, b := range bs {
				if b.Index != i {
					t.Fatalf("batch index %d at position %d", b.Index, i)
				}
			}
		})
	}
}

func ent(name string, aliases []string, status string, fields ...model.Field) model.Entity {
	return model.Entity{Name: name, Aliases: aliases, Status: status, Fields: fields,
		Evidence: []model.Evidence{{ChunkID: "chunk-0", Quote: "quote for " + name}}}
}

func newReducer(c llm.Client, threshold float64, col *collector) *reducer {
	return &reducer{client: c, threshold: threshold, warn: col.warn}
}

func TestSupplierAndVendorBecomeOneEntityWithAnAlias(t *testing.T) {
	tests := []struct {
		name  string
		parts []model.Model
	}{
		{"declared alias", []model.Model{
			{Entities: []model.Entity{ent("Vendor", []string{"Supplier"}, "stated")}},
			{Entities: []model.Entity{ent("Supplier", nil, "stated")}},
		}},
		{"plural and spaced spellings", []model.Model{
			{Entities: []model.Entity{ent("Vendors", []string{"Suppliers"}, "stated")}},
			{Entities: []model.Entity{ent("supplier", nil, "stated")}},
		}},
		{"alias declared in the other batch", []model.Model{
			{Entities: []model.Entity{ent("Supplier", nil, "stated")}},
			{Entities: []model.Entity{ent("Vendor", []string{"Supplier"}, "stated")}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			col := &collector{}
			m, err := newReducer(&stubClient{}, 0.8, col).reduce(context.Background(), tt.parts)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Entities) != 1 || m.Entities[0].Name != "Vendor" || strings.Join(m.Entities[0].Aliases, ",") != "Supplier" {
				t.Fatalf("got %s", dump(m))
			}
			if got := len(m.Entities[0].Evidence); got != 2 {
				t.Fatalf("evidence from both batches must be kept, got %d", got)
			}
		})
	}
}

func TestEntityFieldsAreUnioned(t *testing.T) {
	a := ent("Vendor", nil, "assumed",
		model.Field{Name: "Vendor Code", Type: "string", Status: "stated"},
		model.Field{Name: "status", Type: "string", Status: "assumed", Reason: "guess"})
	a.Reason = "guess"
	b := ent("Vendor", nil, "stated",
		model.Field{Name: "vendorCode", Type: "reference", Required: true, Status: "stated"},
		model.Field{Name: "Status", Type: "enum", EnumValues: []string{"Active", "Blocked"}, Status: "stated"},
		model.Field{Name: "phone", Type: "string", Status: "stated"})
	b.Description = "a longer description wins"
	m, err := newReducer(&stubClient{}, 0.8, &collector{}).reduce(context.Background(), []model.Model{{Entities: []model.Entity{a}}, {Entities: []model.Entity{b}}})
	if err != nil {
		t.Fatal(err)
	}
	e := m.Entities[0]
	if e.Status != "stated" || e.Reason != "" || e.Description != "a longer description wins" {
		t.Fatalf("entity: %+v", e)
	}
	got := map[string]model.Field{}
	for _, f := range e.Fields {
		got[f.Name] = f
	}
	if len(got) != 3 || got["vendorCode"].Type != "reference" || !got["vendorCode"].Required ||
		got["status"].Type != "enum" || strings.Join(got["status"].EnumValues, ",") != "Active,Blocked" || got["status"].Status != "stated" {
		t.Fatalf("fields: %+v", got)
	}
}

func TestSimilarNamesAskTheModelOnceAndCacheTheAnswer(t *testing.T) {
	parts := []model.Model{
		{Entities: []model.Entity{ent("GoodsReceipt", nil, "stated")}},
		{Entities: []model.Entity{ent("GoodReceipt", nil, "stated")}},
	}
	yes, no := llm.Step{Resp: llm.Response{Text: `{"same": true}`}}, llm.Step{Resp: llm.Response{Text: `{"same": false}`}}
	for name, tt := range map[string]struct {
		step llm.Step
		want int
	}{"same": {yes, 1}, "different": {no, 2}} {
		t.Run(name, func(t *testing.T) {
			f := (&llm.Fake{}).Script(tt.step)
			client := newClient(f, llm.NewMemStore())
			for i := 0; i < 2; i++ { // second run must come from the cache
				m, err := newReducer(client, 0.5, &collector{}).reduce(context.Background(), parts)
				if err != nil || len(m.Entities) != tt.want {
					t.Fatalf("run %d: err=%v entities=%d want %d", i, err, len(m.Entities), tt.want)
				}
			}
			if f.Calls() != 1 {
				t.Fatalf("the answer must be cached: %d calls", f.Calls())
			}
		})
	}
}

func TestMergeQuestionFailureIsTolerated(t *testing.T) {
	parts := []model.Model{{Entities: []model.Entity{ent("GoodsReceipt", nil, "stated"), ent("GoodReceipt", nil, "stated")}}}
	col := &collector{}
	m, err := newReducer(&stubClient{err: fmt.Errorf("provider down")}, 0.5, col).reduce(context.Background(), parts)
	if err != nil || len(m.Entities) != 2 || !strings.Contains(col.joined(), "could not decide") {
		t.Fatalf("err=%v entities=%d warnings=%s", err, len(m.Entities), col.joined())
	}
	if _, err := newReducer(&stubClient{err: llm.ErrBudgetExceeded}, 0.5, col).reduce(context.Background(), parts); err == nil {
		t.Fatal("budget errors must abort the merge")
	}
}

func TestHeaderAndLineEntitiesAreNeverMergedAtDefaultThreshold(t *testing.T) {
	parts := []model.Model{{Entities: []model.Entity{ent("PurchaseOrder", nil, "stated"), ent("PurchaseOrderLine", nil, "stated")}}}
	c := &stubClient{}
	m, err := newReducer(c, 0.8, &collector{}).reduce(context.Background(), parts)
	if err != nil || len(m.Entities) != 2 || c.calls.Load() != 0 {
		t.Fatalf("err=%v entities=%d model calls=%d", err, len(m.Entities), c.calls.Load())
	}
}

func TestRelationshipsAndPermissionsAreDeduplicated(t *testing.T) {
	ev := func(q string) []model.Evidence { return []model.Evidence{{ChunkID: "c", Quote: q}} }
	parts := []model.Model{
		{Entities: []model.Entity{ent("Vendor", nil, "stated"), ent("PurchaseOrder", nil, "stated")},
			Relationships: []model.Relationship{{From: "Vendor", To: "PurchaseOrder", Cardinality: "one_to_many", Status: "assumed", Reason: "r", Evidence: ev("one")}},
			Roles:         []model.Role{{Name: "Approvers", Status: "stated"}},
			Permissions:   []model.Permission{{Role: "Approvers", SubjectType: "entity", Subject: "Purchase Orders", Action: "approve", Status: "stated", Evidence: ev("p1")}}},
		{Relationships: []model.Relationship{{From: "purchase orders", To: "vendors", Cardinality: "one_to_many", Status: "stated", Evidence: ev("two")}},
			Roles:       []model.Role{{Name: "Approver", Status: "stated"}},
			Permissions: []model.Permission{{Role: "approver", SubjectType: "entity", Subject: "PurchaseOrder", Action: "approve", Status: "stated", Evidence: ev("p2")}}},
	}
	m, err := newReducer(&stubClient{}, 0.8, &collector{}).reduce(context.Background(), parts)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Relationships) != 1 || m.Relationships[0].Status != "stated" || len(m.Relationships[0].Evidence) != 2 {
		t.Fatalf("relationships: %+v", m.Relationships)
	}
	if len(m.Roles) != 1 || m.Roles[0].Name != "Approver" || len(m.Permissions) != 1 || len(m.Permissions[0].Evidence) != 2 {
		t.Fatalf("roles %+v permissions %+v", m.Roles, m.Permissions)
	}
}

func TestUnverifiableAssumedItemsKeepTheirReason(t *testing.T) {
	// an item the model explicitly marks assumed (with a reason) needs no quote
	v := newVerifier(map[string]store.ChunkRef{"c1": {ID: "chunk-0", Text: "Each approval decision must be recorded with the person who decided."}}, func(string) {})
	m := v.convert(rawExtraction{Entities: []struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Module      string   `json:"module"`
		Aliases     []string `json:"aliases"`
		Status      string   `json:"status"`
		Reason      string   `json:"reason"`
		Fields      []struct {
			Name       string   `json:"name"`
			Type       string   `json:"type"`
			Required   bool     `json:"required"`
			EnumValues []string `json:"enum_values"`
			Status     string   `json:"status"`
			Reason     string   `json:"reason"`
		} `json:"fields"`
		Evidence []rawEvidence `json:"evidence"`
	}{{Name: "ApprovalLog", Status: "assumed", Reason: "decisions are recorded but no entity is named"}}})
	if len(m.Entities) != 1 || m.Entities[0].Status != "assumed" || m.Entities[0].Reason == "" {
		t.Fatalf("%+v", m.Entities)
	}
}

func TestDomainSkillIsAddedToTheMergePromptOnlyWhenSet(t *testing.T) {
	parts := []model.Model{{Entities: []model.Entity{ent("GoodsReceipt", nil, "stated")}}, {Entities: []model.Entity{ent("GoodReceipt", nil, "stated")}}}
	for domain, want := range map[string]bool{"": false, "GRN = Goods Receipt Note": true} {
		f := (&llm.Fake{}).Script(llm.Step{Resp: llm.Response{Text: `{"same": true}`}})
		r := newReducer(newClient(f, llm.NewMemStore()), 0.5, &collector{})
		r.domain = domain
		if _, err := r.reduce(context.Background(), parts); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(f.Requests()[0].System, "GRN = Goods Receipt Note"); got != want {
			t.Errorf("domain %q: in prompt = %v", domain, got)
		}
	}
}

// Two documents disagree about a field: the merged model must not depend on which batch came first.
func TestContradictingBatchesGiveTheSameModelInEitherOrder(t *testing.T) {
	a := ent("Invoice", nil, "stated", model.Field{Name: "amount", Type: "integer", Status: "stated"})
	b := ent("Invoice", nil, "stated", model.Field{Name: "amount", Type: "decimal", Status: "stated"})
	run := func(x, y model.Entity) model.Field {
		m, err := newReducer(&stubClient{}, 0.8, &collector{}).reduce(context.Background(), []model.Model{{Entities: []model.Entity{x}}, {Entities: []model.Entity{y}}})
		if err != nil || len(m.Entities) != 1 || len(m.Entities[0].Fields) != 1 {
			t.Fatalf("%v %+v", err, m)
		}
		return m.Entities[0].Fields[0]
	}
	if f1, f2 := run(a, b), run(b, a); f1.Type != f2.Type {
		t.Errorf("order changes the outcome: %q vs %q", f1.Type, f2.Type)
	}
}

// The verify stage records where the quote sits; slicing the chunk there gives the quote back (whitespace and emphasis aside).
func TestVerifierRecordsOffsets(t *testing.T) {
	text := "Intro line.\n**Admin:**   has full\naccess to everything."
	v := newVerifier(map[string]store.ChunkRef{"c1": {ID: "chunk-0", Text: text}}, func(string) {})
	evs := v.evidence([]rawEvidence{{ChunkID: "c1", Quote: "Admin: has full access"}})
	if len(evs) != 1 || !evs[0].Located {
		t.Fatalf("evidence %+v", evs)
	}
	got := model.NormalizeWS(strings.ReplaceAll(string([]rune(text)[evs[0].Start:evs[0].End]), "*", ""))
	if got != "Admin: has full access" {
		t.Fatalf("slice %q", got)
	}
}
