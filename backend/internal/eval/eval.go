// Package eval scores an extracted project model against a hand-labeled expected file.
// It is pure code: no LLM and no database, so the metrics themselves are unit-tested.
package eval

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"blueprint/internal/gen"
)

// Expected is the hand-labeled ground truth (sample/*.expected.json). Unknown keys are ignored.
type Expected struct {
	Document string `json:"document"`
	Entities []struct {
		Name      string   `json:"name"`
		Aliases   []string `json:"aliases"`
		KeyFields []string `json:"key_fields"`
	} `json:"entities"`
	Optional []struct {
		Name    string   `json:"name"`
		Aliases []string `json:"aliases"`
	} `json:"optional_entities"`
	Relationships []struct{ From, To string }              `json:"relationships"`
	Roles         []string                                 `json:"roles"`
	Screens       []struct{ Name string }                  `json:"screens"`
	Permissions   []struct{ Role, Action, Subject string } `json:"permissions"`
	Restrictions  []struct{ Role, Entity, Field string }   `json:"field_restrictions"`
}

// Count is one category's tally: true positives, items the model produced, items expected.
type Count struct{ TP, Got, Want int }

func (c Count) P() float64 { return div(c.TP, c.Got) }
func (c Count) R() float64 { return div(c.TP, c.Want) }
func (c Count) F1() float64 {
	if p, r := c.P(), c.R(); p+r > 0 {
		return 2 * p * r / (p + r)
	}
	return 0
}

func div(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// Categories are the scored kinds, in report order.
var Categories = []string{"entities", "fields", "relationships", "roles", "screens", "permissions", "restrictions"}

// Ratio is found/total; a zero total scores as 1 so an empty label list never punishes the model.
type Ratio struct{ Found, Total int }

func (r Ratio) Value() float64 {
	if r.Total == 0 {
		return 1
	}
	return float64(r.Found) / float64(r.Total)
}

func (r Ratio) String() string { return fmt.Sprintf("%.0f%% (%d/%d)", r.Value()*100, r.Found, r.Total) }

type Result struct {
	Sample                                     string
	EntityPrecision, EntityRecall, EntityF1    float64
	Fields, Relationships, Roles, Screens      Ratio
	WithEvidence, Items                        int // items (entities, relationships, roles, screens, modules) that cite at least one quote
	Assumed                                    int
	HallucEntities, HallucRoles, HallucScreens int
	Entities                                   int // entities the model produced
	TokensIn, TokensOut                        int64
	Missing                                    []string // expected entities the model did not produce
	QuoteFails                                 int      // items whose quote could not be verified (from the analysis warnings)
	Stats                                      map[string]Count
}

func norm(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }), "")
}

// fieldMatch accepts an exact normalized match, or one name extending the other
// ("paymentTerms" vs "paymentTermsDays"), as long as the shorter name is distinctive (5+ chars).
func fieldMatch(want, got string) bool {
	w, g := norm(want), norm(got)
	if w == g {
		return true
	}
	if len(w) >= 5 && strings.HasPrefix(g, w) {
		return true
	}
	return len(g) >= 5 && strings.HasPrefix(w, g)
}

// screenMatch is an exact normalized match or one name containing the other ("Dashboard" vs "PO Dashboard").
func screenMatch(want, got string) bool {
	w, g := norm(want), norm(got)
	return w == g || (len(w) >= 6 && strings.Contains(g, w)) || (len(g) >= 6 && strings.Contains(w, g))
}

func names(name string, aliases []string) map[string]bool {
	m := map[string]bool{norm(name): true}
	for _, a := range aliases {
		m[norm(a)] = true
	}
	return m
}

func has(set map[string]bool, name string, aliases []string) bool {
	if set[norm(name)] {
		return true
	}
	for _, a := range aliases {
		if set[norm(a)] {
			return true
		}
	}
	return false
}

