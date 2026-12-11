//go:build integration

package httpapi

import (
	"encoding/json"
	"testing"
)

type reviewView struct {
	Items []struct {
		Kind        string
		SubjectType string `json:"subject_type"`
		Name        string
		New         bool
	}
	Overall   struct{ Total, Reviewed int }
	Modules   []struct{ Total, Reviewed int }
	Sentences []struct {
		ChunkID    string `json:"chunk_id"`
		Start, End int
		Text       string
	}
	Baseline *struct {
		Version int
		Note    string
	}
}

func (a *analysisEnv) review() reviewView {
	a.t.Helper()
	code, b := a.do("GET", "/api/projects/"+a.pid+"/review", a.token, nil)
	var r reviewView
	if code != 200 || json.Unmarshal(b, &r) != nil {
		a.t.Fatalf("review %d %s", code, b)
	}
	return r
}

// expectedPending counts the assumed items of the served model plus the undecided non-"assumed" gaps, independently of the queue code.
func (a *analysisEnv) expectedPending(decided map[string]bool) int {
	a.t.Helper()
	_, mb := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
	var m map[string]json.RawMessage
	json.Unmarshal(mb, &m)
	n := 0
	var count func(raw json.RawMessage)
	count = func(raw json.RawMessage) {
		var rows []struct {
			Status string
			Fields json.RawMessage
		}
		json.Unmarshal(raw, &rows)
		for _, r := range rows {
			if r.Status == "assumed" {
				n++
			}
			if r.Fields != nil {
				var fs []struct{ Status string }
				json.Unmarshal(r.Fields, &fs)
				for _, f := range fs {
					if f.Status == "assumed" {
						n++
					}
				}
			}
		}
	}
	for _, k := range []string{"modules", "entities", "relationships", "roles", "screens", "permissions", "field_restrictions"} {
		count(m[k])
	}
	_, gb := a.do("GET", "/api/projects/"+a.pid+"/gaps", a.token, nil)
	var g struct{ Gaps []struct{ ID, Rule string } }
	json.Unmarshal(gb, &g)
	for _, x := range g.Gaps {
		if x.Rule != "assumed" && !decided[x.ID] {
			n++
		}
	}
	return n
}

// The queue holds assumed items plus undecided gaps; a decision (item or gap) moves one item to "reviewed"
// and survives a new analysis; approving a baseline blocks nothing and shows in the review.
func TestReviewQueueDecisionsAndBaseline(t *testing.T) {
	a := newAnalysisEnv(t, 0, false)
	a.installFixtures(500, func(batch int, m map[string]any) { // the clean sample assumes nothing: add one entity and one link
		if batch != 0 {
			return
		}
		m["entities"] = append(m["entities"].([]any), map[string]any{"name": "Invoice", "description": "A bill", "module": "Procurement",
			"aliases": []any{}, "status": "assumed", "reason": "guessed", "fields": []any{}, "evidence": []any{}})
		m["relationships"] = append(m["relationships"].([]any), map[string]any{"from": "Item", "to": "Vendor", "cardinality": "many_to_many",
			"label": "supplied by", "status": "assumed", "reason": "guessed", "evidence": []any{}})
	})
	_, v1 := a.analyze()
	a.waitRun(v1, "done")
	r := a.review()
	if want := a.expectedPending(nil); len(r.Items) != want || want == 0 {
		t.Fatalf("queue has %d items, assumed + gaps = %d", len(r.Items), want)
	}
	if r.Overall.Total != len(r.Items) || r.Overall.Reviewed != 0 {
		t.Fatalf("fresh progress %+v for %d items", r.Overall, len(r.Items))
	}
	var assumed, gap = -1, -1
	for i, it := range r.Items {
		if it.Kind == "assumed" && it.SubjectType == "entity" && assumed < 0 {
			assumed = i
		}
		if it.Kind == "gap" && gap < 0 {
			gap = i
		}
	}
	if assumed < 0 || gap < 0 {
		t.Fatalf("the sample needs an assumed entity and a gap: %+v", r.Items)
	}
	pending := len(r.Items)
	if code, b := a.do("PUT", "/api/projects/"+a.pid+"/overrides", a.token, map[string]any{"subject_type": "entity", "name": r.Items[assumed].Name, "action": "confirm"}); code != 200 {
		t.Fatalf("confirm %d %s", code, b)
	}
	gapID := r.Items[gap].Name
	if code, b := a.do("PUT", "/api/projects/"+a.pid+"/gap-decisions", a.token, map[string]any{"gap_id": gapID, "action": "reject"}); code != 204 {
		t.Fatalf("gap decision %d %s", code, b)
	}
	if code, _ := a.do("PUT", "/api/projects/"+a.pid+"/gap-decisions", a.token, map[string]any{"gap_id": gapID, "action": "bogus"}); code != 400 {
		t.Errorf("bad action: %d", code)
	}
	if code, _ := a.do("PUT", "/api/projects/"+a.pid+"/gap-decisions", a.register("other@example.com"), map[string]any{"gap_id": gapID, "action": "accept"}); code != 404 {
		t.Errorf("another user's project: %d", code)
	}
	check := func(label string) {
		t.Helper()
		r = a.review()
		if want := a.expectedPending(map[string]bool{gapID: true}); len(r.Items) != want || len(r.Items) != pending-2 {
			t.Fatalf("%s: queue %d, assumed + gaps - decided = %d, was %d", label, len(r.Items), want, pending)
		}
		if r.Overall.Reviewed != 2 || r.Overall.Total != pending {
			t.Fatalf("%s: progress %+v, want 2 of %d", label, r.Overall, pending)
		}
		sum := 0
		for _, m := range r.Modules {
			sum += m.Reviewed
		}
		if sum != 2 {
			t.Errorf("%s: per-module reviewed adds up to %d", label, sum)
		}
	}
	check("after deciding")

	_, v := a.analyze()
	a.waitRun(v+0, "done") // re-analysis of the same documents
	check("after re-analysis")

	// undo of a gap decision puts it back
	a.do("PUT", "/api/projects/"+a.pid+"/gap-decisions", a.token, map[string]any{"gap_id": gapID, "action": ""})
	if got := len(a.review().Items); got != pending-1 {
		t.Errorf("after undoing the gap decision: %d items, want %d", got, pending-1)
	}

	// baseline: blocks nothing, shows in the review, later versions mark new items
	if code, _ := a.do("POST", "/api/projects/"+a.pid+"/baseline", a.token, map[string]any{"version": 99}); code != 404 {
		t.Errorf("baseline of a missing version: %d", code)
	}
	if code, b := a.do("POST", "/api/projects/"+a.pid+"/baseline", a.token, map[string]any{"version": 1, "note": "first pass"}); code != 201 {
		t.Fatalf("approve %d %s", code, b)
	}
	if _, v2 := a.analyze(); v2 == 0 {
		t.Fatal("analysis is blocked after approving a baseline")
	}
	if b := a.review().Baseline; b == nil || b.Version != 1 || b.Note != "first pass" {
		t.Errorf("baseline in review: %+v", b)
	}
	code, bb := a.do("GET", "/api/projects/"+a.pid+"/baseline", a.token, nil)
	if code != 200 || !json.Valid(bb) {
		t.Errorf("get baseline %d %s", code, bb)
	}
}
