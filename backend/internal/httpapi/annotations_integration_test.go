//go:build integration

package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"blueprint/internal/model"
)

func squash(s string) string {
	return model.NormalizeWS(strings.NewReplacer("*", "", "_", "", "`", "").Replace(s))
}

// Offsets slice the chunk text back to the quote; the sample's "must not be visible" rule is annotated or listed as uncovered.
func TestAnnotationsOffsetsAndUncoveredSentences(t *testing.T) {
	a := analyzed(t)
	code, b := a.do("GET", "/api/projects/"+a.pid+"/annotations", a.token, nil)
	if code != 200 {
		t.Fatalf("annotations %d %s", code, b)
	}
	var an struct {
		Documents []struct {
			DocumentID string `json:"document_id"`
			Chunks     []struct {
				ChunkID string `json:"chunk_id"`
				Spans   []struct {
					EvidenceID  string `json:"evidence_id"`
					Start, End  *int
					Approximate bool
				}
			}
		}
		PossibleGaps []struct {
			ChunkID    string `json:"chunk_id"`
			Start, End int
		} `json:"possible_gaps"`
	}
	if err := json.Unmarshal(b, &an); err != nil || len(an.Documents) == 0 {
		t.Fatalf("decode %v %s", err, b)
	}
	text := map[string][]rune{} // chunk id -> text
	var docID string
	for _, d := range an.Documents {
		docID = d.DocumentID
		_, cb := a.do("GET", "/api/documents/"+d.DocumentID+"/content", a.token, nil)
		var c struct{ Chunks []struct{ ID, Text string } }
		if err := json.Unmarshal(cb, &c); err != nil || len(c.Chunks) == 0 {
			t.Fatalf("content %v %s", err, cb)
		}
		for _, ch := range c.Chunks {
			text[ch.ID] = []rune(ch.Text)
		}
	}
	checked := 0
	covered := map[string][][2]int{}
	for _, d := range an.Documents {
		for _, ch := range d.Chunks {
			for _, sp := range ch.Spans {
				if sp.Start == nil {
					if !sp.Approximate {
						t.Errorf("null offsets must be marked approximate: %+v", sp)
					}
					continue
				}
				_, eb := a.do("GET", "/api/evidence/"+sp.EvidenceID, a.token, nil)
				var ev struct{ Quote string }
				json.Unmarshal(eb, &ev)
				if got := squash(string(text[ch.ChunkID][*sp.Start:*sp.End])); got != squash(ev.Quote) {
					t.Errorf("offsets give %q, quote is %q", got, ev.Quote)
				}
				covered[ch.ChunkID] = append(covered[ch.ChunkID], [2]int{*sp.Start, *sp.End})
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("no located span was checked")
	}
	// the sample's rule about prices: annotated (a span overlaps it) or listed as uncovered
	const rule = "Prices and amounts must not be visible to the Storekeeper"
	found := false
	for id, tx := range text {
		i := strings.Index(string(tx), rule)
		if i < 0 {
			continue
		}
		found = true
		s := len([]rune(string(tx)[:i]))
		e := s + len([]rune(rule))
		ok := false
		for _, c := range covered[id] {
			ok = ok || (c[0] < e && c[1] > s)
		}
		for _, g := range an.PossibleGaps {
			ok = ok || (g.ChunkID == id && g.Start <= s && g.End >= e)
		}
		if !ok {
			t.Errorf("the price rule is neither annotated nor listed as uncovered")
		}
	}
	if !found {
		t.Fatalf("rule text not in document %s", docID)
	}
	other := a.register("b@example.com")
	if code, _ := a.do("GET", "/api/projects/"+a.pid+"/annotations", other, nil); code != 404 {
		t.Errorf("another user's annotations: %d", code)
	}
	if code, _ := a.do("GET", "/api/documents/"+docID+"/content", other, nil); code != 404 {
		t.Errorf("another user's content: %d", code)
	}
}

// A person's manual item (from a selection) keeps its quote, shows in the model and annotations, survives a new analysis, and can be removed.
func TestManualItemsSurviveReanalysis(t *testing.T) {
	a := analyzed(t)
	_, b := a.do("GET", "/api/projects/"+a.pid+"/documents", a.token, nil)
	var docs struct{ Items []struct{ ID string } }
	json.Unmarshal(b, &docs)
	_, cb := a.do("GET", "/api/documents/"+docs.Items[0].ID+"/content", a.token, nil)
	var c struct{ Chunks []struct{ ID, Text string } }
	json.Unmarshal(cb, &c)
	const phrase = "Prices and amounts must not be visible to the Storekeeper"
	var chunk string
	var start, end int
	for _, ch := range c.Chunks {
		if i := strings.Index(ch.Text, phrase); i >= 0 {
			chunk, start = ch.ID, len([]rune(ch.Text[:i]))
			end = start + len([]rune(phrase))
		}
	}
	if chunk == "" {
		t.Fatal("phrase not found")
	}
	post := func(token string, body map[string]any) int {
		code, _ := a.do("POST", "/api/projects/"+a.pid+"/manual-items", token, body)
		return code
	}
	sel := map[string]any{"chunk_id": chunk, "start": start, "end": end}
	if code := post(a.token, map[string]any{"action": "add", "subject_type": "entity", "name": "PriceRule", "new_value": "from the document", "selection": sel}); code != 201 {
		t.Fatalf("add %d", code)
	}
	if code := post(a.token, map[string]any{"action": "attach", "subject_type": "entity", "name": "Vendor", "selection": sel}); code != 201 {
		t.Fatalf("attach %d", code)
	}
	for body, want := range map[string]int{
		`{"action":"add","subject_type":"screen","name":"X","selection":{"chunk_id":"` + chunk + `","start":0,"end":5}}`:            400, // screens cannot be added
		`{"action":"add","subject_type":"entity","name":"X","selection":{"chunk_id":"` + chunk + `","start":0,"end":99999999}}`:     400, // outside the chunk
		`{"action":"add","subject_type":"permission","name":"only|two","selection":{"chunk_id":"` + chunk + `","start":0,"end":5}}`: 400,
	} {
		code, _ := a.do("POST", "/api/projects/"+a.pid+"/manual-items", a.token, json.RawMessage(body))
		if code != want {
			t.Errorf("%s -> %d, want %d", body, code, want)
		}
	}
	if code := post(a.register("other@example.com"), map[string]any{"action": "add", "subject_type": "entity", "name": "Z", "selection": sel}); code != 404 {
		t.Errorf("another user's project: %d", code)
	}

	check := func(label string) {
		_, mb := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
		var m struct {
			Entities []struct {
				Name, Status string
				Evidence     []struct{ ID, Quote string }
			}
		}
		json.Unmarshal(mb, &m)
		var pr, vendorAttached bool
		var evID string
		for _, e := range m.Entities {
			if e.Name == "PriceRule" && e.Status == "stated" && len(e.Evidence) == 1 && squash(e.Evidence[0].Quote) == phrase {
				pr, evID = true, e.Evidence[0].ID
			}
			if e.Name == "Vendor" {
				for _, ev := range e.Evidence {
					vendorAttached = vendorAttached || squash(ev.Quote) == phrase
				}
			}
		}
		if !pr || !vendorAttached {
			t.Fatalf("%s: PriceRule=%v vendorAttached=%v\n%s", label, pr, vendorAttached, mb)
		}
		code, eb := a.do("GET", "/api/evidence/"+evID, a.token, nil)
		var ev struct {
			QuoteStart, QuoteEnd int `json:"quote_start"`
		}
		if code != 200 || json.Unmarshal(eb, &ev) != nil {
			t.Fatalf("%s: evidence %d %s", label, code, eb)
		}
		_, ab := a.do("GET", "/api/projects/"+a.pid+"/annotations", a.token, nil)
		if !strings.Contains(string(ab), evID) {
			t.Errorf("%s: no annotation for the manual quote", label)
		}
		for _, g := range gapsOf(t, ab) {
			if g.ChunkID == chunk && g.Start <= start && g.End >= end {
				t.Errorf("%s: the sentence is annotated now and must not be a possible gap", label)
			}
		}
	}
	check("before re-analysis")
	_, v := a.analyze()
	a.waitRun(v, "done")
	check("after re-analysis")

	// dismissing a gap removes it from the list
	_, ab := a.do("GET", "/api/projects/"+a.pid+"/annotations", a.token, nil)
	gaps := gapsOf(t, ab)
	if len(gaps) > 0 {
		if code, _ := a.do("POST", "/api/projects/"+a.pid+"/possible-gaps/dismiss", a.token, map[string]any{"chunk_id": gaps[0].ChunkID, "start": gaps[0].Start, "end": gaps[0].End}); code != 204 {
			t.Fatalf("dismiss %d", code)
		}
		_, ab2 := a.do("GET", "/api/projects/"+a.pid+"/annotations", a.token, nil)
		if len(gapsOf(t, ab2)) != len(gaps)-1 {
			t.Errorf("dismissed gap still listed")
		}
	}
	if code, _ := a.do("DELETE", "/api/projects/"+a.pid+"/manual-items?action=add&subject_type=entity&name=PriceRule", a.token, nil); code != 204 {
		t.Errorf("delete %d", code)
	}
	_, mb := a.do("GET", "/api/projects/"+a.pid+"/model", a.token, nil)
	if strings.Contains(string(mb), "PriceRule") {
		t.Error("removed manual entity still in the model")
	}
}

type gap struct {
	ChunkID    string `json:"chunk_id"`
	Start, End int
}

func gapsOf(t *testing.T, ab []byte) []gap {
	var an struct {
		PossibleGaps []gap `json:"possible_gaps"`
	}
	if err := json.Unmarshal(ab, &an); err != nil {
		t.Fatal(err)
	}
	return an.PossibleGaps
}

// firstChunk returns the id and rune length of the first chunk of the project's first document.
func firstChunk(t *testing.T, a *analysisEnv, pid, token string) (string, int) {
	t.Helper()
	_, b := a.do("GET", "/api/projects/"+pid+"/documents", token, nil)
	var docs struct{ Items []struct{ ID string } }
	json.Unmarshal(b, &docs)
	_, cb := a.do("GET", "/api/documents/"+docs.Items[0].ID+"/content", token, nil)
	var c struct{ Chunks []struct{ ID, Text string } }
	json.Unmarshal(cb, &c)
	return c.Chunks[0].ID, len([]rune(c.Chunks[0].Text))
}

// The manual-item and dismiss endpoints refuse bad ranges, chunks of another project and other users' projects.
func TestManualEndpointsRejectBadSelections(t *testing.T) {
	a := analyzed(t)
	chunk, n := firstChunk(t, a, a.pid, a.token)
	// a second project of the same user: its chunk is not part of the first project
	pid2 := a.project(a.token)
	if code, b := a.upload(a.token, pid2, "other.md", []byte("# Other\n\nThe warehouse team counts stock every Friday afternoon.\n")); code != 201 {
		t.Fatalf("upload %d %s", code, b)
	}
	foreign, _ := firstChunk(t, a, pid2, a.token)
	stranger := a.register("stranger@example.com")
	item := func(c string, s, e int) map[string]any {
		return map[string]any{"action": "add", "subject_type": "entity", "name": "X", "selection": map[string]any{"chunk_id": c, "start": s, "end": e}}
	}
	base := "/api/projects/" + a.pid
	cases := []struct {
		name  string
		token string
		body  map[string]any
		want  int
	}{
		{"end past chunk", a.token, item(chunk, 0, n+1), 400},
		{"start past chunk", a.token, item(chunk, n+5, n+9), 400},
		{"negative start", a.token, item(chunk, -1, 5), 400},
		{"empty range", a.token, item(chunk, 4, 4), 400},
		{"reversed range", a.token, item(chunk, 9, 4), 400},
		{"chunk of another project", a.token, item(foreign, 0, 5), 404},
		{"chunk id not a uuid", a.token, item("nope", 0, 5), 400},
		{"another user's project", stranger, item(chunk, 0, 5), 404},
	}
	for _, c := range cases {
		if code, _ := a.do("POST", base+"/manual-items", c.token, c.body); code != c.want {
			t.Errorf("add, %s: %d, want %d", c.name, code, c.want)
		}
	}
	sel := func(c string, s, e int) map[string]any { return map[string]any{"chunk_id": c, "start": s, "end": e} }
	for name, tc := range map[string]struct {
		token string
		body  map[string]any
		want  int
	}{
		"dismiss: negative start": {a.token, sel(chunk, -1, 5), 400},
		"dismiss: reversed":       {a.token, sel(chunk, 9, 4), 400},
		"dismiss: other project":  {a.token, sel(foreign, 0, 5), 404},
		"dismiss: other user":     {stranger, sel(chunk, 0, 5), 404},
	} {
		if code, _ := a.do("POST", base+"/possible-gaps/dismiss", tc.token, tc.body); code != tc.want {
			t.Errorf("%s: %d, want %d", name, code, tc.want)
		}
	}
	// the owner's valid item exists, so a stranger's delete must be refused and leave it alone
	if code, _ := a.do("POST", base+"/manual-items", a.token, item(chunk, 0, 5)); code != 201 {
		t.Fatalf("valid add %d", code)
	}
	q := "/manual-items?action=add&subject_type=entity&name=X"
	if code, _ := a.do("DELETE", base+q, stranger, nil); code != 404 {
		t.Errorf("another user's delete: %d", code)
	}
	if code, _ := a.do("DELETE", base+q, a.token, nil); code != 204 {
		t.Errorf("owner delete: %d", code)
	}
	if code, _ := a.do("DELETE", base+q, a.token, nil); code != 404 {
		t.Errorf("delete of a missing item: %d", code)
	}
}
