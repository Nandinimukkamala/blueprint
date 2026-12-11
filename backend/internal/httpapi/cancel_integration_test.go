//go:build integration

package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCancelAnAnalysisFreesTheProject(t *testing.T) {
	e := newEnv(t, nil) // no worker: the job stays queued
	alice, bob := e.register("alice@example.com"), e.register("bob@example.com")
	pid := e.project(alice)
	if code, b := e.upload(alice, pid, "po.md", sample(t)); code != 201 {
		t.Fatalf("upload %d %s", code, b)
	}
	code, b := e.do("POST", "/api/projects/"+pid+"/analyses", alice, nil)
	var start struct {
		JobID string `json:"job_id"`
	}
	if code >= 300 || json.Unmarshal(b, &start) != nil || start.JobID == "" {
		t.Fatalf("start %d %s", code, b)
	}
	if code, _ := e.do("POST", "/api/jobs/"+start.JobID+"/cancel", bob, nil); code != 404 {
		t.Errorf("another user's cancel: %d, want 404", code)
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/analyses", alice, nil); code != 409 {
		t.Errorf("second start while running: %d, want 409", code)
	}
	if code, b := e.do("POST", "/api/jobs/"+start.JobID+"/cancel", alice, nil); code != 204 {
		t.Fatalf("cancel %d %s", code, b)
	}
	if code, _ := e.do("POST", "/api/jobs/"+start.JobID+"/cancel", alice, nil); code != 409 {
		t.Errorf("cancelling twice: %d, want 409", code)
	}
	if _, b := e.do("GET", "/api/projects/"+pid+"/analyses", alice, nil); !strings.Contains(string(b), "cancelled by user") {
		t.Errorf("the run should be failed as cancelled: %s", b)
	}
	if code, b := e.do("POST", "/api/projects/"+pid+"/analyses", alice, nil); code >= 300 {
		t.Errorf("a new analysis must be possible after cancelling: %d %s", code, b)
	}
}

func TestUndoWalksDecisionsBackAndHistoryKeepsThem(t *testing.T) {
	e := newEnv(t, nil)
	alice, bob := e.register("alice@example.com"), e.register("bob@example.com")
	pid := e.project(alice)
	put := func(action, val string) {
		t.Helper()
		if code, b := e.do("PUT", "/api/projects/"+pid+"/overrides", alice, map[string]string{"subject_type": "entity", "name": "Vendor", "action": action, "new_value": val}); code != 200 {
			t.Fatalf("put %d %s", code, b)
		}
	}
	current := func() string { _, b := e.do("GET", "/api/projects/"+pid+"/overrides", alice, nil); return string(b) }
	put("confirm", "")
	put("edit", "a better description")
	if code, _ := e.do("POST", "/api/projects/"+pid+"/overrides/undo", bob, nil); code != 409 {
		t.Errorf("another user has nothing to undo: %d, want 409", code)
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/overrides/undo", alice, nil); code != 200 || !strings.Contains(current(), `"confirm"`) {
		t.Fatalf("first undo should restore the confirm: %s", current())
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/overrides/undo", alice, nil); code != 200 || strings.Contains(current(), "Vendor") {
		t.Fatalf("second undo should remove the decision: %s", current())
	}
	if code, _ := e.do("POST", "/api/projects/"+pid+"/overrides/undo", alice, nil); code != 409 {
		t.Errorf("third undo: %d, want 409", code)
	}
	var hist []struct {
		Action *string
		Undone bool
	}
	_, b := e.do("GET", "/api/projects/"+pid+"/overrides/history", alice, nil)
	if err := json.Unmarshal(b, &hist); err != nil || len(hist) != 2 || !hist[0].Undone || !hist[1].Undone || *hist[0].Action != "edit" {
		t.Errorf("history keeps both undone changes, newest first: %s", b)
	}
	if code, _ := e.do("GET", "/api/projects/"+pid+"/overrides/history", bob, nil); code != 404 {
		t.Errorf("history of someone else's project: %d, want 404", code)
	}
	put("reject", "")
	e.do("DELETE", "/api/projects/"+pid+"/overrides?subject_type=entity&name=Vendor", alice, nil)
	if code, _ := e.do("POST", "/api/projects/"+pid+"/overrides/undo", alice, nil); code != 200 || !strings.Contains(current(), `"reject"`) {
		t.Errorf("undoing a clear brings the decision back: %s", current())
	}
}
