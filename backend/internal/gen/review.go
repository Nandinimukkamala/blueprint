package gen

import (
	"sort"
	"strings"
)

// ReviewItem is one thing that needs a person's decision. Kind: "assumed" (an item the analysis guessed) or "gap" (a rule-based gap).
type ReviewItem struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	SubjectType string `json:"subject_type"`
	Name        string `json:"name"` // the key the override endpoint takes (assumed) or the gap id (gap)
	Label       string `json:"label"`
	Reason      string `json:"reason"`
	Module      string `json:"module"`
	Severity    string `json:"severity,omitempty"`
	Quote       string `json:"quote,omitempty"`
	EvidenceID  string `json:"evidence_id,omitempty"`
	Editable    string `json:"editable"` // "", "text", "field_type", "cardinality"
	New         bool   `json:"new"`      // not in the approved baseline
}

type Progress struct {
	Module   string `json:"module"`
	Total    int    `json:"total"`
	Reviewed int    `json:"reviewed"`
}

type Review struct {
	Items   []ReviewItem `json:"items"`
	Overall Progress     `json:"overall"`
	Modules []Progress   `json:"modules"`
}

// modelItem is any element of the model, with the name an override uses for it.
type modelItem struct {
	typ, name, label, reason, module, status, evidenceID, quote, editable string
}

func (m Model) allItems() []modelItem {
	modOf := map[string]string{}
	for _, e := range m.Entities {
		modOf[e.Name] = moduleOf(e)
	}
	ev := func(l []Evidence) (string, string) { return firstEvidence(l) }
	var out []modelItem
	for _, x := range m.Modules {
		id, q := ev(x.Evidence)
		out = append(out, modelItem{"module", x.Name, "module " + x.Name, x.AssumptionReason, x.Name, x.Status, id, q, "text"})
	}
	for _, e := range m.Entities {
		id, q := ev(e.Evidence)
		out = append(out, modelItem{"entity", e.Name, "entity " + e.Name, e.AssumptionReason, moduleOf(e), e.Status, id, q, "text"})
		for _, f := range e.Fields {
			out = append(out, modelItem{"field", e.Name + "." + f.Name, "field " + e.Name + "." + f.Name + " (" + f.Type + ")", f.AssumptionReason, moduleOf(e), f.Status, id, q, "field_type"})
		}
	}
	for _, r := range m.Relationships {
		id, q := ev(r.Evidence)
		out = append(out, modelItem{"relationship", r.From + ">" + r.To, "link " + r.From + " → " + r.To, r.AssumptionReason, modOf[r.From], r.Status, id, q, "cardinality"})
	}
	for _, r := range m.Roles {
		id, q := ev(r.Evidence)
		out = append(out, modelItem{"role", r.Name, "role " + r.Name, r.AssumptionReason, project, r.Status, id, q, "text"})
	}
	for _, s := range m.Screens {
		id, q := ev(s.Evidence)
		mod := s.Module
		if mod == "" {
			mod = "Unassigned"
		}
		out = append(out, modelItem{"screen", s.Name, "screen " + s.Name, s.AssumptionReason, mod, s.Status, id, q, "text"})
	}
	for _, p := range m.Permissions {
		id, q := ev(p.Evidence)
		mod := project
		if p.SubjectType == "entity" && modOf[p.Subject] != "" {
			mod = modOf[p.Subject]
		}
		out = append(out, modelItem{"permission", strings.Join([]string{p.Role, p.SubjectType, p.Subject, p.Action}, "|"),
			p.Role + " may " + p.Action + " " + p.Subject, p.AssumptionReason, mod, p.Status, id, q, ""})
	}
	for _, r := range m.FieldRestrictions {
		id, q := ev(r.Evidence)
		out = append(out, modelItem{"field_restriction", r.Role + "|" + r.Entity + "." + r.Field,
			r.Role + ": " + r.Restriction + " " + r.Entity + "." + r.Field, r.AssumptionReason, modOf[r.Entity], r.Status, id, q, ""})
	}
	return out
}

// ruleGaps are the gaps that need a decision of their own. The "assumed" rule is left out: it is the assumed item itself.
func ruleGaps(m Model) []Gap {
	var out []Gap
	for _, g := range Gaps(m).Gaps {
		if g.Rule != "assumed" {
			out = append(out, g)
		}
	}
	return out
}

// ReviewQueue lists what is still undecided: assumed items of `after` (the model with decisions applied) and rule gaps
// without a decision. `before` is the same model without decisions, so what was decided still counts toward progress.
// `baseline` (may be nil) marks items that are not in the approved baseline. Pure code.
func ReviewQueue(before, after Model, decidedGaps map[string]string, baseline *Model) Review {
	inBase := map[string]bool{}
	if baseline != nil {
		for _, it := range baseline.allItems() {
			inBase[it.typ+"\x00"+it.name] = true
		}
		for _, g := range Gaps(*baseline).Gaps {
			inBase["gap\x00"+g.ID] = true
		}
	}
	total := map[string]bool{} // key -> module via mod map
	mod := map[string]string{}
	pending := map[string]bool{}
	var items []ReviewItem
	add := func(it ReviewItem, isPending bool) {
		total[it.Key] = true
		mod[it.Key] = it.Module
		if isPending {
			pending[it.Key] = true
			items = append(items, it)
		}
	}
	for _, it := range before.allItems() {
		if it.status == "assumed" {
			total["assumed\x00"+it.typ+"\x00"+it.name] = true
			mod["assumed\x00"+it.typ+"\x00"+it.name] = it.module
		}
	}
	for _, it := range after.allItems() {
		if it.status != "assumed" {
			continue
		}
		add(ReviewItem{Key: "assumed\x00" + it.typ + "\x00" + it.name, Kind: "assumed", SubjectType: it.typ, Name: it.name, Label: it.label,
			Reason: it.reason, Module: it.module, Quote: it.quote, EvidenceID: it.evidenceID, Editable: it.editable,
			New: baseline != nil && !inBase[it.typ+"\x00"+it.name]}, true)
	}
	for _, g := range ruleGaps(before) {
		k := "gap\x00" + g.ID
		total[k], mod[k] = true, g.Module
	}
	for _, g := range ruleGaps(after) {
		k := "gap\x00" + g.ID
		add(ReviewItem{Key: k, Kind: "gap", SubjectType: g.SubjectType, Name: g.ID, Label: g.Message, Reason: g.Hint, Module: g.Module,
			Severity: g.Severity, Quote: g.Quote, EvidenceID: g.EvidenceID, New: baseline != nil && !inBase[k]}, decidedGaps[g.ID] == "")
	}
	sort.SliceStable(items, func(i, j int) bool { // new items first, then by module, to keep a module's items together
		if items[i].New != items[j].New {
			return items[i].New
		}
		return items[i].Module < items[j].Module
	})
	r := Review{Items: items, Modules: []Progress{}}
	if r.Items == nil {
		r.Items = []ReviewItem{}
	}
	per := map[string]*Progress{}
	for k := range total {
		p := per[mod[k]]
		if p == nil {
			p = &Progress{Module: mod[k]}
			per[mod[k]] = p
		}
		p.Total++
		r.Overall.Total++
		if !pending[k] {
			p.Reviewed++
			r.Overall.Reviewed++
		}
	}
	for _, p := range per {
		r.Modules = append(r.Modules, *p)
	}
	sort.Slice(r.Modules, func(i, j int) bool { return r.Modules[i].Module < r.Modules[j].Module })
	return r
}
