//go:build integration

package httpapi

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The second version is built from a modified copy of the sample document: the scripted
// analyst then adds an entity, changes a field's type and drops a relationship.
func TestModelDiffBetweenTwoAnalyses(t *testing.T) {
	a := analyzed(t)
	_, b := a.do("GET", "/api/projects/"+a.pid+"/documents", a.token, nil)
	var page struct{ Items []struct{ ID string } }
	json.Unmarshal(b, &page)
	docs := page.Items
	if code, b := a.do("DELETE", "/api/documents/"+docs[0].ID, a.token, nil); code != 204 && code != 200 {
		t.Fatalf("delete %d %s", code, b)
	}
	edited := bytes.Replace(sample(t), []byte("(v1.2)"), []byte("(v1.3)"), 1)
	if code, b := a.upload(a.token, a.pid, "po.md", edited); code != 201 {
		t.Fatalf("upload %d %s", code, b)
	}
	a.installFixtures(500, func(batch int, m map[string]any) {
		if batch != 0 {
			return
		}
		ents := m["entities"].([]any)
		for _, e := range ents {
			e := e.(map[string]any)
			if e["name"] == "Vendor" {
				for _, f := range e["fields"].([]any) {
					if f := f.(map[string]any); f["name"] == "email" {
						f["type"] = "decimal"
					}
				}
			}
		}
		m["entities"] = append(ents, map[string]any{"name": "Invoice", "description": "A bill", "module": "Procurement",
			"aliases": []any{}, "status": "assumed", "reason": "added in the edited document", "fields": []any{}, "evidence": []any{}})
		// a pair no field implies (a derived pair would reappear if dropped)
		m["relationships"] = append(m["relationships"].([]any), map[string]any{"from": "Item", "to": "Vendor", "cardinality": "many_to_many",
			"label": "supplied by", "status": "assumed", "reason": "added in the edited document", "evidence": []any{}})
	})
	_, v := a.analyze()
	a.waitRun(v, "done")

	code, b := a.do("GET", "/api/projects/"+a.pid+"/model/diff?from=1&to=2", a.token, nil)
	if code != 200 {
		t.Fatalf("diff %d %s", code, b)
	}
	var d struct {
		Entities, Fields, Relationships []struct{ Kind, Name, Parent string }
	}
	json.Unmarshal(b, &d)
	if len(d.Entities) != 1 || d.Entities[0].Kind != "added" || d.Entities[0].Name != "Invoice" {
		t.Errorf("entities: %s", b)
	}
	if len(d.Fields) != 1 || d.Fields[0].Kind != "changed" || d.Fields[0].Parent != "Vendor" {
		t.Errorf("fields: %s", b)
	}
	if len(d.Relationships) != 1 || d.Relationships[0].Kind != "added" {
		t.Errorf("relationships: %s", b)
	}
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model/diff?from=1", a.token, nil); code != 400 {
		t.Errorf("missing to: %d", code)
	}
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model/diff?from=1&to=9", a.token, nil); code != 404 {
		t.Errorf("unknown version: %d", code)
	}
	other := a.register("b@example.com")
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/model/diff?from=1&to=2", other, nil); code != 404 {
		t.Errorf("another user's project: %d", code)
	}
}
