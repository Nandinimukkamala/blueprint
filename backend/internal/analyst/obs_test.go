package analyst

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"blueprint/internal/llm"
	"blueprint/internal/obs"
	"blueprint/internal/scope"
)

const (
	docSentinel = "SENTINEL-DOC-TEXT-7c41e9"
	keySentinel = "SENTINEL-API-KEY-b82d05"
)

// One analysis with the fake provider: metrics move, the trace has stage, batch and llm spans, and neither
// document text nor the API key shows up in logs, metrics or the trace.
func TestObservabilityRecordsAndLeaksNothing(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(obs.LogHandler{Handler: slog.NewJSONHandler(&logs, nil)})
	m := obs.NewMetrics()
	chunks := sampleChunks(t)
	chunks[0].Text += "\n" + docSentinel + " must be approved by the manager."
	cfg := testCfg()
	f := installFixtures(t, "po", chunks, cfg, nil)
	client := llm.NewService(llm.Options{Provider: withPerms{f, permsFixture(t)}, Store: llm.NewMemStore(), Log: log,
		RPM: 60000, Burst: 100, Concurrency: 8, Secrets: []string{keySentinel}})

	ctx := scope.WithProjectID(obs.WithMetrics(context.Background(), m), "proj-1")
	_, sum, err := Run(ctx, client, chunks, cfg, Hooks{})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{`blueprint_stage_seconds_count{stage="map"} 1`, `blueprint_stage_seconds_count{stage="reduce"} 1`,
		`blueprint_llm_calls_total{cache="miss"`, `blueprint_llm_tokens_total{`, `blueprint_llm_seconds_count{`} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q", want)
		}
	}

	tr := sum.Trace
	if tr == nil || len(tr.ID) != 32 {
		t.Fatalf("trace %+v", tr)
	}
	kinds := map[string]int{}
	for _, s := range tr.Spans {
		kinds[s.Name]++
		if s.Name == "llm.call" {
			if s.Parent == 0 || s.Attrs["model"] == nil || s.Attrs["cache_hit"] == nil {
				t.Errorf("llm span needs a parent, model and cache_hit: %+v", s)
			}
		}
	}
	if kinds["analysis"] != 1 || kinds["batch"] != sum.Batches || kinds["llm.call"] == 0 || kinds["map"] != 1 {
		t.Fatalf("spans %v", kinds)
	}
	if !strings.Contains(logs.String(), `"trace_id":"`+tr.ID+`"`) || !strings.Contains(logs.String(), `"project_id":"proj-1"`) {
		t.Errorf("llm log lines should carry trace_id and project_id:\n%s", logs.String())
	}

	tj, _ := json.Marshal(tr)
	sj, _ := json.Marshal(sum)
	for name, text := range map[string]string{"logs": logs.String(), "metrics": body, "trace": string(tj), "summary": string(sj)} {
		if strings.Contains(text, docSentinel) {
			t.Errorf("%s contain document text", name)
		}
		if strings.Contains(text, keySentinel) {
			t.Errorf("%s contain the API key", name)
		}
	}
}

func permsFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "analyst", "po", "perms.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
