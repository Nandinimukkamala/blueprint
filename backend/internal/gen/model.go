// Package gen builds the deterministic artifacts (catalog, diagrams, DDL, endpoints,
// folder trees, module summary) from a project model. No LLM is involved here.
package gen

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Model is the project model as served by store.ModelJSONRun.
type Model struct {
	Modules       []Module       `json:"modules"`
	Entities      []Entity       `json:"entities"`
	Relationships []Relationship `json:"relationships"`
	Roles         []Role         `json:"roles"`
	Screens       []Screen       `json:"screens"`
	Permissions   []Permission   `json:"permissions"`

	FieldRestrictions []FieldRestriction `json:"field_restrictions"`
	Transitions       []Transition       `json:"transitions"`
}

// Transition is a state change of one status field, stated in the documents or (Status "assumed") added by the prototype.
type Transition struct {
	ID               string     `json:"id"`
	Entity           string     `json:"entity"`
	Field            string     `json:"field"`
	From             string     `json:"from"`
	To               string     `json:"to"`
	Action           string     `json:"action"`
	Role             string     `json:"role"`
	Status           string     `json:"status"`
	AssumptionReason string     `json:"assumption_reason"`
	Evidence         []Evidence `json:"evidence"`
}

// FieldRestriction says a role must not see ("hidden") or not change ("readonly") one entity field.
type FieldRestriction struct {
	ID               string     `json:"id"`
	Role             string     `json:"role"`
	Entity           string     `json:"entity"`
	Field            string     `json:"field"`
	Restriction      string     `json:"restriction"`
	Status           string     `json:"status"`
	AssumptionReason string     `json:"assumption_reason"`
	Evidence         []Evidence `json:"evidence"`
}

type Evidence struct {
	ID      string `json:"id"`
	ChunkID string `json:"chunk_id"`
	Quote   string `json:"quote"`
}

type Module struct {
	AssumptionReason string     `json:"assumption_reason"`
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	Status           string     `json:"status"`
	Evidence         []Evidence `json:"evidence"`
}

type Field struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	Required         bool     `json:"required"`
	EnumValues       []string `json:"enum_values"`
	Status           string   `json:"status"`
	AssumptionReason string   `json:"assumption_reason"`
}

type Entity struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Aliases          []string   `json:"aliases"`
	Description      string     `json:"description"`
	Module           string     `json:"module"`
	Status           string     `json:"status"`
	AssumptionReason string     `json:"assumption_reason"`
	Fields           []Field    `json:"fields"`
	Evidence         []Evidence `json:"evidence"`
}

type Relationship struct {
	ID               string     `json:"id"`
	From             string     `json:"from"`
	To               string     `json:"to"`
	Cardinality      string     `json:"cardinality"`
	Label            string     `json:"label"`
	Status           string     `json:"status"`
	AssumptionReason string     `json:"assumption_reason"`
	Evidence         []Evidence `json:"evidence"`
}

type Role struct {
	AssumptionReason string     `json:"assumption_reason"`
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	Status           string     `json:"status"`
	Evidence         []Evidence `json:"evidence"`
}

type ScreenField struct {
	Label       string `json:"label"`
	EntityField string `json:"entity_field"`
	Widget      string `json:"widget"`
	Required    bool   `json:"required"`
}

type Screen struct {
	AssumptionReason string        `json:"assumption_reason"`
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Kind             string        `json:"kind"`
	Description      string        `json:"description"`
	Module           string        `json:"module"`
	Entity           string        `json:"entity"`
	Status           string        `json:"status"`
	Fields           []ScreenField `json:"fields"`
	Evidence         []Evidence    `json:"evidence"`
}

type Permission struct {
	Status           string     `json:"status"`
	AssumptionReason string     `json:"assumption_reason"`
	ID               string     `json:"id"`
	SubjectID        string     `json:"subject_id"`
	Evidence         []Evidence `json:"evidence"`
	Role             string     `json:"role"`
	SubjectType      string     `json:"subject_type"`
	Subject          string     `json:"subject"`
	Action           string     `json:"action"`
}

func Decode(raw json.RawMessage) (Model, error) {
	var m Model
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("decoding model: %w", err)
	}
	return m, nil
}

// entity finds an entity by name or alias, ignoring case.
func (m Model) entity(name string) (Entity, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, e := range m.Entities {
		if strings.ToLower(e.Name) == n {
			return e, true
		}
	}
	for _, e := range m.Entities {
		for _, a := range e.Aliases {
			if strings.ToLower(a) == n {
				return e, true
			}
		}
	}
	return Entity{}, false
}

func evidenceIDs(ev []Evidence) []string {
	out := []string{}
	for _, e := range ev {
		out = append(out, e.ID)
	}
	return out
}

// oneLine makes document-derived text safe for a single-line comment.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

// words splits PascalCase / camelCase / free text into lower-case words.
func words(s string) []string {
	var out []string
	for _, part := range nonWord.Split(s, -1) {
		var cur []rune
		rs := []rune(part)
		for i, r := range rs {
			upper := r >= 'A' && r <= 'Z'
			if upper && len(cur) > 0 && (!(rs[i-1] >= 'A' && rs[i-1] <= 'Z') || (i+1 < len(rs) && rs[i+1] >= 'a' && rs[i+1] <= 'z')) {
				out = append(out, strings.ToLower(string(cur)))
				cur = nil
			}
			cur = append(cur, r)
		}
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
		}
	}
	return out
}

func snake(s string) string { return strings.Join(words(s), "_") }
func kebab(s string) string { return strings.Join(words(s), "-") }

// pluralize applies simple English rules (a shortcut: irregular plurals are not handled).
func pluralize(w string) string {
	switch {
	case strings.HasSuffix(w, "y") && len(w) > 1 && !strings.ContainsRune("aeiou", rune(w[len(w)-2])):
		return w[:len(w)-1] + "ies"
	case strings.HasSuffix(w, "s"), strings.HasSuffix(w, "x"), strings.HasSuffix(w, "ch"), strings.HasSuffix(w, "sh"):
		return w + "es"
	}
	return w + "s"
}

func pluralSnake(name string) string {
	w := words(name)
	if len(w) == 0 {
		return "items"
	}
	w[len(w)-1] = pluralize(w[len(w)-1])
	return strings.Join(w, "_")
}

// unique returns a function that makes names unique by appending _2, _3, ...
func unique() func(string) string {
	seen := map[string]bool{}
	return func(s string) string {
		n := s
		for i := 2; seen[n]; i++ {
			n = fmt.Sprintf("%s_%d", s, i)
		}
		seen[n] = true
		return n
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// moduleOf is the module an entity is listed under; entities without one go to "Unassigned".
func moduleOf(e Entity) string {
	if e.Module == "" {
		return "Unassigned"
	}
	return e.Module
}

// FindEntity finds an entity by name or alias, ignoring case.
func (m Model) FindEntity(name string) (Entity, bool) { return m.entity(name) }
