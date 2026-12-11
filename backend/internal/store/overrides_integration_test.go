//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"blueprint/internal/model"
	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

// A confirmed or rejected item stays that way after the project is analysed again.
func TestOverridesSurviveReanalysis(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "o@example.com", "x")
	p, _ := st.CreateProject(ctx, u.ID, "p", "")
	_, _ = st.AddDocument(ctx, store.Document{ProjectID: p.ID, Filename: "a.md", Mime: "text/markdown", SizeBytes: 1, ContentHash: "h", Status: "parsed"},
		[]store.ChunkIn{{Ordinal: 0, Text: "Invoices exist."}})
	chunks, _ := st.ChunksForProject(ctx, p.ID)
	ev := []model.Evidence{{ChunkID: chunks[0].ID, Quote: "Invoices exist."}}
	m := model.Model{Entities: []model.Entity{
		{Name: "Invoice", Status: "assumed", Reason: "guess", Evidence: ev},
		{Name: "Stray", Status: "assumed", Reason: "guess", Evidence: ev},
	}}
	analyse := func() int {
		_, v, err := st.StartAnalysis(ctx, u.ID, p.ID, 3)
		if err != nil {
			t.Fatal(err)
		}
		job, err := st.Claim(ctx, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		var pl struct {
			RunID string `json:"run_id"`
		}
		_ = json.Unmarshal(job.Payload, &pl)
		if ok, err := st.PersistRun(ctx, pl.RunID, m, nil); !ok || err != nil {
			t.Fatal(ok, err)
		}
		_ = st.CompleteJob(ctx, job.ID)
		return v
	}
	statusOf := func(v int) map[string]string {
		raw, err := st.ModelJSON(ctx, u.ID, p.ID, v)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Entities []struct{ Name, Status string }
		}
		_ = json.Unmarshal(raw, &got)
		out := map[string]string{}
		for _, e := range got.Entities {
			out[e.Name] = e.Status
		}
		return out
	}
	v1 := analyse()
	if statusOf(v1)["Invoice"] != "assumed" {
		t.Fatal("should start assumed")
	}
	for _, o := range []store.Override{{SubjectType: "entity", Name: "Invoice", Action: "confirm"}, {SubjectType: "entity", Name: "Stray", Action: "reject"}} {
		if err := st.SetOverride(ctx, u.ID, p.ID, o); err != nil {
			t.Fatal(err)
		}
	}
	if got := statusOf(v1); got["Invoice"] != "stated" || len(got) != 1 {
		t.Fatalf("current run: %v", got)
	}
	v2 := analyse() // the analysis again says "assumed"
	if got := statusOf(v2); got["Invoice"] != "stated" || len(got) != 1 {
		t.Fatalf("after re-analysis: %v", got)
	}
	// another user cannot decide on this project
	other, _ := st.CreateUser(ctx, "x@example.com", "x")
	if err := st.SetOverride(ctx, other.ID, p.ID, store.Override{SubjectType: "entity", Name: "Invoice", Action: "reject"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("foreign override: %v", err)
	}
}
