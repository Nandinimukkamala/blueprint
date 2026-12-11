//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"blueprint/internal/model"
	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

// bigModel is a synthetic model of n entities (6 fields, 2 evidence each) for measuring persist and read.
func bigModel(chunk string, n int) model.Model {
	ev := []model.Evidence{{ChunkID: chunk, Quote: "hello"}, {ChunkID: chunk, Quote: "world"}}
	m := model.Model{Roles: []model.Role{{Name: "R", Status: "stated", Evidence: ev}}}
	for i := 0; i < n; i++ {
		e := model.Entity{Name: fmt.Sprintf("E%03d", i), Status: "stated", Evidence: ev}
		for f := 0; f < 6; f++ {
			e.Fields = append(e.Fields, model.Field{Name: fmt.Sprintf("f%d", f), Type: "string", Status: "stated"})
		}
		m.Entities = append(m.Entities, e)
		if i > 0 {
			m.Relationships = append(m.Relationships, model.Relationship{From: e.Name, To: fmt.Sprintf("E%03d", i-1), Cardinality: "one_to_many", Status: "stated", Evidence: ev})
		}
		m.Permissions = append(m.Permissions, model.Permission{Role: "R", SubjectType: "entity", Subject: e.Name, Action: "view", Status: "stated", Evidence: ev})
	}
	return m
}

// persistBig persists a model of n entities as a new run and returns its id.
func persistBig(tb testing.TB, st *store.Store, owner, project, chunk string, n int) string {
	ctx := context.Background()
	jobID, _, err := st.StartAnalysis(ctx, owner, project, 3)
	if err != nil {
		tb.Fatal(err)
	}
	job, err := st.Claim(ctx, time.Minute)
	if err != nil {
		tb.Fatal(err)
	}
	var p struct {
		RunID string `json:"run_id"`
	}
	json.Unmarshal(job.Payload, &p)
	if ok, err := st.PersistRun(ctx, p.RunID, bigModel(chunk, n), map[string]int{"x": 1}); !ok || err != nil {
		tb.Fatalf("persist: %v %v", ok, err)
	}
	if err := st.CompleteJob(ctx, jobID); err != nil {
		tb.Fatal(err)
	}
	return p.RunID
}

func setupBig(tb testing.TB) (*store.Store, string, string, string) {
	st := testdb.Open(tb, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "b@example.com", "x")
	p, _ := st.CreateProject(ctx, u.ID, "p", "")
	if _, err := st.AddDocument(ctx, store.Document{ProjectID: p.ID, Filename: "a.md", Mime: "text/markdown", SizeBytes: 1, ContentHash: "h", Status: "parsed"},
		[]store.ChunkIn{{Ordinal: 0, Text: "hello world"}}); err != nil {
		tb.Fatal(err)
	}
	chunks, _ := st.ChunksForProject(ctx, p.ID)
	return st, u.ID, p.ID, chunks[0].ID
}

// BenchmarkPersistRun144 is one PersistRun of a 144-entity model (each iteration is a new run).
func BenchmarkPersistRun144(b *testing.B) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		b.Skip("TEST_DATABASE_URL not set")
	}
	st, owner, project, chunk := setupBig(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		ctx := context.Background()
		jobID, _, err := st.StartAnalysis(ctx, owner, project, 3)
		if err != nil {
			b.Fatal(err)
		}
		job, _ := st.Claim(ctx, time.Minute)
		var p struct {
			RunID string `json:"run_id"`
		}
		json.Unmarshal(job.Payload, &p)
		m := bigModel(chunk, 144)
		b.StartTimer()
		if _, err := st.PersistRun(ctx, p.RunID, m, nil); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		st.CompleteJob(ctx, jobID)
	}
}

// BenchmarkReadModel144 reads the model of a finished 144-entity run.
func BenchmarkReadModel144(b *testing.B) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		b.Skip("TEST_DATABASE_URL not set")
	}
	st, owner, project, chunk := setupBig(b)
	persistBig(b, st, owner, project, chunk, 144)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.ModelJSON(context.Background(), owner, project, 0); err != nil {
			b.Fatal(err)
		}
	}
}

// The number of statements for a model read must not depend on how big the model is.
func TestModelReadQueryCountIsConstant(t *testing.T) {
	st, owner, project, chunk := setupBig(t)
	ctx := context.Background()
	persistBig(t, st, owner, project, chunk, 5)
	count := func() int64 {
		before := st.QueryCount()
		if _, err := st.ModelJSON(ctx, owner, project, 0); err != nil {
			t.Fatal(err)
		}
		return st.QueryCount() - before
	}
	small := count()
	persistBig(t, st, owner, project, chunk, 150)
	if big := count(); big != small {
		t.Fatalf("query count grew with the model: %d -> %d", small, big)
	}
}
