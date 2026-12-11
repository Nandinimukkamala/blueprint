package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// AsRole returns a Reader whose model hides the fields that role must not see. An empty role
// changes nothing. The role comes from the user's request, never from the model.
// shortcut: counts and document search are not filtered (a count shows how many fields exist,
// document quotes may still mention a hidden field); filter them if that ever has to be hidden too.
func AsRole(r Reader, role string) Reader {
	if role == "" {
		return r
	}
	return roleReader{r, role}
}

type roleReader struct {
	Reader
	role string
}

func (r roleReader) ModelJSONRun(ctx context.Context, runID string) (json.RawMessage, error) {
	raw, err := r.Reader.ModelJSONRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	return HideFields(raw, r.role)
}

// HideFields removes every field a "hidden" restriction names for role, from entities and from screens
// that show it, and drops the restriction list itself so hidden names are not listed anywhere else.
func HideFields(raw json.RawMessage, role string) (json.RawMessage, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("reading model: %w", err)
	}
	hidden := map[string]bool{} // "entity.field", lower case
	frs, _ := m["field_restrictions"].([]any)
	for _, x := range frs {
		if f, ok := x.(map[string]any); ok && f["role"] == role && f["restriction"] == "hidden" {
			hidden[strings.ToLower(fmt.Sprint(f["entity"])+"."+fmt.Sprint(f["field"]))] = true
		}
	}
	delete(m, "field_restrictions")
	if len(hidden) == 0 {
		return json.Marshal(m)
	}
	keep := func(list any, drop func(map[string]any) bool) []any {
		out := []any{}
		items, _ := list.([]any)
		for _, x := range items {
			if f, ok := x.(map[string]any); !ok || !drop(f) {
				out = append(out, x)
			}
		}
		return out
	}
	entities, _ := m["entities"].([]any)
	for _, e := range entities {
		if em, ok := e.(map[string]any); ok {
			name := strings.ToLower(fmt.Sprint(em["name"]))
			em["fields"] = keep(em["fields"], func(f map[string]any) bool { return hidden[name+"."+strings.ToLower(fmt.Sprint(f["name"]))] })
		}
	}
	screens, _ := m["screens"].([]any)
	for _, s := range screens {
		if sm, ok := s.(map[string]any); ok {
			ent := strings.ToLower(fmt.Sprint(sm["entity"]))
			sm["fields"] = keep(sm["fields"], func(f map[string]any) bool { return hidden[ent+"."+strings.ToLower(fmt.Sprint(f["entity_field"]))] })
		}
	}
	return json.Marshal(m)
}
