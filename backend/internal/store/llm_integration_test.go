//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"blueprint/internal/llm"
	"blueprint/internal/model"
	"blueprint/internal/scope"
	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

// *store.Store must satisfy llm.Store.
func TestStoreBacksLLMService(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	var _ llm.Store = st
	ctx := context.Background()

	if _, ok, err := st.LLMCacheGet(ctx, "k"); ok || err != nil {
		t.Fatalf("empty cache: ok=%v err=%v", ok, err)
	}
	if err := st.LLMCachePut(ctx, "k", []byte(`{"text":"one"}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.LLMCachePut(ctx, "k", []byte(`{"text":"two"}`)); err != nil { // overwrite
		t.Fatal(err)
	}
	if b, ok, _ := st.LLMCacheGet(ctx, "k"); !ok || string(b) != `{"text": "two"}` {
		t.Fatalf("cache value %q ok=%v", b, ok)
	}

	u, _ := st.CreateUser(ctx, "u@example.com", "x")
	p, _ := st.CreateProject(ctx, u.ID, "p", "")
	for i := 0; i < 2; i++ {
		if err := st.LLMAddUsage(ctx, p.ID, 10, 5); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := st.LLMTokensToday(ctx, p.ID); err != nil || n != 30 {
		t.Fatalf("usage %d err=%v", n, err)
	}
	if n, _ := st.LLMTokensToday(ctx, "00000000-0000-0000-0000-000000000000"); n != 0 {
		t.Fatalf("unknown project usage %d", n)
	}

	// end to end: budget enforced from the database
	f := (&llm.Fake{}).Script(llm.Step{Resp: llm.Response{Text: "x", Usage: llm.Usage{InputTokens: 1, OutputTokens: 1}}})
	svc := llm.NewService(llm.Options{Provider: f, Store: st, Budget: 30, RPM: 6000})
	_, err := svc.Generate(scope.WithProjectID(ctx, p.ID), llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}}})
	if err != llm.ErrBudgetExceeded {
		t.Fatalf("want ErrBudgetExceeded, got %v", err)
	}
}

func TestConcurrentAnalysisStartsAllowExactlyOneAndVersionsStayDistinct(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "u@example.com", "x")
	p, _ := st.CreateProject(ctx, u.ID, "p", "")
	if _, err := st.AddDocument(ctx, store.Document{ProjectID: p.ID, Filename: "a.md", Mime: "text/markdown", SizeBytes: 1, ContentHash: "h", Status: "parsed"},
		[]store.ChunkIn{{Ordinal: 0, Text: "hello"}}); err != nil {
		t.Fatal(err)
	}
	const n = 8
	type res struct {
		job string
		v   int
		err error
	}
	out := make(chan res, n)
	for i := 0; i < n; i++ {
		go func() {
			j, v, err := st.StartAnalysis(ctx, u.ID, p.ID, 3)
			out <- res{j, v, err}
		}()
	}
	var winner res
	won := 0
	for i := 0; i < n; i++ {
		r := <-out
		switch {
		case r.err == nil:
			won++
			winner = r
		case errors.Is(r.err, store.ErrBusy):
		default:
			t.Fatal(r.err)
		}
	}
	if won != 1 || winner.v != 1 {
		t.Fatalf("exactly one start must win with version 1, got %d winners, version %d", won, winner.v)
	}
	// once the job is finished the next analysis gets the next version
	if _, err := st.Claim(ctx, time.Minute); err != nil { // CompleteJob only completes a running job
		t.Fatal(err)
	}
	if err := st.CompleteJob(ctx, winner.job); err != nil {
		t.Fatal(err)
	}
	if _, v, err := st.StartAnalysis(ctx, u.ID, p.ID, 3); err != nil || v != 2 {
		t.Fatalf("next start: version %d, %v", v, err)
	}
}

func TestPersistRunTwiceWritesOnce(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "u@example.com", "x")
	p, _ := st.CreateProject(ctx, u.ID, "p", "")
	doc, _ := st.AddDocument(ctx, store.Document{ProjectID: p.ID, Filename: "a.md", Mime: "text/markdown", SizeBytes: 1, ContentHash: "h", Status: "parsed"},
		[]store.ChunkIn{{Ordinal: 0, Text: "A vendor is a company."}})
	chunks, _ := st.ChunksForProject(ctx, p.ID)
	if len(chunks) != 1 || doc.ID == "" {
		t.Fatalf("chunks %+v", chunks)
	}
	jobID, v, err := st.StartAnalysis(ctx, u.ID, p.ID, 3)
	if err != nil || v != 1 || jobID == "" {
		t.Fatal(err)
	}
	job, err := st.Claim(ctx, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		RunID string `json:"run_id"`
	}
	json.Unmarshal(job.Payload, &payload)
	m := model.Model{Entities: []model.Entity{{Name: "Vendor", Status: "stated", Evidence: []model.Evidence{{ChunkID: chunks[0].ID, Quote: "A vendor is a company."}}}}}
	if ok, err := st.PersistRun(ctx, payload.RunID, m, map[string]int{"x": 1}); !ok || err != nil {
		t.Fatalf("first persist: %v %v", ok, err)
	}
	if ok, err := st.PersistRun(ctx, payload.RunID, m, nil); ok || err != nil {
		t.Fatalf("second persist must be a no-op: %v %v", ok, err)
	}
	if n, _, err := st.EntityCount(ctx, u.ID, p.ID, 0); err != nil || n != 1 {
		t.Fatalf("count %d %v", n, err)
	}
}

func TestMapOutputsAreScopedToTheProject(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "maps@example.com", "x")
	p1, _ := st.CreateProject(ctx, u.ID, "one", "")
	p2, _ := st.CreateProject(ctx, u.ID, "two", "")
	if err := st.MapOutputPut(ctx, p1.ID, "k", []byte(`{"modules":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.MapOutputPut(ctx, p1.ID, "k", []byte(`{"modules":[1]}`)); err != nil { // same key again: first value wins
		t.Fatal(err)
	}
	if b, ok, err := st.MapOutputGet(ctx, p1.ID, "k"); err != nil || !ok || string(b) != `{"modules": []}` {
		t.Fatalf("own project: %q ok=%v err=%v", b, ok, err)
	}
	if _, ok, _ := st.MapOutputGet(ctx, p2.ID, "k"); ok {
		t.Fatal("another project must not see the output")
	}
}

func TestGlobalCapOnActiveAnalyses(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	st.MaxActiveAnalyses = 1
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "cap@example.com", "x")
	var ids []string
	for _, n := range []string{"a", "b"} {
		p, _ := st.CreateProject(ctx, u.ID, n, "")
		if _, err := st.AddDocument(ctx, store.Document{ProjectID: p.ID, Filename: "a.md", Mime: "text/markdown", SizeBytes: 1, ContentHash: "h", Status: "parsed"},
			[]store.ChunkIn{{Ordinal: 0, Text: "hello"}}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	if _, _, err := st.StartAnalysis(ctx, u.ID, ids[0], 3); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.StartAnalysis(ctx, u.ID, ids[1], 3); !errors.Is(err, store.ErrAtCapacity) {
		t.Fatalf("second project over the cap: %v", err)
	}
}
