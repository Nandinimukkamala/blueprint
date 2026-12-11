package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"blueprint/internal/gen"
	"blueprint/internal/security"
	"blueprint/internal/tools"
)

// makeArtifact returns the hook behind find_artifact: it generates a missing artifact of one kind and stores it
// for this model version. Security findings come from the rule engine only (no model call).
func (h *Handlers) makeArtifact(d Deps) func(ctx context.Context, kind string) error {
	return func(ctx context.Context, kind string) error {
		if kind == "security_findings" {
			return h.generate(ctx, d, "security", Artifact{Kind: kind, Generate: securityRulesOnly})
		}
		for _, a := range h.Registry.All() {
			for _, art := range a.Artifacts {
				if art.Kind == kind {
					return h.generate(ctx, d, a.Name, art)
				}
			}
		}
		return fmt.Errorf("no generator for %q", kind)
	}
}

// securityPreload is what the Security agent gets before its first model call: the model summary, the findings
// of the rule engine (made now if missing) and the checklist skill. Everything comes from trusted code.
func (h *Handlers) securityPreload(ctx context.Context, tb *tools.Toolbox, d Deps, loaded *[]string, emit Event) string {
	var b strings.Builder
	b.WriteString("Preloaded context (from the project model; you do not need to fetch it again):\n")
	if raw, err := d.Store.ModelJSONRun(ctx, d.RunID); err == nil {
		if m, err := gen.Decode(raw); err == nil {
			fmt.Fprintf(&b, "Model: %d modules, %d entities, %d roles, %d screens, %d permissions, %d field restrictions.\n",
				len(m.Modules), len(m.Entities), len(m.Roles), len(m.Screens), len(m.Permissions), len(m.FieldRestrictions))
		}
	}
	if res, err := tb.Call(ctx, "find_artifact", json.RawMessage(`{"kind":"security_findings"}`)); err == nil {
		var found struct {
			Artifacts []struct {
				ID string `json:"artifact_id"`
			} `json:"artifacts"`
		}
		if json.Unmarshal([]byte(res.Content), &found) == nil && len(found.Artifacts) > 0 {
			id := found.Artifacts[0].ID
			if raw, err := d.Store.ArtifactContent(ctx, d.RunID, id); err == nil {
				var rep security.Report
				if json.Unmarshal(raw, &rep) == nil {
					fmt.Fprintf(&b, "Security findings artifact id %s (attach it as {\"kind\":\"table\",\"ref\":\"%s\"}): %d finding(s), by severity %v.\n", id, id, len(rep.Findings), rep.Counts)
					for i, f := range rep.Findings {
						if i == 25 {
							b.WriteString("- ... more in the artifact\n")
							break
						}
						fmt.Fprintf(&b, "- [%s] %s: %s\n", f.Severity, f.Subject, trunc(f.Message, 200))
					}
					for _, w := range rep.Warnings {
						b.WriteString("Note: " + w + "\n")
					}
				}
			}
		}
	}
	if sk, ok := h.Skills.Get("security", "security-review-checklist"); ok {
		*loaded = append(*loaded, sk.Name)
		emit("skill_loaded", map[string]any{"name": sk.Name})
		b.WriteString("\nSkill " + sk.Name + " (guidance only):\n" + sk.Body + "\n")
	}
	return b.String()
}
