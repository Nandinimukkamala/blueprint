package tools

import (
	"strings"
	"testing"
)

const hideModel = `{"entities":[{"name":"PurchaseOrderLine","fields":[{"name":"item"},{"name":"unitPrice"}]}],
"screens":[{"name":"F","entity":"PurchaseOrderLine","fields":[{"label":"Item","entity_field":"item"},{"label":"Price","entity_field":"unitPrice"}]}],
"field_restrictions":[{"role":"Storekeeper","entity":"PurchaseOrderLine","field":"unitPrice","restriction":"hidden"},
{"role":"Requester","entity":"PurchaseOrderLine","field":"item","restriction":"readonly"}]}`

func TestHideFieldsRemovesOnlyTheRolesHiddenFields(t *testing.T) {
	out, err := HideFields([]byte(hideModel), "Storekeeper")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "unitPrice") || strings.Contains(s, "Price") || strings.Contains(s, "field_restrictions") || !strings.Contains(s, `"item"`) {
		t.Fatalf("hidden field leaked or too much removed: %s", s)
	}
	other, _ := HideFields([]byte(hideModel), "Requester") // read-only is not hidden
	if !strings.Contains(string(other), "unitPrice") {
		t.Fatalf("a readonly or other-role restriction must not hide fields: %s", other)
	}
}
