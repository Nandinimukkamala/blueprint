// Package tools holds the read-only tools an agent can call over one project model.
// A Toolbox is bound to a project and a model version when it is created, by trusted
// code. No tool takes a project or run id, so a model cannot reach another project.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"blueprint/internal/llm"
	"blueprint/internal/store"
)

const (
	maxResultBytes = 8000
	defaultLimit   = 25
	maxLimit       = 100
)

// Reader is the data a Toolbox needs. *store.Store implements it; MemReader is for tests.
type Reader interface {
	ModelJSONRun(ctx context.Context, runID string) (json.RawMessage, error)
	CountItems(ctx context.Context, runID, kind, module, status string) (int, bool, error)
	SearchChunks(ctx context.Context, projectID, query string, limit int) ([]store.ChunkHit, error)
	EvidenceInRun(ctx context.Context, runID, id string) (store.EvidenceInfo, error)
	CitationExists(ctx context.Context, runID, typ, id string) (bool, error)
	ArtifactsInRun(ctx context.Context, runID, kind string) ([]store.ArtifactRef, error)
}

// Result is what a tool returns: Content goes back to the model, Summary goes to the event stream.
type Result struct {
	Content   string
	Summary   string
	Truncated bool
}

// Tool is one callable function.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON schema of the arguments (additionalProperties false)
	Run         func(ctx context.Context, args json.RawMessage) (Result, error)
}

// Count records a count tool result so the runner can check the final answer against it.
type Count struct {
	Kind, Module, Status string
	N                    int
}

type Toolbox struct {
	r         Reader
	projectID string
	runID     string
	timeout   time.Duration
	tools     map[string]Tool

	// Generate, when set, makes a missing artifact of one kind (find_artifact calls it); trusted code binds it to this run.
	Generate func(ctx context.Context, kind string) error

	mu     sync.Mutex
	doc    *document
	counts []Count
}

// New creates a toolbox for one project and one finished model run. extra tools (for
// example load_skill) are added to the built-in ones.
func New(r Reader, projectID, runID string, timeout time.Duration, extra ...Tool) *Toolbox {
	tb := &Toolbox{r: r, projectID: projectID, runID: runID, timeout: timeout, tools: map[string]Tool{}}
	for _, t := range tb.builtins() {
		tb.tools[t.Name] = t
	}
	for _, t := range extra {
		tb.tools[t.Name] = t
	}
	return tb
}

// Names lists every tool name, sorted.
func (tb *Toolbox) Names() []string {
	out := make([]string, 0, len(tb.tools))
	for n := range tb.tools {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Has reports whether a tool exists.
func (tb *Toolbox) Has(name string) bool { _, ok := tb.tools[name]; return ok }

// Defs returns provider declarations for the given tool names (unknown names are skipped).
func (tb *Toolbox) Defs(names []string) []llm.ToolDef {
	var out []llm.ToolDef
	for _, n := range names {
		if t, ok := tb.tools[n]; ok {
			out = append(out, llm.ToolDef{Name: t.Name, Description: t.Description, Parameters: t.Schema})
		}
	}
	return out
}

// ErrUnknownTool and ErrBadArgs are returned by Call; the runner turns them into tool results the model can read.
var (
	ErrUnknownTool = errors.New("unknown tool")
	ErrBadArgs     = errors.New("invalid arguments")
)

// Call validates args against the tool's schema, then runs it under the per-tool timeout.
func (tb *Toolbox) Call(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	t, ok := tb.tools[name]
	if !ok {
		return Result{}, fmt.Errorf("%w %q", ErrUnknownTool, name)
	}
	if len(strings.TrimSpace(string(args))) == 0 {
		args = json.RawMessage(`{}`)
	}
	if err := llm.ValidateJSON(t.Schema, args); err != nil {
		return Result{}, fmt.Errorf("%w for %s: %s", ErrBadArgs, name, oneLine(err.Error()))
	}
	ctx, cancel := context.WithTimeout(ctx, tb.timeout)
	defer cancel()
	res, err := t.Run(ctx, args)
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// CitationExists reports whether the cited item is part of this toolbox's model version.
func (tb *Toolbox) CitationExists(ctx context.Context, typ, id string) (bool, error) {
	return tb.r.CitationExists(ctx, tb.runID, typ, id)
}

// ArtifactOfKind reports whether id is an artifact of one of the kinds in this toolbox's model version.
func (tb *Toolbox) ArtifactOfKind(ctx context.Context, id string, kinds ...string) (bool, error) {
	for _, k := range kinds {
		refs, err := tb.r.ArtifactsInRun(ctx, tb.runID, k)
		if err != nil {
			return false, err
		}
		for _, r := range refs {
			if r.ID == id {
				return true, nil
			}
		}
	}
	return false, nil
}

// Counts returns the count tool results recorded so far, oldest first.
func (tb *Toolbox) Counts() []Count {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return append([]Count(nil), tb.counts...)
}

func (tb *Toolbox) recordCount(c Count) {
	tb.mu.Lock()
	tb.counts = append(tb.counts, c)
	tb.mu.Unlock()
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
