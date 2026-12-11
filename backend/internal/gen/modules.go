package gen

import (
	"fmt"
	"sort"
	"strings"
)

// ModuleDiagram returns a Mermaid flowchart: modules as subgraphs holding their entities,
// cross-module relationships as edges.
func ModuleDiagram(m Model) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	node := map[string]string{}
	uniq := unique()
	byModule := map[string][]Entity{}
	for _, e := range m.Entities {
		node[e.Name] = uniq("E_" + mermaidID(e.Name))
		byModule[moduleOf(e)] = append(byModule[moduleOf(e)], e)
	}
	modUniq := unique()
	for _, name := range sortedKeys(byModule) {
		fmt.Fprintf(&b, "    subgraph %s[\"%s\"]\n", modUniq("M_"+mermaidID(name)), mermaidText(name))
		for _, e := range byModule[name] {
			fmt.Fprintf(&b, "        %s[\"%s\"]\n", node[e.Name], mermaidText(e.Name))
		}
		b.WriteString("    end\n")
	}
	mod := map[string]string{}
	for _, e := range m.Entities {
		mod[e.Name] = moduleOf(e)
	}
	for _, r := range m.Relationships {
		f, ok1 := node[r.From]
		t, ok2 := node[r.To]
		if !ok1 || !ok2 || mod[r.From] == mod[r.To] {
			continue
		}
		arrow := "-->"
		if r.Cardinality == "many_to_many" {
			arrow = "<-->"
		}
		if l := mermaidText(r.Label); l != "" {
			fmt.Fprintf(&b, "    %s %s|\"%s\"| %s\n", f, arrow, l, t)
		} else {
			fmt.Fprintf(&b, "    %s %s %s\n", f, arrow, t)
		}
	}
	return b.String()
}

// ModuleRow is one line of the module summary table (counts come from the model, not an LLM).
type ModuleRow struct {
	Name        string   `json:"name"`
	Entities    int      `json:"entities"`
	Screens     int      `json:"screens"`
	Roles       []string `json:"roles"`
	Description string   `json:"description"`
	DescribedBy string   `json:"described_by"` // "document" (model text) or "ai"
	Evidence    []string `json:"evidence"`
}

// ModuleRows counts entities, screens and involved roles per module. A role is involved
// when it has a permission on one of the module's entities or screens.
func ModuleRows(m Model) []ModuleRow {
	entMod := map[string]string{}
	rows := map[string]*ModuleRow{}
	get := func(name string) *ModuleRow {
		if rows[name] == nil {
			rows[name] = &ModuleRow{Name: name, Roles: []string{}, Evidence: []string{}}
		}
		return rows[name]
	}
	for _, mod := range m.Modules {
		r := get(mod.Name)
		r.Description, r.DescribedBy = mod.Description, "document"
		r.Evidence = evidenceIDs(mod.Evidence)
	}
	scrMod := map[string]string{}
	for _, e := range m.Entities {
		entMod[e.Name] = moduleOf(e)
		get(moduleOf(e)).Entities++
	}
	for _, s := range m.Screens {
		mn := s.Module
		if mn == "" {
			mn = "Unassigned"
		}
		scrMod[s.Name] = mn
		get(mn).Screens++
	}
	roles := map[string]map[string]bool{}
	for _, p := range m.Permissions {
		mn := entMod[p.Subject]
		if p.SubjectType == "screen" {
			mn = scrMod[p.Subject]
		}
		if mn == "" {
			continue
		}
		if roles[mn] == nil {
			roles[mn] = map[string]bool{}
		}
		roles[mn][p.Role] = true
	}
	out := []ModuleRow{}
	for _, name := range sortedKeys(rows) {
		r := rows[name]
		r.Roles = sortedKeys(roles[name])
		if r.Roles == nil {
			r.Roles = []string{}
		}
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
