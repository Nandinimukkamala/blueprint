package analyst

import (
	"testing"

	"blueprint/internal/model"
)

func dent(name string, ev string, fs ...model.Field) model.Entity {
	e := model.Entity{Name: name, Fields: fs}
	if ev != "" {
		e.Evidence = []model.Evidence{{ChunkID: "c1", Quote: ev}}
	}
	return e
}

func fld(n, t string) model.Field { return model.Field{Name: n, Type: t} }

func TestDeriveReferenceField(t *testing.T) {
	got := deriveRelationships([]model.Entity{dent("PurchaseOrder", "A PO has a vendor.", fld("vendor", "reference")), dent("Vendor", "")}, nil)
	if len(got) != 1 || got[0].From != "Vendor" || got[0].To != "PurchaseOrder" || got[0].Cardinality != "one_to_many" || got[0].Status != model.Stated || len(got[0].Evidence) != 1 {
		t.Fatalf("%+v", got)
	}
	// without any quote on the owner it can only be assumed
	got = deriveRelationships([]model.Entity{dent("PurchaseOrder", "", fld("vendor", "reference")), dent("Vendor", "")}, nil)
	if len(got) != 1 || got[0].Status != model.Assumed || got[0].Reason == "" {
		t.Fatalf("%+v", got)
	}
}

func TestDeriveHeaderLines(t *testing.T) {
	got := deriveRelationships([]model.Entity{dent("GoodsReceipt", "A receipt has one or more lines."), dent("GoodsReceiptLine", "")}, nil)
	if len(got) != 1 || got[0].Cardinality != "one_to_many" || got[0].Status != model.Stated {
		t.Fatalf("%+v", got)
	}
	got = deriveRelationships([]model.Entity{dent("Invoice", "Invoices are paid."), dent("InvoiceLine", "")}, nil)
	if len(got) != 1 || got[0].Status != model.Assumed {
		t.Fatalf("%+v", got)
	}
}

func TestDeriveEntityNameInFieldName(t *testing.T) {
	ents := []model.Entity{dent("Invoice", "", fld("vendorId", "string"), fld("vendorNote", "string")), dent("Vendor", "")}
	got := deriveRelationships(ents, nil)
	if len(got) != 1 || got[0].From != "Vendor" || got[0].Status != model.Assumed {
		t.Fatalf("%+v", got)
	}
	// negative: vendorNote alone must not link anything
	if got := deriveRelationships([]model.Entity{dent("Invoice", "", fld("vendorNote", "string")), dent("Vendor", "")}, nil); len(got) != 0 {
		t.Fatalf("vendorNote created %+v", got)
	}
}

func TestDeriveSkipsPairsTheModelAlreadyHas(t *testing.T) {
	have := []model.Relationship{{From: "Vendor", To: "PurchaseOrder", Cardinality: "one_to_many", Label: "receives"}}
	if got := deriveRelationships([]model.Entity{dent("PurchaseOrder", "q", fld("vendor", "reference")), dent("Vendor", "")}, have); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
