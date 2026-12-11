package analyst

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"blueprint/internal/model"
	"blueprint/internal/store"
)

const (
	minQuoteRunes = 4
	maxQuoteRunes = 200
)

// verifier turns one batch's raw extraction into model items, checking every
// quote against the real chunk text and resolving chunk labels itself.
type verifier struct {
	byLabel map[string]store.ChunkRef
	squash  string // whole batch text reduced to lowercase letters and digits
	warn    func(string)
}

func newVerifier(labels map[string]store.ChunkRef, warn func(string)) *verifier {
	var all strings.Builder
	for _, c := range labels {
		all.WriteString(c.Text)
		all.WriteByte(' ')
	}
	return &verifier{byLabel: labels, squash: key(all.String()), warn: warn}
}

func (v *verifier) mentioned(names ...string) bool {
	for _, n := range names {
		if k := key(n); k != "" && strings.Contains(v.squash, k) {
			return true
		}
	}
	return false
}

// evidence keeps only quotes that are really in the cited chunk (whitespace-insensitive).
func (v *verifier) evidence(raw []rawEvidence) []model.Evidence {
	var out []model.Evidence
	seen := map[string]bool{}
	for _, e := range raw {
		label := strings.ToLower(strings.Trim(strings.TrimSpace(e.ChunkID), "[]"))
		c, ok := v.byLabel[label]
		quote := model.NormalizeWS(e.Quote)
		if !ok || utf8.RuneCountInString(quote) < minQuoteRunes {
			continue
		}
		if r := []rune(quote); len(r) > maxQuoteRunes {
			quote = string(r[:maxQuoteRunes])
		}
		start, end, found := model.FindQuote(c.Text, quote)
		if !found {
			continue // the verifier keeps only quotes that match, so Located is always true here
		}
		if k := c.ID + "\x00" + quote; !seen[k] {
			seen[k] = true
			out = append(out, model.Evidence{ChunkID: c.ID, Quote: quote, Start: start, End: end, Located: true})
		}
	}
	return out
}

// judge decides an item's final status. namedInText says the item must be mentioned in the
// text to survive without evidence (entities, modules, roles, screens).
func (v *verifier) judge(kind, name, status, reason string, evs []model.Evidence, namedInText bool, names ...string) (string, string, bool) {
	if status != model.Assumed {
		status = model.Stated
	}
	switch {
	case len(evs) > 0:
		if status == model.Assumed && reason == "" {
			reason = "inferred from the text (no reason given)"
			v.warn(fmt.Sprintf("%s %q is assumed but gave no reason", kind, name))
		}
		return status, reason, true
	case status == model.Assumed && reason != "":
		return status, reason, true // a stated inference, nothing to verify
	case namedInText && !v.mentioned(names...):
		v.warn(fmt.Sprintf("dropped %s %q: its quotes could not be verified and its name is not in the text", kind, name))
		return "", "", false
	default:
		v.warn(fmt.Sprintf("downgraded %s %q to assumed: quote not verifiable", kind, name))
		return model.Assumed, "quote not verifiable", true
	}
}

// convert applies verification to a whole batch.
func (v *verifier) convert(r rawExtraction) model.Model {
	var m model.Model
	for _, x := range r.Modules {
		evs := v.evidence(x.Evidence)
		if st, why, ok := v.judge("module", x.Name, model.Stated, "", evs, true, x.Name); ok {
			m.Modules = append(m.Modules, model.Module{Name: x.Name, Description: x.Description, Status: st, Reason: why, Evidence: evs})
		}
	}
	for _, x := range r.Entities {
		evs := v.evidence(x.Evidence)
		st, why, ok := v.judge("entity", x.Name, x.Status, x.Reason, evs, true, append([]string{x.Name}, x.Aliases...)...)
		if !ok {
			continue
		}
		e := model.Entity{Name: x.Name, Description: x.Description, Module: x.Module, Status: st, Reason: why, Evidence: evs}
		for _, a := range x.Aliases {
			if strings.TrimSpace(a) != "" {
				e.Aliases = append(e.Aliases, a)
			}
		}
		for _, f := range x.Fields {
			fst, fwhy := f.Status, f.Reason
			if fst != model.Assumed {
				fst = model.Stated
			} else if fwhy == "" {
				fwhy = "inferred from the text (no reason given)"
			}
			e.Fields = append(e.Fields, model.Field{Name: f.Name, Type: f.Type, Required: f.Required, EnumValues: f.EnumValues, Status: fst, Reason: fwhy})
		}
		m.Entities = append(m.Entities, e)
	}
	for _, x := range r.Relationships {
		evs := v.evidence(x.Evidence)
		name := x.From + " -> " + x.To
		if st, why, ok := v.judge("relationship", name, x.Status, x.Reason, evs, false); ok {
			m.Relationships = append(m.Relationships, model.Relationship{From: x.From, To: x.To, Cardinality: x.Cardinality, Label: x.Label, Status: st, Reason: why, Evidence: evs})
		}
	}
	for _, x := range r.Roles {
		evs := v.evidence(x.Evidence)
		if st, why, ok := v.judge("role", x.Name, model.Stated, "", evs, true, x.Name); ok {
			m.Roles = append(m.Roles, model.Role{Name: x.Name, Description: x.Description, Status: st, Reason: why, Evidence: evs})
		}
	}
	for _, x := range r.Screens {
		evs := v.evidence(x.Evidence)
		st, why, ok := v.judge("screen", x.Name, model.Stated, "", evs, true, x.Name)
		if !ok {
			continue
		}
		s := model.Screen{Name: x.Name, Kind: x.Kind, Description: x.Description, Entity: x.Entity, Status: st, Reason: why, Evidence: evs}
		for _, f := range x.Fields {
			s.Fields = append(s.Fields, model.ScreenField{Label: f.Label, EntityField: f.EntityField, Widget: f.Widget, Required: f.Required})
		}
		m.Screens = append(m.Screens, s)
	}
	for _, x := range r.Permissions {
		evs := v.evidence(x.Evidence)
		name := fmt.Sprintf("%s %s %s", x.Role, x.Action, x.Subject)
		if st, why, ok := v.judge("permission", name, model.Stated, "", evs, false); ok {
			m.Permissions = append(m.Permissions, model.Permission{Role: x.Role, SubjectType: x.SubjectType, Subject: x.Subject, Action: x.Action, Status: st, Reason: why, Evidence: evs})
		}
	}
	return m
}
