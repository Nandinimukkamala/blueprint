//go:build integration

package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type sseEvent struct {
	ID   int
	Type string
	Data string
}

// readEvents reads job events after lastID until the server closes the stream, or until an event of type stopAt
// has been read (then the connection is dropped, like a lost network).
func readEvents(t *testing.T, url, token string, lastID int, stopAt string) []sseEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if lastID > 0 {
		req.Header.Set("Last-Event-ID", strconv.Itoa(lastID))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []sseEvent
	var cur sseEvent
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			cur.ID, _ = strconv.Atoi(line[4:])
		case strings.HasPrefix(line, "event: "):
			cur.Type = line[7:]
		case strings.HasPrefix(line, "data: "):
			cur.Data = line[6:]
		case line == "" && cur.Type != "":
			out = append(out, cur)
			if cur.Type == stopAt {
				return out
			}
			cur = sseEvent{}
		}
	}
	return out
}

// With a slow provider, partial results arrive while the job runs; a dropped and resumed stream loses and repeats
// nothing; and what the partials found matches the saved version.
func TestLiveModelPartialsSurviveAReconnect(t *testing.T) {
	a := newAnalysisEnv(t, 0, true)
	a.fake.Delay = 150 * time.Millisecond
	jobID, _ := a.analyze()
	url := a.srv.URL + "/api/jobs/" + jobID + "/events"

	first := readEvents(t, url, a.token, 0, "model_partial") // connection dropped after the first partial
	if len(first) == 0 || first[len(first)-1].Type != "model_partial" {
		t.Fatalf("no partial before the drop: %+v", first)
	}
	for _, e := range first {
		if e.Type == "done" {
			t.Fatalf("the job had already finished when the first partial arrived: %+v", first)
		}
	}
	rest := readEvents(t, url, a.token, first[len(first)-1].ID, "")
	a.waitRun(1, "done")
	all := readEvents(t, url, a.token, 0, "")

	got := append(append([]sseEvent{}, first...), rest...)
	if len(got) != len(all) {
		t.Fatalf("resumed stream has %d events, a full read %d", len(got), len(all))
	}
	for i := range all {
		if got[i].ID != all[i].ID || got[i].Type != all[i].Type {
			t.Fatalf("event %d differs: %+v vs %+v", i, got[i], all[i])
		}
	}

	names := map[string]bool{}
	partials, total := 0, 0
	for _, e := range all {
		if e.Type != "model_partial" {
			continue
		}
		partials++
		var p struct {
			Total int
			Items []struct{ Type, Name string }
		}
		if err := json.Unmarshal([]byte(e.Data), &p); err != nil {
			t.Fatal(err)
		}
		total = p.Total
		for _, it := range p.Items {
			if it.Type == "entity" {
				names[strings.ToLower(it.Name)] = true
			}
		}
	}
	row := a.waitRun(1, "done")
	if partials != total || len(names) != row.Summary.Counts["entities"] {
		t.Errorf("%d partials for %d batches; %d entities in partials vs %d saved", partials, total, len(names), row.Summary.Counts["entities"])
	}
}