// Score compares the model with the expected labels.
func Score(exp Expected, m gen.Model) Result {
	r := Result{Entities: len(m.Entities), Stats: map[string]Count{}}

	// entities: each expected entity is matched by at most one model entity
	canon := map[string]string{} // model entity name (normalized) -> expected canonical name (normalized)
	used := map[int]bool{}
	matched := 0
	for _, e := range exp.Entities {
		set := names(e.Name, e.Aliases)
		hit := -1
		for i, me := range m.Entities {
			if !used[i] && has(set, me.Name, me.Aliases) {
				hit = i
				break
			}
		}
		if hit < 0 {
			r.Missing = append(r.Missing, e.Name)
		} else {
			used[hit] = true
			matched++
			canon[norm(m.Entities[hit].Name)] = norm(e.Name)
		}
		// key fields of this entity
		for _, kf := range e.KeyFields {
			r.Fields.Total++
			if hit < 0 {
				continue
			}
			for _, f := range m.Entities[hit].Fields {
				if fieldMatch(kf, f.Name) {
					r.Fields.Found++
					break
				}
			}
		}
	}
	for i, me := range m.Entities {
		if used[i] {
			continue
		}
		optional := false
		for _, o := range exp.Optional {
			if has(names(o.Name, o.Aliases), me.Name, me.Aliases) {
				optional = true
			}
		}
		if !optional {
			r.HallucEntities++
		}
	}
	if len(m.Entities) > 0 {
		r.EntityPrecision = float64(matched) / float64(len(m.Entities))
	}
	if len(exp.Entities) > 0 {
		r.EntityRecall = float64(matched) / float64(len(exp.Entities))
	}
	if r.EntityPrecision+r.EntityRecall > 0 {
		r.EntityF1 = 2 * r.EntityPrecision * r.EntityRecall / (r.EntityPrecision + r.EntityRecall)
	}

	// relationships: unordered pairs of expected entities
	pair := func(a, b string) string {
		if a > b {
			a, b = b, a
		}
		return a + "|" + b
	}
	c := func(n string) string {
		if v, ok := canon[norm(n)]; ok {
			return v
		}
		return norm(n)
	}
	got := map[string]bool{}
	for _, rel := range m.Relationships {
		got[pair(c(rel.From), c(rel.To))] = true
	}
	for _, rel := range exp.Relationships {
		r.Relationships.Total++
		if got[pair(norm(rel.From), norm(rel.To))] {
			r.Relationships.Found++
		}
	}

	// roles and screens
	usedRole := map[int]bool{}
	for _, want := range exp.Roles {
		r.Roles.Total++
		for i, mr := range m.Roles {
			if !usedRole[i] && norm(mr.Name) == norm(want) {
				usedRole[i], r.Roles.Found = true, r.Roles.Found+1
				break
			}
		}
	}
	r.HallucRoles = len(m.Roles) - len(usedRole)
	usedScr := map[int]bool{}
	for _, want := range exp.Screens {
		r.Screens.Total++
		for i, ms := range m.Screens {
			if !usedScr[i] && screenMatch(want.Name, ms.Name) {
				usedScr[i], r.Screens.Found = true, r.Screens.Found+1
				break
			}
		}
	}
	r.HallucScreens = len(m.Screens) - len(usedScr)

	// precision denominators and the two permission categories
	modelFields := 0
	for i := range used {
		modelFields += len(m.Entities[i].Fields)
	}
	gotPairs := len(got)
	subj := func(want, g string) bool { return norm(want) == c(g) || norm(want) == norm(g) || screenMatch(want, g) }
	usedPerm := map[int]bool{}
	permTP := 0
	for _, want := range exp.Permissions {
		for i, p := range m.Permissions {
			if !usedPerm[i] && norm(p.Role) == norm(want.Role) && norm(p.Action) == norm(want.Action) && subj(want.Subject, p.Subject) {
				usedPerm[i], permTP = true, permTP+1
				break
			}
		}
	}
	usedRes := map[int]bool{}
	resTP := 0
	for _, want := range exp.Restrictions {
		for i, fr := range m.FieldRestrictions {
			if !usedRes[i] && norm(fr.Role) == norm(want.Role) && subj(want.Entity, fr.Entity) && fieldMatch(want.Field, fr.Field) {
				usedRes[i], resTP = true, resTP+1
				break
			}
		}
	}
	r.Stats["entities"] = Count{matched, len(m.Entities), len(exp.Entities)}
	r.Stats["fields"] = Count{r.Fields.Found, modelFields, r.Fields.Total}
	r.Stats["relationships"] = Count{r.Relationships.Found, gotPairs, r.Relationships.Total}
	r.Stats["roles"] = Count{r.Roles.Found, len(m.Roles), r.Roles.Total}
	r.Stats["screens"] = Count{r.Screens.Found, len(m.Screens), r.Screens.Total}
	// samples with no permission labels must not count their permissions as wrong
	gotPerms, gotRes := len(m.Permissions), len(m.FieldRestrictions)
	if len(exp.Permissions) == 0 {
		gotPerms = 0
	}
	if len(exp.Restrictions) == 0 {
		gotRes = 0
	}
	r.Stats["permissions"] = Count{permTP, gotPerms, len(exp.Permissions)}
	r.Stats["restrictions"] = Count{resTP, gotRes, len(exp.Restrictions)}

	// evidence and assumptions over everything the model produced
	count := func(status string, ev int) {
		r.Items++
		if ev > 0 {
			r.WithEvidence++
		}
		if status == "assumed" {
			r.Assumed++
		}
	}
	for _, x := range m.Modules {
		count(x.Status, len(x.Evidence))
	}
	for _, x := range m.Entities {
		count(x.Status, len(x.Evidence))
	}
	for _, x := range m.Relationships {
		count(x.Status, len(x.Evidence))
	}
	for _, x := range m.Roles {
		count(x.Status, len(x.Evidence))
	}
	for _, x := range m.Screens {
		count(x.Status, len(x.Evidence))
	}
	return r
}

