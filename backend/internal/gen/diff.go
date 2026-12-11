package gen

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Change is one added, removed or changed item. Evidence comes from the version the item
// exists in (the newer one, or the older one for removed items) so the UI can open it.
type Change struct {
	Kind     string     `json:"kind"` // added | removed | changed
	Name     string     `json:"name"`
	Parent   string     `json:"parent,omitempty"` // entity name, for fields
	Details  []string   `json:"details,omitempty"`
	Status   string     `json:"status,omitempty"`
	Evidence []Evidence `json:"evidence"`
}

type ModelDiff struct {
	Entities      []Change `json:"entities"`
	Fields        []Change `json:"fields"`
	Relationships []Change `json:"relationships"`
	Roles         []Change `json:"roles"`
	Screens       []Change `json:"screens"`
	Permissions   []Change `json:"permissions"`

	FieldRestrictions []Change `json:"field_restrictions"`
}

func normName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// item is what the generic comparison needs from any model element.
type item struct {
	key, name, parent, status string
	attrs                     map[string]string
	ev                        []Evidence
}

func compare(from, to []item) []Change {
	old := map[string]item{}
	for _, it := range from {
		old[it.key] = it
	}
	seen := map[string]bool{}
	out := []Change{}
	for _, n := range to {
		seen[n.key] = true
		o, ok := old[n.key]
		if !ok {
			out = append(out, Change{Kind: "added", Name: n.name, Parent: n.parent, Status: n.status, Evidence: n.ev})
			continue
		}
		var d []string
		keys := make([]string, 0, len(n.attrs))
		for k := range n.attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if o.attrs[k] != n.attrs[k] {
				d = append(d, fmt.Sprintf("%s: %q → %q", k, o.attrs[k], n.attrs[k]))
			}
		}
		if len(d) > 0 {
			out = append(out, Change{Kind: "changed", Name: n.name, Parent: n.parent, Details: d, Status: n.status, Evidence: n.ev})
		}
	}
	for _, o := range from {
		if !seen[o.key] {
			out = append(out, Change{Kind: "removed", Name: o.name, Parent: o.parent, Status: o.status, Evidence: o.ev})
		}
	}
	return out
}

func entityItems(m Model) (ents, fields []item) {
	for _, e := range m.Entities {
		al := append([]string(nil), e.Aliases...)
		sort.Strings(al)
		ents = append(ents, item{key: normName(e.Name), name: e.Name, status: e.Status, ev: e.Evidence, attrs: map[string]string{
			"module": e.Module, "description": e.Description, "status": e.Status, "aliases": strings.Join(al, ", ")}})
		for _, f := range e.Fields {
			fields = append(fields, item{key: normName(e.Name) + "." + normName(f.Name), name: f.Name, parent: e.Name, status: f.Status, ev: e.Evidence, attrs: map[string]string{
				"type": f.Type, "required": fmt.Sprint(f.Required), "values": strings.Join(f.EnumValues, ", "), "status": f.Status}})
		}
	}
	return
}

func pairKey(a, b string) string {
	x, y := normName(a), normName(b)
	if x > y {
		x, y = y, x
	}
	return x + "|" + y
}

// Diff compares two models, matching items by normalized name (relationships by unordered
// entity pair, permissions by role+subject+action). Pure code, no LLM.
func Diff(a, b Model) ModelDiff {
	ae, af := entityItems(a)
	be, bf := entityItems(b)
	d := ModelDiff{Entities: compare(ae, be), Fields: compare(af, bf)}
	rel := func(m Model) (o []item) {
		for _, r := range m.Relationships {
			o = append(o, item{key: pairKey(r.From, r.To), name: r.From + " – " + r.To, status: r.Status,
				attrs: map[string]string{"cardinality": r.Cardinality, "label": r.Label, "status": r.Status}})
		}
		return
	}
	d.Relationships = compare(rel(a), rel(b))
	roles := func(m Model) (o []item) {
		for _, r := range m.Roles {
			o = append(o, item{key: normName(r.Name), name: r.Name, status: r.Status, attrs: map[string]string{"description": r.Description, "status": r.Status}})
		}
		return
	}
	d.Roles = compare(roles(a), roles(b))
	scr := func(m Model) (o []item) {
		for _, s := range m.Screens {
			o = append(o, item{key: normName(s.Name), name: s.Name, status: s.Status, ev: s.Evidence, attrs: map[string]string{
				"kind": s.Kind, "entity": s.Entity, "module": s.Module, "description": s.Description, "status": s.Status}})
		}
		return
	}
	d.Screens = compare(scr(a), scr(b))
	perm := func(m Model) (o []item) {
		for _, p := range m.Permissions {
			n := fmt.Sprintf("%s %s %s", p.Role, p.Action, p.Subject)
			o = append(o, item{key: normName(p.Role) + "|" + p.SubjectType + "|" + normName(p.Subject) + "|" + normName(p.Action), name: n, ev: p.Evidence, attrs: map[string]string{}})
		}
		return
	}
	d.Permissions = compare(perm(a), perm(b))
	fr := func(m Model) (o []item) {
		for _, r := range m.FieldRestrictions {
			o = append(o, item{key: normName(r.Role) + "|" + normName(r.Entity) + "|" + normName(r.Field), name: fmt.Sprintf("%s: %s.%s", r.Role, r.Entity, r.Field),
				status: r.Status, ev: r.Evidence, attrs: map[string]string{"restriction": r.Restriction, "status": r.Status}})
		}
		return
	}
	d.FieldRestrictions = compare(fr(a), fr(b))
	return d
}
