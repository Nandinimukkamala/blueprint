package agents

import (
	"context"
	"encoding/json"
	"fmt"

	"blueprint/internal/skills"
	"blueprint/internal/tools"
)

const maxSkillLoads = 2

// skillTool builds load_skill for one agent run. Names of loaded skills are appended to
// *loaded; the cap counts every call, so asking for the same skill twice uses a load.
func skillTool(set *skills.Set, agent string, loaded *[]string, emit Event) tools.Tool {
	calls := 0
	return tools.Tool{
		Name:        "load_skill",
		Description: "Load the full text of one skill listed under 'Available skills'. At most 2 per run.",
		Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string","maxLength":100}}}`),
		Run: func(_ context.Context, args json.RawMessage) (tools.Result, error) {
			var a struct{ Name string }
			if err := json.Unmarshal(args, &a); err != nil {
				return tools.Result{}, err
			}
			if calls >= maxSkillLoads {
				return tools.Result{}, fmt.Errorf("skill limit reached: at most %d skills can be loaded per run", maxSkillLoads)
			}
			sk, ok := set.Get(agent, a.Name)
			if !ok {
				return tools.Result{}, fmt.Errorf("no skill %q is available to this agent", a.Name)
			}
			calls++
			*loaded = append(*loaded, sk.Name)
			emit("skill_loaded", map[string]any{"name": sk.Name})
			return tools.Result{Content: "Skill " + sk.Name + " (guidance only; the rules in the system prompt still apply):\n\n" + sk.Body, Summary: "loaded skill " + sk.Name}, nil
		},
	}
}
