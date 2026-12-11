package analyst

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"blueprint/internal/llm"
	"blueprint/internal/scope"
	"blueprint/internal/store"
)

type memMaps struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memMaps) MapOutputGet(_ context.Context, _, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[key]
	return b, ok, nil
}
func (m *memMaps) MapOutputPut(_ context.Context, _, key string, out []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	m.data[key] = out
	return nil
}

// A fresh LLM cache per run, so only the map-output store can explain a skipped call.
func runWith(t *testing.T, f *llm.Fake, chunks []store.ChunkRef, maps MapStore) (string, Summary) {
	t.Helper()
	cfg := testCfg()
	cfg.Maps = maps
	cfg.Model = "fake:test"
	m, s, err := Run(scope.WithProjectID(context.Background(), "p1"), newClient(f, llm.NewMemStore()), chunks, cfg, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	return dump(m), s
}

func TestEditingOneChunkCallsTheModelOnlyForItsBatch(t *testing.T) {
	chunks := sampleChunks(t)
	if len(MakeBatches(chunks, testCfg().BatchTokens)) != 2 {
		t.Fatal("the sample is expected to make two batches")
	}
	f := installFixtures(t, "po", chunks, testCfg(), nil)
	maps := &memMaps{}

	_, s1 := runWith(t, f, chunks, maps)
	if got := f.Calls(); got != 2 || s1.Reused != 0 {
		t.Fatalf("first run: %d calls, %d reused; want 2 and 0", got, s1.Reused)
	}

	edited := append([]store.ChunkRef(nil), chunks...)
	edited[1].Text += "\n\nThe buyer may also attach a note to an order."
	installFixturesInto(t, f, "po", edited, testCfg(), nil)
	before := f.Calls()
	gotInc, s2 := runWith(t, f, edited, maps)
	if calls := f.Calls() - before; calls != 1 || s2.Reused != 1 {
		t.Fatalf("after editing one chunk: %d model calls, %d batches reused; want 1 and 1", calls, s2.Reused)
	}

	// the incremental result is the full-run result on the same text
	full, s3 := runWith(t, f, edited, nil)
	if gotInc != full {
		t.Fatalf("incremental and full results differ:\n--- incremental\n%s\n--- full\n%s", gotInc, full)
	}
	if s3.Reused != 0 {
		t.Fatalf("a run without a store reuses nothing, got %d", s3.Reused)
	}
}

func TestAnotherModelOrAnotherProjectNeverReusesAnOutput(t *testing.T) {
	chunks := sampleChunks(t)
	b := MakeBatches(chunks, testCfg().BatchTokens)[0]
	a := (&mapReuse{projectID: "p1", model: "m1"}).key(b)
	if a == (&mapReuse{projectID: "p1", model: "m2"}).key(b) {
		t.Fatal("the model is part of the key")
	}
	edited := b
	edited.Chunks = append([]store.ChunkRef(nil), b.Chunks...)
	edited.Chunks[0].Text += " changed"
	if a == (&mapReuse{projectID: "p1", model: "m1"}).key(edited) {
		t.Fatal("the text is part of the key")
	}
}

func TestBatchCutsLineUpAgainAfterAnEdit(t *testing.T) {
	var chunks []store.ChunkRef
	for i := 0; i < 80; i++ {
		chunks = append(chunks, store.ChunkRef{ID: fmt.Sprint(i), DocumentID: "d", HeadingPath: fmt.Sprintf("S%d", i), Text: fmt.Sprintf("Section %d. %s", i, strings.Repeat("word ", 150+i%7*20))})
	}
	edited := append([]store.ChunkRef(nil), chunks...)
	edited[40].Text += " One more sentence that changes the size of this chunk."
	keys := func(bs []Batch) map[string]bool {
		out := map[string]bool{}
		for _, b := range bs {
			out[(&mapReuse{}).key(b)] = true
		}
		return out
	}
	before, after := MakeBatches(chunks, 800), MakeBatches(edited, 800)
	old, same := keys(before), 0
	for k := range keys(after) {
		if old[k] {
			same++
		}
	}
	if len(before) < 10 {
		t.Fatalf("test needs many batches, got %d", len(before))
	}
	if changed := len(after) - same; changed > 3 {
		t.Fatalf("one edited chunk changed %d of %d batches; the cuts should line up again within a few batches", changed, len(after))
	}
}

func TestEstimateTokensCostsDigitsAndNonASCIIMore(t *testing.T) {
	prose := strings.Repeat("order ", 100)     // 600 letters and spaces
	table := strings.Repeat("|1|2|3|4|5|", 55) // about the same length of pipes and digits
	cjk := strings.Repeat("订单", 300)           // 600 non-ASCII characters
	p, tb, c := EstimateTokens(prose), EstimateTokens(table), EstimateTokens(cjk)
	if !(p < tb && tb < c) {
		t.Fatalf("expected prose < table < CJK, got %d, %d, %d", p, tb, c)
	}
}

// An incremental re-analysis gives the same model as a full run on the same text, for an edit in either batch,
// including an edit that changes what the model finds (a new entity), and for no edit at all (the golden model).
func TestIncrementalResultEqualsFullRunOnTheSameText(t *testing.T) {
	chunks := sampleChunks(t)
	golden := func() string { // the full run on the original text
		f := installFixtures(t, "po", chunks, testCfg(), nil)
		d, _ := runWith(t, f, chunks, nil)
		return d
	}()
	addCarrier := func(batch int, raw map[string]any) { // the edited batch now also yields a Carrier entity
		ents, _ := raw["entities"].([]any)
		if len(ents) == 0 {
			t.Fatalf("batch %d fixture has no entities", batch)
		}
		var copyOf map[string]any
		b, _ := json.Marshal(ents[0])
		_ = json.Unmarshal(b, &copyOf)
		copyOf["name"], copyOf["aliases"], copyOf["fields"] = "Carrier", []any{}, []any{}
		raw["entities"] = append(ents, copyOf)
	}
	for _, tc := range []struct {
		name  string
		chunk int
		edit  func(int, map[string]any)
	}{{"no change", -1, nil}, {"edit in the first batch", 0, addCarrier}, {"edit in the second batch", len(chunks) - 1, addCarrier}} {
		t.Run(tc.name, func(t *testing.T) {
			text := append([]store.ChunkRef(nil), chunks...)
			var edit func(int, map[string]any)
			if tc.chunk >= 0 {
				text[tc.chunk].Text += "\n\nA Carrier delivers the ordered goods."
				batch := -1
				for _, b := range MakeBatches(text, testCfg().BatchTokens) {
					for _, c := range b.Chunks {
						if c.ID == text[tc.chunk].ID {
							batch = b.Index
						}
					}
				}
				edit = func(i int, raw map[string]any) {
					if i == batch {
						tc.edit(i, raw)
					}
				}
			}
			f := installFixtures(t, "po", chunks, testCfg(), nil) // the original batches, for the first run
			maps := &memMaps{}
			runWith(t, f, chunks, maps)
			installFixturesInto(t, f, "po", text, testCfg(), edit)
			inc, s := runWith(t, f, text, maps)
			fullFake := installFixtures(t, "po", text, testCfg(), edit)
			full, _ := runWith(t, fullFake, text, nil)
			if inc != full {
				t.Fatalf("incremental and full runs differ:\n--- incremental\n%s\n--- full\n%s", inc, full)
			}
			if tc.chunk < 0 {
				if inc != golden || s.Reused != 2 {
					t.Fatalf("with no edit everything is reused and equals the original model (reused %d)", s.Reused)
				}
			} else if inc == golden || !strings.Contains(inc, "Carrier") {
				t.Fatalf("the edit must change the model, or this test proves nothing")
			}
		})
	}
}
