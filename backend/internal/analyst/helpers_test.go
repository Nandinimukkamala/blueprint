package analyst

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"blueprint/internal/llm"
	"blueprint/internal/model"
	"blueprint/internal/parse"
	"blueprint/internal/store"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// chunksOf parses and chunks markdown exactly like an upload would.
func chunksOf(t testing.TB, md string) []store.ChunkRef {
	t.Helper()
	blocks, err := parse.Markdown{}.Parse(context.Background(), []byte(md))
	if err != nil {
		t.Fatal(err)
	}
	var out []store.ChunkRef
	for _, c := range parse.ChunkBlocks(blocks) {
		out = append(out, store.ChunkRef{ID: fmt.Sprintf("chunk-%d", c.Ordinal), DocumentID: "doc-1", Filename: "doc.md",
			HeadingPath: c.HeadingPath, Ordinal: c.Ordinal, Text: c.Text})
	}
	return out
}

func sampleChunks(t testing.TB) []store.ChunkRef {
	t.Helper()
	b, err := os.ReadFile("../../../sample/purchase-order-module.md")
	if err != nil {
		t.Fatal(err)
	}
	return chunksOf(t, string(b))
}

// testCfg splits the sample into two batches (one per chunk).
func testCfg() Config {
	return Config{Concurrency: 4, BatchTokens: 500, MaxFailedFraction: 0.25, MergeThreshold: 0.8}
}

func fixtureJSON(t testing.TB, scenario string, i int) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "analyst", scenario, fmt.Sprintf("map-%d.json", i)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// installFixtures writes one fake-provider fixture per batch, at the path the fake
// derives from the real prompt, so prompt edits move the hash but not the content.
// edit, if set, may rewrite a batch's extraction before it is installed.
func installFixtures(t testing.TB, scenario string, chunks []store.ChunkRef, cfg Config, edit func(batch int, raw map[string]any)) *llm.Fake {
	t.Helper()
	f := &llm.Fake{Dir: t.TempDir()}
	installFixturesInto(t, f, scenario, chunks, cfg, edit)
	return f
}

// installFixturesInto adds the fixtures for these chunks' batches to an existing fake.
func installFixturesInto(t testing.TB, f *llm.Fake, scenario string, chunks []store.ChunkRef, cfg Config, edit func(batch int, raw map[string]any)) {
	t.Helper()
	for _, b := range MakeBatches(chunks, cfg.BatchTokens) {
		content := fixtureJSON(t, scenario, b.Index)
		if edit != nil {
			var raw map[string]any
			if err := json.Unmarshal([]byte(content), &raw); err != nil {
				t.Fatal(err)
			}
			edit(b.Index, raw)
			nb, _ := json.Marshal(raw)
			content = string(nb)
		}
		req, _ := buildMapRequest(b)
		path := f.FixturePath(req)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		resp, _ := json.Marshal(llm.Response{Text: content, Usage: llm.Usage{InputTokens: 100, OutputTokens: 200}})
		if err := os.WriteFile(path, resp, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// withPerms answers the permissions pass with text and sends every other request on.
// The pass prompt depends on the reduced model, so it cannot be a hash-named fixture.
type withPerms struct {
	llm.Provider
	text string
}

func (w withPerms) Call(ctx context.Context, req llm.Request) (llm.Response, error) {
	if req.CacheKey == permsCacheKey {
		return llm.Response{Text: w.text}, nil
	}
	if req.CacheKey == transCacheKey {
		return llm.Response{Text: transReply(req.Messages[0].Content, transFixture())}, nil
	}
	return w.Provider.Call(ctx, req)
}

func transFixture() string {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "analyst", "po", "transitions.json"))
	if err != nil {
		panic(err)
	}
	return string(b)
}

// transReply fills the {{label:text}} markers of a transitions reply with the label of the prompt
// line that contains text (the labels depend on which chunks match, so they cannot be fixed).
func transReply(prompt, reply string) string {
	return regexp.MustCompile(`\{\{label:([^}]*)\}\}`).ReplaceAllStringFunc(reply, func(m string) string {
		text := m[len("{{label:") : len(m)-2]
		label := ""
		for _, line := range strings.Split(prompt, "\n") {
			if strings.HasPrefix(line, "[c") {
				label = line[1:strings.Index(line, "]")]
			}
			if label != "" && strings.Contains(line, text) {
				return label
			}
		}
		return "c0"
	})
}

// newClient uses the PO sample's permissions reply for the pass.
func newClient(p llm.Provider, ms llm.Store) llm.Client {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "analyst", "po", "perms.json"))
	if err != nil {
		panic(err)
	}
	return newClientPerms(p, ms, string(b))
}

