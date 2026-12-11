package gen

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Gap is something the documents leave open. Built by plain rules over the model, never by an LLM.
type Gap struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"` // high | medium | low
	Rule        string `json:"rule"`
	Module      string `json:"module"`
	SubjectType string `json:"subject_type"`
	Subject     string `json:"subject"`
	Message     string `json:"message"`
	Hint        string `json:"hint"`
	Quote       string `json:"quote"`
	EvidenceID  string `json:"evidence_id"`
}

// ModuleScore: share of a module's items (entities, fields, screens) that no gap points at.
type ModuleScore struct {
	Module  string `json:"module"`
	Items   int    `json:"items"`
	Flagged int    `json:"flagged"`
	Score   int    `json:"score"` // 0-100
}

type GapReport struct {
	Gaps    []Gap         `json:"gaps"`
	Modules []ModuleScore `json:"modules"`
}

const project = "Whole project"

var sevRank = map[string]int{"high": 0, "medium": 1, "low": 2}

// "must be recorded", "should be logged": a record the text asks for but never names or describes.
var impliedRecord = regexp.MustCompile(`(?i)\b(must|should|shall|needs? to|has to) be (recorded|logged|stored|tracked|kept)\b`)

func firstEvidence(ev []Evidence) (string, string) {
	if len(ev) == 0 {
		return "", ""
	}
	return ev[0].ID, oneLine(ev[0].Quote)
}

