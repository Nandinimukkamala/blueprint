package gen

import (
	"fmt"
	"sort"
	"strings"
)

// Endpoint is one REST endpoint. Roles lists the roles the model allows to do it (when known).
type Endpoint struct {
	Method   string   `json:"method"`
	Path     string   `json:"path"`
	Entity   string   `json:"entity"`
	Kind     string   `json:"kind"` // crud | action
	Summary  string   `json:"summary"`
	Roles    []string `json:"roles"`
	Evidence []string `json:"evidence"`
}

// ActionProposal is a domain action suggested by the LLM (already schema-checked).
type ActionProposal struct {
	Entity           string `json:"entity"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	PermissionAction string `json:"permission_action"`
}

func basePath(e Entity) string { return "/" + strings.ReplaceAll(pluralSnake(e.Name), "_", "-") }

func rolesFor(m Model, entity, action string) []string {
	set := map[string]bool{}
	for _, p := range m.Permissions {
		if p.SubjectType == "entity" && p.Subject == entity && p.Action == action {
			set[p.Role] = true
		}
	}
	return sortedKeys(set)
}

// Endpoints returns CRUD endpoints for every entity plus the proposed domain actions that
// pass validation. Actions for unknown entities, with unusable names, or duplicated are
// dropped, each with a warning.
func Endpoints(m Model, actions []ActionProposal) ([]Endpoint, []string) {
	var eps []Endpoint
	var warnings []string
	for _, e := range m.Entities {
		base, ev := basePath(e), evidenceIDs(e.Evidence)
		for _, c := range []struct{ method, path, summary, perm string }{
			{"GET", base, "List " + e.Name, "view"},
			{"POST", base, "Create " + e.Name, "create"},
			{"GET", base + "/{id}", "Get " + e.Name, "view"},
			{"PUT", base + "/{id}", "Update " + e.Name, "edit"},
			{"DELETE", base + "/{id}", "Delete " + e.Name, "delete"},
		} {
			eps = append(eps, Endpoint{c.method, c.path, e.Name, "crud", c.summary, rolesFor(m, e.Name, c.perm), ev})
		}
	}
	seen := map[string]bool{}
	for _, a := range actions {
		e, ok := m.entity(a.Entity)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("dropped action %q: unknown entity %q", a.Name, a.Entity))
			continue
		}
		name := kebab(a.Name)
		if name == "" || len(name) > 40 {
			warnings = append(warnings, fmt.Sprintf("dropped action %q on %s: unusable name", a.Name, e.Name))
			continue
		}
		path := basePath(e) + "/{id}/" + name
		if seen[path] {
			warnings = append(warnings, fmt.Sprintf("dropped duplicate action %s", path))
			continue
		}
		seen[path] = true
		perm := a.PermissionAction
		switch perm {
		case "view", "create", "edit", "delete", "approve":
		case "":
		default:
			warnings = append(warnings, fmt.Sprintf("ignored unknown permission %q on action %s", perm, path))
			perm = ""
		}
		summary := oneLine(a.Description)
		if summary == "" {
			summary = name + " " + e.Name
		}
		eps = append(eps, Endpoint{"POST", path, e.Name, "action", summary, rolesFor(m, e.Name, perm), evidenceIDs(e.Evidence)})
	}
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].Path != eps[j].Path {
			return eps[i].Path < eps[j].Path
		}
		return eps[i].Method < eps[j].Method
	})
	return eps, warnings
}