func newClientPerms(p llm.Provider, ms llm.Store, perms string) llm.Client {
	p = withPerms{p, perms}
	return llm.NewService(llm.Options{Provider: p, Store: ms, Log: quietLog(), RPM: 60000, Burst: 100, Concurrency: 8})
}

type collector struct {
	mu       sync.Mutex
	warnings []string
}

func (c *collector) warn(s string) { c.mu.Lock(); c.warnings = append(c.warnings, s); c.mu.Unlock() }
func (c *collector) hooks() Hooks  { return Hooks{Warn: c.warn} }
func (c *collector) joined() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := append([]string(nil), c.warnings...)
	sort.Strings(s)
	return strings.Join(s, "\n")
}

// dump renders a model canonically (no ids, stable order) for golden comparison.
func dump(m model.Model) string {
	var b bytes.Buffer
	ev := func(evs []model.Evidence) {
		for _, e := range evs {
			fmt.Fprintf(&b, "    evidence %s %q\n", e.ChunkID, e.Quote)
		}
	}
	status := func(s, r string) string {
		if r != "" {
			return fmt.Sprintf("[%s: %s]", s, r)
		}
		return "[" + s + "]"
	}
	for _, x := range m.Modules {
		fmt.Fprintf(&b, "module %s %s\n  desc: %s\n", x.Name, status(x.Status, x.Reason), x.Description)
		ev(x.Evidence)
	}
	for _, x := range m.Entities {
		fmt.Fprintf(&b, "entity %s %s aliases=%v module=%s\n  desc: %s\n", x.Name, status(x.Status, x.Reason), x.Aliases, x.Module, x.Description)
		for _, f := range x.Fields {
			req := ""
			if f.Required {
				req = " required"
			}
			en := ""
			if len(f.EnumValues) > 0 {
				en = fmt.Sprintf(" enum=%v", f.EnumValues)
			}
			fmt.Fprintf(&b, "  field %s %s%s%s %s\n", f.Name, f.Type, req, en, status(f.Status, f.Reason))
		}
		ev(x.Evidence)
	}
	for _, x := range m.Relationships {
		fmt.Fprintf(&b, "relationship %s -> %s %s %q %s\n", x.From, x.To, x.Cardinality, x.Label, status(x.Status, x.Reason))
		ev(x.Evidence)
	}
	for _, x := range m.Roles {
		fmt.Fprintf(&b, "role %s %s\n  desc: %s\n", x.Name, status(x.Status, x.Reason), x.Description)
		ev(x.Evidence)
	}
	for _, x := range m.Screens {
		fmt.Fprintf(&b, "screen %s kind=%s entity=%s %s\n  desc: %s\n", x.Name, x.Kind, x.Entity, status(x.Status, x.Reason), x.Description)
		for _, f := range x.Fields {
			fmt.Fprintf(&b, "  field %q -> %s widget=%s\n", f.Label, f.EntityField, f.Widget)
		}
		ev(x.Evidence)
	}
	for _, x := range m.FieldRestrictions {
		fmt.Fprintf(&b, "restriction %s %s.%s %s %s\n", x.Role, x.Entity, x.Field, x.Restriction, status(x.Status, x.Reason))
		ev(x.Evidence)
	}
	for _, x := range m.Transitions {
		fmt.Fprintf(&b, "transition %s.%s %s -> %s %q by %q %s\n", x.Entity, x.Field, x.From, x.To, x.Action, x.Role, status(x.Status, x.Reason))
		ev(x.Evidence)
	}
	for _, x := range m.Permissions {
		fmt.Fprintf(&b, "permission %s %s %s %s %s\n", x.Role, x.Action, x.SubjectType, x.Subject, status(x.Status, x.Reason))
		ev(x.Evidence)
	}
	return b.String()
}

func entity(m model.Model, name string) (model.Entity, bool) {
	for _, e := range m.Entities {
		if e.Name == name {
			return e, true
		}
	}
	return model.Entity{}, false
}
