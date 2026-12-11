package llm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFakeFixtures(t *testing.T) {
	dir := t.TempDir()
	f := &Fake{Dir: dir}
	req := user("hello")
	req.CacheKey = "analyst.map.v1"

	_, err := f.Call(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), f.FixturePath(req)) || !strings.Contains(err.Error(), PromptHash(req)) {
		t.Fatalf("missing-fixture error should say which file to create: %v", err)
	}

	path := f.FixturePath(req)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"text":"fixture reply","tool_calls":[{"name":"count","args":{"k":1}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := f.Call(context.Background(), req)
	if err != nil || resp.Text != "fixture reply" || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "count" || resp.Usage.InputTokens == 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	if again, _ := f.Call(context.Background(), req); again.Text != resp.Text {
		t.Fatal("fake must be deterministic")
	}
	other := user("different prompt")
	other.CacheKey = req.CacheKey
	if _, err := f.Call(context.Background(), other); err == nil {
		t.Fatal("a different prompt must not match the fixture")
	}
}

func TestFakeFixturePathCannotEscapeDir(t *testing.T) {
	f := &Fake{Dir: "/fixtures"}
	for _, key := range []string{"../../etc/passwd", "..", ".", "a/../../b", "/abs"} {
		req := user("x")
		req.CacheKey = key
		p := f.FixturePath(req)
		rel, err := filepath.Rel("/fixtures", p)
		if err != nil || strings.HasPrefix(rel, "..") || strings.Count(rel, "/") != 1 {
			t.Fatalf("key %q escapes the fixtures dir: %s", key, p)
		}
	}
}

func TestFakeScriptedToolCallsThenText(t *testing.T) {
	f := (&Fake{}).Script(
		Step{Resp: Response{ToolCalls: []ToolCall{{ID: "1", Name: "count_entities"}}}},
		Step{Resp: Response{Text: "There are 7 entities."}})
	r1, _ := f.Call(context.Background(), user("how many?"))
	r2, _ := f.Call(context.Background(), user("how many?"))
	if len(r1.ToolCalls) != 1 || r2.Text != "There are 7 entities." {
		t.Fatalf("%+v %+v", r1, r2)
	}
}
