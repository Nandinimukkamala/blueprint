package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"blueprint/internal/gen"
	"blueprint/internal/llm"
)

// Validate checks a UI spec against the v1 schema.
func Validate(raw []byte) error { return llm.ValidateJSON(Schema(), raw) }

// Prepare validates a model-produced spec, then fixes it against the project model:
//   - the screen name is forced to the real screen's name;
//   - every entity_field must resolve to "Entity.field" in the model; one that does not is
//     kept but flagged custom=true (shown with an "assumed" badge), and one that does has
//     custom removed;
//   - a role on an action that is not a role of the project is removed.
//
// Each fix adds a warning. The result is valid UI spec JSON.
func Prepare(raw []byte, m gen.Model, screen string) (json.RawMessage, []string, error) {
	if err := Validate(raw); err != nil {
		return nil, nil, err
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, nil, fmt.Errorf("decoding ui spec: %w", err)
	}
	var warnings []string
	if spec["screen"] != screen {
		warnings = append(warnings, fmt.Sprintf("screen name %q replaced by %q", spec["screen"], screen))
		spec["screen"] = screen
	}
	roles := map[string]bool{}
	for _, r := range m.Roles {
		roles[strings.ToLower(r.Name)] = true
	}
	fix := func(item map[string]any, where string) {
		ef, _ := item["entity_field"].(string)
		delete(item, "custom")
		if ef != "" && !resolves(m, ef) {
			item["custom"] = true
			warnings = append(warnings, fmt.Sprintf("%s: %q is not a field in the model (marked custom)", where, ef))
		}
	}
	eachMap := func(block map[string]any, key string, f func(map[string]any)) {
		items, _ := block[key].([]any)
		for _, it := range items {
			if mm, ok := it.(map[string]any); ok {
				f(mm)
			}
		}
	}
	layout, _ := spec["layout"].([]any)
	for _, b := range layout {
		block, _ := b.(map[string]any)
		title, _ := block["title"].(string)
		where := fmt.Sprintf("%v %q", block["type"], title)
		eachMap(block, "fields", func(f map[string]any) { fix(f, where) })
		eachMap(block, "columns", func(c map[string]any) { fix(c, where) })
		eachMap(block, "actions", func(a map[string]any) {
			if r, _ := a["role"].(string); r != "" && !roles[strings.ToLower(r)] {
				warnings = append(warnings, fmt.Sprintf("action %v: role %q is not a role of this project (removed)", a["label"], r))
				delete(a, "role")
			}
		})
	}
	out, err := json.Marshal(spec)
	if err != nil {
		return nil, nil, err
	}
	if err := Validate(out); err != nil { // the fixes must keep the spec valid
		return nil, nil, fmt.Errorf("spec invalid after fixes: %w", err)
	}
	return out, warnings, nil
}

// resolves reports whether "Entity.field" names a field of an entity (or alias) in the model.
func resolves(m gen.Model, ref string) bool {
	ent, field, ok := strings.Cut(ref, ".")
	if !ok {
		return false
	}
	for _, e := range m.Entities {
		if !strings.EqualFold(e.Name, strings.TrimSpace(ent)) && !hasAlias(e, ent) {
			continue
		}
		for _, f := range e.Fields {
			if strings.EqualFold(f.Name, strings.TrimSpace(field)) {
				return true
			}
		}
	}
	return false
}

func hasAlias(e gen.Entity, name string) bool {
	for _, a := range e.Aliases {
		if strings.EqualFold(a, strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}
