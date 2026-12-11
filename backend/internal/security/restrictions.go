package security

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"blueprint/internal/gen"
)

var (
	negation = regexp.MustCompile(`(?i)\b(must not|mustn't|cannot|can not|can't|should not|shall not|may not|never)\b`)
	verbs    = regexp.MustCompile(`(?i)\b(see|view|access|be visible|be shown|be displayed|edit|change|delete|approve|create)\b`)
	split    = regexp.MustCompile(`[.!?\n]+`)
)

var stop = map[string]bool{"the": true, "and": true, "or": true, "must": true, "not": true, "be": true, "visible": true, "see": true, "view": true,
	"to": true, "a": true, "an": true, "of": true, "can": true, "cannot": true, "should": true, "access": true, "shall": true, "may": true,
	"never": true, "edit": true, "change": true, "delete": true, "approve": true, "create": true, "shown": true, "displayed": true,
	"by": true, "for": true, "in": true, "is": true, "are": true, "that": true, "their": true, "his": true, "her": true, "it": true, "any": true}

// actionsFor maps the verb of a restriction to the permission actions that would contradict it.
func actionsFor(verb string) []string {
	switch strings.ToLower(verb) {
	case "edit", "change":
		return []string{"edit"}
	case "delete":
		return []string{"delete"}
	case "approve":
		return []string{"approve"}
	case "create":
		return []string{"create"}
	}
	return []string{"view", "create", "edit", "delete", "approve"} // any access shows the data
}

func singular(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
		return w[:len(w)-1]
	}
	return w
}

func roleRegexp(name string) *regexp.Regexp {
	ws := wordsOf(name)
	if len(ws) == 0 {
		return nil
	}
	for i := range ws {
		ws[i] = regexp.QuoteMeta(ws[i])
	}
	return regexp.MustCompile(`(?i)\b` + strings.Join(ws, `[\s_-]*`) + `\b`)
}

// r8Restrictions finds sentences such as "Prices and amounts must not be visible to the
// Storekeeper" and checks them against the permissions. The permission model has no
// field-level rules, so a restriction on fields can never be fully expressed: it is reported
// as medium ("not represented"), or high when a permission grants what the sentence forbids.
func r8Restrictions(ctx context.Context, m gen.Model, docs Docs) ([]Finding, error) {
	chunks, err := docs.Chunks(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading documents for restrictions: %w", err)
	}
	type roleRe struct {
		role gen.Role
		re   *regexp.Regexp
	}
	var res []roleRe
	for _, r := range m.Roles {
		if re := roleRegexp(r.Name); re != nil {
			res = append(res, roleRe{r, re})
		}
	}
	var out []Finding
	seen := map[string]bool{}
	for _, c := range chunks {
		for _, sentence := range split.Split(c.Text, -1) {
			sentence = strings.TrimSpace(sentence)
			verb := verbs.FindString(sentence)
			if len(sentence) < 8 || verb == "" || !negation.MatchString(sentence) {
				continue
			}
			for _, rr := range res {
				if !rr.re.MatchString(sentence) || seen[rr.role.Name+"|"+sentence] {
					continue
				}
				seen[rr.role.Name+"|"+sentence] = true
				if f, ok := restrictionFinding(m, rr.role, sentence, verb, c.ChunkID); ok {
					out = append(out, f)
				}
			}
		}
	}
	return out, nil
}

// restrictionFinding returns false when the model already records a field restriction for the
// role on one of the fields the sentence is about: the documented rule is then represented.
func restrictionFinding(m gen.Model, role gen.Role, sentence, verb, chunkID string) (Finding, bool) {
	tokens := map[string]bool{}
	roleWords := map[string]bool{}
	for _, w := range wordsOf(role.Name) {
		roleWords[w] = true
	}
	for _, w := range wordsOf(sentence) {
		if w = singular(w); len(w) >= 3 && !stop[w] && !roleWords[w] {
			tokens[w] = true
		}
	}
	var fields []string
	owners := map[string]bool{}
	for _, e := range m.Entities {
		entityMatch := false
		for _, w := range wordsOf(e.Name) {
			entityMatch = entityMatch || tokens[singular(w)]
		}
		if entityMatch {
			owners[e.Name] = true
		}
		for _, f := range e.Fields {
			for _, w := range wordsOf(f.Name) {
				if tokens[singular(w)] {
					fields = append(fields, e.Name+"."+f.Name)
					owners[e.Name] = true
					break
				}
			}
		}
	}
	sort.Strings(fields)
	if len(fields) > 10 {
		fields = fields[:10]
	}
	for _, fr := range m.FieldRestrictions {
		if fr.Role == role.Name && slices.Contains(fields, fr.Entity+"."+fr.Field) {
			return Finding{}, false
		}
	}
	grants := map[string]bool{}
	for _, a := range actionsFor(verb) {
		grants[a] = true
	}
	var conflicts []string
	for _, p := range m.Permissions {
		if p.Role == role.Name && p.SubjectType == "entity" && owners[p.Subject] && grants[p.Action] {
			conflicts = append(conflicts, fmt.Sprintf("%s can %s %s", role.Name, p.Action, p.Subject))
		}
	}
	quote := sentence
	if r := []rune(quote); len(r) > 200 {
		quote = string(r[:200])
	}
	f := Finding{Rule: "R8", SubjectType: "role", SubjectID: role.ID, Subject: role.Name, Evidence: []Evidence{{ChunkID: chunkID, Quote: quote}}}
	switch {
	case len(conflicts) > 0:
		f.Severity = "high"
		f.Message = fmt.Sprintf("The documents say: \"%s\" but the permissions allow it (%s).", quote, strings.Join(conflicts, "; "))
		f.Recommendation = "Remove these permissions or hide the fields for this role so the documented restriction holds."
	case len(fields) > 0:
		f.Severity = "medium"
		f.Message = fmt.Sprintf("The documents say: \"%s\". No field restriction for this role is recorded in the model, so nothing enforces this. Fields concerned: %s.", quote, strings.Join(fields, ", "))
		f.Recommendation = "Record a field restriction (hidden or read-only) for this role, enforce it, and test that the restriction holds."
	default:
		f.Severity = "low"
		f.Message = fmt.Sprintf("The documents say: \"%s\". It could not be matched to specific entities or fields in the model.", quote)
		f.Recommendation = "State which data or actions this restriction covers so it can be enforced and tested."
	}
	return f, true
}
