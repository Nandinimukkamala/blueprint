package analyst

import (
	"fmt"
	"strings"

	"blueprint/internal/model"
)

var idSuffixes = []string{"id", "code", "ref", "number", "no"}

// deriveRelationships adds the relationships the entity fields imply and the model did not
// propose. Rules (all deterministic):
//  1. a reference field named after an entity -> one target has many owners (stored as one_to_many from the target); stated when an owner quote exists
//  2. <X>Line(s) next to X -> one_to_many "has lines"; stated only if a quote of X mentions lines
//  3. a non-reference field "<entity>Id/Code/Ref/Number/No" -> one target has many owners (stored as one_to_many from the target), assumed
//
// "vendorNote" matches none of them on purpose: only the whole name (plus an id suffix) counts.
// A pair the model already related is left alone.
func deriveRelationships(ents []model.Entity, have []model.Relationship) []model.Relationship {
	byKey := map[string]string{}
	for _, e := range ents {
		byKey[key(e.Name)] = e.Name
		for _, a := range e.Aliases {
			byKey[key(a)] = e.Name
		}
	}
	pair := func(a, b string) string {
		p := []string{key(a), key(b)}
		if p[0] > p[1] {
			p[0], p[1] = p[1], p[0]
		}
		return p[0] + "|" + p[1]
	}
	seen := map[string]bool{}
	for _, r := range have {
		seen[pair(r.From, r.To)] = true
	}
	var out []model.Relationship
	add := func(r model.Relationship) {
		if p := pair(r.From, r.To); !seen[p] && r.From != r.To {
			seen[p] = true
			out = append(out, r)
		}
	}
	for _, e := range ents {
		for _, f := range e.Fields {
			k := key(f.Name)
			ref := f.Type == "reference"
			stripped := false
			for _, s := range idSuffixes {
				if t := strings.TrimSuffix(k, s); t != k && byKey[t] != "" {
					k, stripped = t, true
					break
				}
			}
			target := byKey[k]
			if target == "" || (!ref && !stripped) {
				continue
			}
			r := model.Relationship{From: target, To: e.Name, Cardinality: "one_to_many", Label: f.Name}
			if ref && len(e.Evidence) > 0 {
				r.Status, r.Evidence = model.Stated, pickEvidence(e.Evidence, f.Name)
			} else {
				r.Status, r.Reason = model.Assumed, fmt.Sprintf("inferred from field %s.%s (%s), no quote states the link", e.Name, f.Name, f.Type)
				r.Evidence = pickEvidence(e.Evidence, f.Name)
			}
			add(r)
		}
	}
	for _, e := range ents {
		for _, suf := range []string{"line", "lines"} {
			child := byKey[key(e.Name)+suf]
			if child == "" {
				continue
			}
			r := model.Relationship{From: e.Name, To: child, Cardinality: "one_to_many", Label: "has lines", Status: model.Assumed,
				Reason: fmt.Sprintf("%s and %s follow the header/lines naming pattern", e.Name, child)}
			for _, ev := range e.Evidence {
				if strings.Contains(strings.ToLower(ev.Quote), "line") {
					r.Status, r.Reason, r.Evidence = model.Stated, "", []model.Evidence{ev}
					break
				}
			}
			add(r)
		}
	}
	return out
}

// pickEvidence prefers a quote that mentions the field, else the first one.
func pickEvidence(evs []model.Evidence, field string) []model.Evidence {
	for _, ev := range evs {
		if strings.Contains(key(ev.Quote), key(field)) {
			return []model.Evidence{ev}
		}
	}
	if len(evs) > 0 {
		return evs[:1]
	}
	return nil
}