// Total pools every sample's counts (micro average).
func Total(results []Result) Result {
	t := Result{Stats: map[string]Count{}}
	for _, r := range results {
		for k, c := range r.Stats {
			p := t.Stats[k]
			t.Stats[k] = Count{p.TP + c.TP, p.Got + c.Got, p.Want + c.Want}
		}
		t.WithEvidence, t.Items, t.Assumed, t.QuoteFails = t.WithEvidence+r.WithEvidence, t.Items+r.Items, t.Assumed+r.Assumed, t.QuoteFails+r.QuoteFails
		t.HallucEntities, t.HallucRoles, t.HallucScreens = t.HallucEntities+r.HallucEntities, t.HallucRoles+r.HallucRoles, t.HallucScreens+r.HallucScreens
		t.Entities += r.Entities
		t.TokensIn, t.TokensOut = t.TokensIn+r.TokensIn, t.TokensOut+r.TokensOut
	}
	return t
}

// Spread is the mean and the min to max range of one metric over the repeated runs.
type Spread struct{ Mean, Min, Max float64 }

func spread(v []float64) Spread {
	s := Spread{Min: math.Inf(1), Max: math.Inf(-1)}
	for _, x := range v {
		s.Mean += x / float64(len(v))
		s.Min, s.Max = math.Min(s.Min, x), math.Max(s.Max, x)
	}
	return s
}

func (s Spread) String() string { return fmt.Sprintf("%.2f (%.2f-%.2f)", s.Mean, s.Min, s.Max) }

// per applies f to the pooled totals of every run and summarizes the values.
func per(runs [][]Result, f func(Result) float64) Spread {
	v := make([]float64, len(runs))
	for i, r := range runs {
		v[i] = f(Total(r))
	}
	return spread(v)
}

// F1s returns each category's mean F1 over the runs, for baseline.json and the regression check.
func F1s(runs [][]Result) map[string]float64 {
	out := map[string]float64{}
	for _, k := range Categories {
		out[k] = math.Round(per(runs, func(t Result) float64 { return t.Stats[k].F1() }).Mean*1000) / 1000
	}
	return out
}

// Regressions lists categories whose mean total F1 fell below the baseline by more than the allowed drop:
// the larger of floor (0.05) and the min to max range seen over the runs, because one run of a stochastic
// model moves by about that much anyway.
func Regressions(base map[string]float64, runs [][]Result, floor float64) []string {
	var bad []string
	for _, k := range Categories {
		b, ok := base[k]
		if !ok {
			continue
		}
		s := per(runs, func(t Result) float64 { return t.Stats[k].F1() })
		if allowed := math.Max(floor, s.Max-s.Min); b-s.Mean > allowed+1e-9 {
			bad = append(bad, fmt.Sprintf("%s mean F1 %.2f (range %.2f-%.2f) vs baseline %.2f, allowed drop %.2f", k, s.Mean, s.Min, s.Max, b, allowed))
		}
	}
	return bad
}

