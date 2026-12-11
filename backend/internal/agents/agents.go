// Package agents defines the specialist agents, runs their tool loop and their artifacts.
package agents

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"

	"blueprint/internal/llm"
	"blueprint/internal/security"
	"blueprint/internal/store"
	"blueprint/internal/tools"
)

//go:embed prompts/*.md
var promptFS embed.FS

// Output is one generated artifact; Name is "" unless the artifact kind has several (one per screen).
type Output struct {
	Name    string
	Content json.RawMessage
}

// Deps is what an artifact generator may use. It is bound to one project and one model
// version by the job handler, never by the generator or a model.
type Deps struct {
	ProjectID string
	RunID     string
	Store     *store.Store
	LLM       llm.Client
	Tools     *tools.Toolbox
}

// Artifact is something "Run all" produces for an agent (specs 05 and 06 add the real ones).
type Artifact struct {
	Kind     string
	Generate func(ctx context.Context, d Deps) ([]Output, error)
}

type Agent struct {
	Name         string
	SystemPrompt string
	Tools        []string // allow-list of tool names
	Artifacts    []Artifact
	AnswerNote   string // appended to every Q&A answer that lacks it (e.g. the security disclaimer)
}

// Registry is the set of agents a deployment offers.
type Registry struct{ agents []Agent }

func NewRegistry(as ...Agent) Registry { return Registry{agents: as} }

func (r Registry) All() []Agent { return append([]Agent(nil), r.agents...) }

func (r Registry) Agent(name string) (Agent, bool) {
	for _, a := range r.agents {
		if a.Name == name {
			return a, true
		}
	}
	return Agent{}, false
}

func (r Registry) Names() []string {
	var out []string
	for _, a := range r.agents {
		out = append(out, a.Name)
	}
	sort.Strings(out)
	return out
}

func prompt(name string) string {
	b, err := promptFS.ReadFile("prompts/" + name + ".md")
	if err != nil {
		panic(fmt.Sprintf("missing embedded prompt %s: %v", name, err)) // build-time mistake, caught by tests
	}
	return string(b)
}

// Default returns the four built-in agents. Their artifacts are added by specs 05 and 06.
func Default() Registry {
	common := []string{"list_modules", "list_entities", "get_entity", "count_entities", "count_items", "list_relationships",
		"list_roles", "list_screens", "get_screen", "list_permissions", "search_docs", "get_evidence"}
	common = append(common, "find_artifact")
	backendTools := append(append([]string(nil), common...), "get_folder_tree")
	return NewRegistry(
		Agent{Name: "backend", SystemPrompt: prompt("backend"), Tools: backendTools, Artifacts: backendArtifacts()},
		Agent{Name: "frontend", SystemPrompt: prompt("frontend"), Tools: append(append([]string(nil), common...), "get_ui_spec"), Artifacts: frontendArtifacts()},
		Agent{Name: "architecture", SystemPrompt: prompt("architecture"), Tools: common, Artifacts: architectureArtifacts()},
		Agent{Name: "security", SystemPrompt: prompt("security"), Tools: common, Artifacts: securityArtifacts(), AnswerNote: security.Disclaimer},
	)
}