// Gaps lists what is missing or unconfirmed in the model, most severe first, with a per-module completeness score.
func Gaps(m Model) GapReport {
	var gaps []Gap
	flagged := map[string]bool{} // "type\x00subject"
	add := func(g Gap) {
		g.ID = fmt.Sprintf("%s:%s:%s", g.Rule, g.SubjectType, g.Subject)
		gaps = append(gaps, g)
		flagged[g.SubjectType+"\x00"+g.Subject] = true
	}
	modOf := map[string]string{}
	for _, e := range m.Entities {
		modOf[e.Name] = moduleOf(e)
	}
	related := map[string]bool{}
	for _, r := range m.Relationships {
		related[r.From], related[r.To] = true, true
	}

	for _, e := range m.Entities {
		evID, q := firstEvidence(e.Evidence)
		if e.Status == "assumed" {
			add(Gap{Severity: "medium", Rule: "assumed", Module: moduleOf(e), SubjectType: "entity", Subject: e.Name,
				Message: fmt.Sprintf("%s was assumed, not stated: %s", e.Name, e.AssumptionReason), Hint: "Confirm, edit or reject it on the Review page.", Quote: q, EvidenceID: evID})
		}
		if len(e.Fields) == 0 {
			add(Gap{Severity: "high", Rule: "no_fields", Module: moduleOf(e), SubjectType: "entity", Subject: e.Name,
				Message: e.Name + " has no fields.", Hint: "List the data kept for " + e.Name + " (name, type, required or not).", Quote: q, EvidenceID: evID})
		}
		if !related[e.Name] && len(m.Entities) > 1 {
			add(Gap{Severity: "low", Rule: "isolated", Module: moduleOf(e), SubjectType: "entity", Subject: e.Name,
				Message: e.Name + " is not linked to any other entity.", Hint: "Say which entity it belongs to or refers to.", Quote: q, EvidenceID: evID})
		}
		if impliedRecord.MatchString(strings.Join(quotes(e.Evidence), " ")) {
			for _, x := range e.Evidence {
				if impliedRecord.MatchString(x.Quote) {
					add(Gap{Severity: "medium", Rule: "unnamed_record", Module: moduleOf(e), SubjectType: "entity", Subject: e.Name,
						Message: fmt.Sprintf("The text says something must be recorded, but never names the record. %s is a guess.", e.Name),
						Hint:    "Name it and list what it holds, for example “Approval Log: PO, decision, decided by, decided at, comment”.", Quote: oneLine(x.Quote), EvidenceID: x.ID})
					break
				}
			}
		}
		for _, f := range e.Fields {
			if f.Status == "assumed" {
				add(Gap{Severity: "low", Rule: "assumed", Module: moduleOf(e), SubjectType: "field", Subject: e.Name + "." + f.Name,
					Message: fmt.Sprintf("%s.%s was assumed: %s", e.Name, f.Name, f.AssumptionReason), Hint: "Confirm, edit or reject it on the Review page.", Quote: q, EvidenceID: evID})
			}
			if f.Type == "enum" && strings.EqualFold(f.Name, "status") && len(f.EnumValues) > 1 {
				add(Gap{Severity: "medium", Rule: "no_transitions", Module: moduleOf(e), SubjectType: "entity", Subject: e.Name,
					Message: fmt.Sprintf("%s has statuses (%s) but the documents do not say who may move it from one to the next.", e.Name, strings.Join(f.EnumValues, ", ")),
					Hint:    "Add one sentence per move, for example “A Requester can move a PO from Draft to Pending Approval; an Approver can move it to Approved or Rejected”.", Quote: q, EvidenceID: evID})
			}
		}
	}
	for _, r := range m.Relationships {
		if r.Status == "assumed" {
			evID, q := firstEvidence(r.Evidence)
			add(Gap{Severity: "low", Rule: "assumed", Module: modOf[r.From], SubjectType: "relationship", Subject: r.From + ">" + r.To,
				Message: fmt.Sprintf("The link %s → %s was assumed: %s", r.From, r.To, r.AssumptionReason), Hint: "Confirm, edit or reject it on the Review page.", Quote: q, EvidenceID: evID})
		}
	}
	for _, s := range m.Screens {
		evID, q := firstEvidence(s.Evidence)
		mod := s.Module
		if mod == "" {
			mod = project
		}
		if s.Status == "assumed" {
			add(Gap{Severity: "medium", Rule: "assumed", Module: mod, SubjectType: "screen", Subject: s.Name,
				Message: s.Name + " was assumed, not described.", Hint: "Confirm, edit or reject it on the Review page.", Quote: q, EvidenceID: evID})
		}
		if len(s.Fields) == 0 && s.Kind != "dashboard" {
			add(Gap{Severity: "medium", Rule: "screen_no_fields", Module: mod, SubjectType: "screen", Subject: s.Name,
				Message: s.Name + " has no fields listed.", Hint: "List what the screen shows or asks for.", Quote: q, EvidenceID: evID})
		}
	}
	for _, r := range m.Roles {
		evID, q := firstEvidence(r.Evidence)
		if r.Status == "assumed" {
			add(Gap{Severity: "low", Rule: "assumed", Module: project, SubjectType: "role", Subject: r.Name,
				Message: r.Name + " was assumed, not stated.", Hint: "Confirm, edit or reject it on the Review page.", Quote: q, EvidenceID: evID})
		}
		has := false
		for _, p := range m.Permissions {
			has = has || p.Role == r.Name
		}
		if !has {
			add(Gap{Severity: "high", Rule: "role_no_permissions", Module: project, SubjectType: "role", Subject: r.Name,
				Message: r.Name + " has no permissions in the documents.", Hint: "Say what " + r.Name + " can view, create, edit, delete or approve.", Quote: q, EvidenceID: evID})
		}
	}

	sort.SliceStable(gaps, func(i, j int) bool { return sevRank[gaps[i].Severity] < sevRank[gaps[j].Severity] })
	return GapReport{Gaps: nonNil(gaps), Modules: scores(m, flagged)}
}

func quotes(ev []Evidence) []string {
	out := make([]string, 0, len(ev))
	for _, e := range ev {
		out = append(out, e.Quote)
	}
	return out
}

func nonNil(g []Gap) []Gap {
	if g == nil {
		return []Gap{}
	}
	return g
}

func scores(m Model, flagged map[string]bool) []ModuleScore {
	type tally struct{ items, flagged int }
	t := map[string]*tally{}
	count := func(mod, typ, subject string) {
		if t[mod] == nil {
			t[mod] = &tally{}
		}
		t[mod].items++
		if flagged[typ+"\x00"+subject] {
			t[mod].flagged++
		}
	}
	for _, e := range m.Entities {
		count(moduleOf(e), "entity", e.Name)
		for _, f := range e.Fields {
			count(moduleOf(e), "field", e.Name+"."+f.Name)
		}
	}
	for _, s := range m.Screens {
		mod := s.Module
		if mod == "" {
			mod = project
		}
		count(mod, "screen", s.Name)
	}
	for _, r := range m.Roles {
		count(project, "role", r.Name)
	}
	out := []ModuleScore{}
	for _, k := range sortedKeys(t) {
		v := t[k]
		out = append(out, ModuleScore{Module: k, Items: v.items, Flagged: v.flagged, Score: 100 * (v.items - v.flagged) / v.items})
	}
	return out
}