// Markdown renders mean (min-max) precision, recall and F1 over the repeated runs, plus the quality rates, for eval/results.md.
func Markdown(runs [][]Result, model string, when time.Time) string {
	var b strings.Builder
	n := len(runs)
	fmt.Fprintf(&b, "# Evaluation results\n\nModel: `%s` · run on %s · %d sample(s) · %d run(s) each, fresh model calls (LLM cache bypassed)\n\n", model, when.UTC().Format("2006-01-02 15:04 UTC"), len(runs[0]), n)
	b.WriteString("Every cell is the mean over the runs with the min to max range in brackets. Scores compare the extracted model with the hand-labeled `sample/*.expected.json` files. Matching: entities by normalized name or alias; fields by key field name (one may extend the other); relationships as unordered entity pairs; roles by name; screens by name or containment; permissions by role, action and subject; restrictions by role, entity and field. Field precision counts every field of a matched entity but only key fields are labeled, so it is a lower bound. Totals pool the counts of all samples within a run.\n\n")
	b.WriteString("| Total | " + strings.Join(Categories, " | ") + " |\n|---|" + strings.Repeat("---|", len(Categories)) + "\n")
	for _, m := range []struct {
		name string
		f    func(Count) float64
	}{{"Precision", Count.P}, {"Recall", Count.R}, {"F1", Count.F1}} {
		b.WriteString("| " + m.name + " |")
		for _, k := range Categories {
			fmt.Fprintf(&b, " %s |", per(runs, func(t Result) float64 { return m.f(t.Stats[k]) }))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nF1 per sample:\n\n| Sample | " + strings.Join(Categories, " | ") + " |\n|---|" + strings.Repeat("---|", len(Categories)) + "\n")
	for i, r0 := range runs[0] {
		fmt.Fprintf(&b, "| %s |", r0.Sample)
		for _, k := range Categories {
			v := make([]float64, n)
			for j := range runs {
				v[j] = runs[j][i].Stats[k].F1()
			}
			fmt.Fprintf(&b, " %s |", spread(v))
		}
		b.WriteString("\n")
	}
	rate := func(f func(Result) (a, b int)) Spread {
		return per(runs, func(t Result) float64 { x, y := f(t); return div(x, y) * 100 })
	}
	inv := rate(func(t Result) (int, int) {
		return t.HallucEntities + t.HallucRoles + t.HallucScreens, t.Stats["entities"].Got + t.Stats["roles"].Got + t.Stats["screens"].Got
	})
	qf := rate(func(t Result) (int, int) { return t.QuoteFails, t.Items })
	as := rate(func(t Result) (int, int) { return t.Assumed, t.Items })
	tin := per(runs, func(t Result) float64 { return float64(t.TokensIn) })
	tout := per(runs, func(t Result) float64 { return float64(t.TokensOut) })
	f0 := func(s Spread) string { return fmt.Sprintf("%.0f (%.0f-%.0f)", s.Mean, s.Min, s.Max) }
	b.WriteString("\n| Total | Invented items % | Quote failures % | Assumed % | Tokens in | Tokens out |\n|---|---|---|---|---|---|\n")
	fmt.Fprintf(&b, "| mean (min-max) | %s | %s | %s | %s | %s |\n", f0(inv), f0(qf), f0(as), f0(tin), f0(tout))
	b.WriteString("\nInvented = produced entities, roles and screens that match no label or optional entity. Quote failures = items whose quote could not be verified against the document (downgraded or dropped), over all items. Assumed = items marked assumed, over all items.\n")
	for i, r := range runs[0] {
		missed := map[string]bool{}
		for _, run := range runs {
			for _, m := range run[i].Missing {
				missed[m] = true
			}
		}
		if len(missed) > 0 {
			var l []string
			for m := range missed {
				l = append(l, m)
			}
			sort.Strings(l)
			fmt.Fprintf(&b, "\n**%s** missed entities in at least one run: %s\n", r.Sample, strings.Join(l, ", "))
		}
	}
	return b.String()
}
