package gen

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"regexp"
	"strings"
)

// PrototypeNote labels everything below: it is derived from the model, not from running software.
const PrototypeNote = "Derived from the document, not real behavior"

type Machine struct {
	Entity      string       `json:"entity"`
	Field       string       `json:"field"`
	States      []string     `json:"states"`
	Transitions []Transition `json:"transitions"` // stated ones from the documents, or assumed forward order
}

// FlowLink says an action on a screen leads to another screen. Basis is "name": no flows are declared in the model.
type FlowLink struct {
	Screen string `json:"screen"`
	Action string `json:"action"`
	Target string `json:"target"`
	Basis  string `json:"basis"`
}

// Verdict is whether one role may take a step, and why not.
type Verdict struct {
	Allowed  bool      `json:"allowed"`
	Reason   string    `json:"reason,omitempty"`
	Evidence *Evidence `json:"evidence,omitempty"` // the source quote behind the reason
}

type Step struct {
	Action  string             `json:"action"`
	Entity  string             `json:"entity"`
	Screen  string             `json:"screen"`
	From    string             `json:"from"`
	To      string             `json:"to"`
	Role    string             `json:"role"` // who does it in the scenario
	Assumed bool               `json:"assumed"`
	Roles   map[string]Verdict `json:"roles"` // every role's verdict for this step
}

type Scenario struct {
	Name   string `json:"name"`
	Entity string `json:"entity"`
	Steps  []Step `json:"steps"`
}

type Prototype struct {
	Note      string                         `json:"note"`
	Machines  []Machine                      `json:"machines"`
	Links     []FlowLink                     `json:"links"`
	Samples   map[string]map[string]string   `json:"samples"` // entity -> field -> value
	Hidden    map[string]map[string][]string `json:"hidden"`  // entity -> role -> fields that role must not see
	Scenarios []Scenario                     `json:"scenarios"`
	Markdown  string                         `json:"markdown"` // the scenarios as test cases
}

var stateName = regexp.MustCompile(`(?i)status|state`)
var endState = regexp.MustCompile(`(?i)reject|cancel|closed|declin|void`)

// BuildPrototype derives the whole prototype from a model. It is deterministic: the same model gives the same bytes.
func BuildPrototype(m Model) Prototype {
	p := Prototype{Note: PrototypeNote, Machines: Machines(m), Samples: map[string]map[string]string{}, Hidden: map[string]map[string][]string{}}
	for _, e := range m.Entities {
		p.Samples[e.Name] = Sample(e)
	}
	for _, r := range m.FieldRestrictions {
		if r.Restriction != "hidden" {
			continue
		}
		if p.Hidden[r.Entity] == nil {
			p.Hidden[r.Entity] = map[string][]string{}
		}
		p.Hidden[r.Entity][r.Role] = append(p.Hidden[r.Entity][r.Role], r.Field)
	}
	p.Links = FlowLinks(m, p.Machines)
	for _, mc := range p.Machines {
		if sc, ok := scenario(m, mc); ok {
			p.Scenarios = append(p.Scenarios, sc)
		}
	}
	p.Markdown = scenarioMarkdown(p.Scenarios)
	return p
}

// Machines builds one state machine per enum status field. Stated transitions are used as they are;
// a field with none gets its values in declared order, marked assumed.
func Machines(m Model) []Machine {
	out := []Machine{}
	for _, e := range m.Entities {
		for _, f := range e.Fields {
			if len(f.EnumValues) < 2 || !stateName.MatchString(f.Name) {
				continue
			}
			mc := Machine{Entity: e.Name, Field: f.Name, States: f.EnumValues}
			for _, t := range m.Transitions {
				if t.Entity == e.Name && t.Field == f.Name {
					mc.Transitions = append(mc.Transitions, t)
				}
			}
			// shortcut: two values (Active/Blocked) are a flag, not a flow; only 3+ values get an assumed order
			if len(mc.Transitions) == 0 && len(f.EnumValues) >= 3 {
				for i := 0; i+1 < len(f.EnumValues); i++ {
					a, b := f.EnumValues[i], f.EnumValues[i+1]
					mc.Transitions = append(mc.Transitions, Transition{Entity: e.Name, Field: f.Name, From: a, To: b, Action: "Move to " + b,
						Status: "assumed", AssumptionReason: "no transition is stated; assumed forward order"})
				}
			}
			if len(mc.Transitions) > 0 {
				out = append(out, mc)
			}
		}
	}
	return out
}

var wordRe = regexp.MustCompile(`[A-Z]?[a-z]+|[0-9]+`)

// stems splits "Submit for Approval" or "PurchaseOrderForm" into lower-case five-letter prefixes (so "approve" meets "approval").
func stems(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRe.FindAllString(s, -1) {
		if w = strings.ToLower(w); len(w) > 3 && w != "form" && w != "list" && w != "with" && w != "from" {
			if len(w) > 5 {
				w = w[:5]
			}
			out[w] = true
		}
	}
	return out
}

// FlowLinks links each action of an entity's screens (the actions of its state machine) to the screen whose
// name shares the most words with the action or its target state. No match, or a tie, means no link.
func FlowLinks(m Model, ms []Machine) []FlowLink {
	out := []FlowLink{}
	for _, mc := range ms {
		for _, s := range m.Screens {
			if s.Entity != mc.Entity {
				continue
			}
			seen := map[string]bool{}
			for _, t := range mc.Transitions {
				if seen[t.Action] {
					continue
				}
				seen[t.Action] = true
				want := stems(t.Action + " " + t.To)
				best, tie, n := "", false, 0
				for _, o := range m.Screens {
					if o.Name == s.Name {
						continue
					}
					c := 0
					for w := range stems(o.Name) {
						if want[w] {
							c++
						}
					}
					if c > n {
						best, tie, n = o.Name, false, c
					} else if c == n && c > 0 {
						tie = true
					}
				}
				if n > 0 && !tie {
					out = append(out, FlowLink{Screen: s.Name, Action: t.Action, Target: best, Basis: "name"})
				}
			}
		}
	}
	return out
}

// Sample makes one record of fake data from the field types. The seed is the entity and field name, so it never changes.
func Sample(e Entity) map[string]string {
	out := map[string]string{}
	for _, f := range e.Fields {
		h := fnv.New64a()
		_, _ = h.Write([]byte(e.Name + "." + f.Name))
		r := rand.New(rand.NewSource(int64(h.Sum64()))) //nolint:gosec // not security: sample data
		t := strings.ToLower(f.Type + " " + f.Name)
		switch {
		case len(f.EnumValues) > 0:
			out[f.Name] = f.EnumValues[0]
		case strings.Contains(t, "bool"):
			out[f.Name] = []string{"yes", "no"}[r.Intn(2)]
		case strings.Contains(t, "date"):
			out[f.Name] = fmt.Sprintf("2026-%02d-%02d", 1+r.Intn(12), 1+r.Intn(28))
		case strings.Contains(t, "email"):
			out[f.Name] = fmt.Sprintf("user%d@example.com", 100+r.Intn(900))
		case strings.Contains(t, "decimal") || strings.Contains(t, "money") || strings.Contains(t, "amount") || strings.Contains(t, "price") || strings.Contains(t, "total"):
			out[f.Name] = fmt.Sprintf("%d.%02d", 10+r.Intn(990), r.Intn(100))
		case strings.Contains(t, "int") || strings.Contains(t, "number") || strings.Contains(t, "qty") || strings.Contains(t, "quantity"):
			out[f.Name] = fmt.Sprint(1 + r.Intn(99))
		default:
			out[f.Name] = fmt.Sprintf("%s %d", e.Name, 1000+r.Intn(9000))
		}
	}
	return out
}

// holders lists the roles allowed an action on an entity (admins always), sorted.
func holders(m Model, entity, action string) []string {
	set := map[string]bool{}
	for _, p := range m.Permissions {
		if p.SubjectType == "entity" && p.Subject == entity && p.Action == action {
			set[p.Role] = true
		}
	}
	for _, r := range m.Roles {
		if IsAdmin(r) {
			set[r.Name] = true
		}
	}
	return sortedKeys(set)
}

var approveWord = regexp.MustCompile(`(?i)approv|reject|declin`)

// needs is the permission a step requires: approve for approvals and rejections, create for the first step, else edit.
func needs(action string, first bool) string {
	switch {
	case approveWord.MatchString(action):
		return "approve"
	case first:
		return "create"
	}
	return "edit"
}

func verdicts(m Model, entity, action string, t *Transition) map[string]Verdict {
	out := map[string]Verdict{}
	ok := map[string]bool{}
	var quote *Evidence
	for _, r := range holders(m, entity, action) {
		ok[r] = true
	}
	for _, p := range m.Permissions {
		if quote == nil && p.SubjectType == "entity" && p.Subject == entity && p.Action == action && len(p.Evidence) > 0 {
			e := p.Evidence[0]
			quote = &e
		}
	}
	if quote == nil && t != nil && len(t.Evidence) > 0 {
		e := t.Evidence[0]
		quote = &e
	}
	who := strings.Join(sortedKeys(ok), " and ")
	for _, r := range m.Roles {
		if ok[r.Name] {
			out[r.Name] = Verdict{Allowed: true}
			continue
		}
		reason := fmt.Sprintf("%s cannot %s %s: no document gives this role that permission.", r.Name, action, entity)
		if who != "" {
			reason = fmt.Sprintf("%s cannot %s %s; only %s can.", r.Name, action, entity, who)
		}
		out[r.Name] = Verdict{Reason: reason, Evidence: quote}
	}
	return out
}

// scenario follows the machine from its first state to the end of its main path: it never leaves the
// path through a final state like Rejected, and never visits a state twice.
func scenario(m Model, mc Machine) (Scenario, bool) {
	into := map[string]bool{}
	for _, t := range mc.Transitions {
		into[t.To] = true
	}
	start := mc.States[0]
	for _, s := range mc.States {
		if !into[s] {
			start = s
			break
		}
	}
	sc := Scenario{Entity: mc.Entity}
	screen := ""
	for _, s := range m.Screens {
		if s.Entity == mc.Entity && (screen == "" || s.Kind == "form") {
			screen = s.Name
		}
	}
	admins := map[string]bool{}
	for _, r := range m.Roles {
		admins[r.Name] = IsAdmin(r)
	}
	actor := func(role string, action string) string {
		hs := holders(m, mc.Entity, action)
		for _, h := range hs {
			if h == role {
				return role
			}
		}
		for _, h := range hs { // a role named by a document beats an admin, who can do everything
			if !admins[h] {
				return h
			}
		}
		if len(hs) > 0 {
			return hs[0]
		}
		return role
	}
	create := Step{Action: "Create", Entity: mc.Entity, Screen: screen, To: start, Role: actor("", "create"), Roles: verdicts(m, mc.Entity, "create", nil)}
	if len(holders(m, mc.Entity, "create")) == 0 {
		return sc, false // nobody may create it: no scenario can start
	}
	sc.Steps = append(sc.Steps, create)
	at, seen := start, map[string]bool{start: true}
	for {
		var next *Transition
		for i, t := range mc.Transitions {
			if t.From == at && !seen[t.To] && !endState.MatchString(t.To) && (next == nil || indexOf(mc.States, t.To) < indexOf(mc.States, next.To)) {
				next = &mc.Transitions[i]
			}
		}
		if next == nil {
			break
		}
		need := needs(next.Action, false)
		sc.Steps = append(sc.Steps, Step{Action: next.Action, Entity: mc.Entity, Screen: screen, From: next.From, To: next.To, Role: actor(next.Role, need),
			Assumed: next.Status == "assumed", Roles: verdicts(m, mc.Entity, need, next)})
		seen[next.To], at = true, next.To
	}
	if len(sc.Steps) < 2 {
		return sc, false
	}
	var parts []string
	for i, s := range sc.Steps {
		if i == 0 || s.Role != sc.Steps[i-1].Role {
			parts = append(parts, s.Role+": "+s.Action)
		} else {
			parts[len(parts)-1] += ", " + s.Action
		}
	}
	sc.Name = mc.Entity + " - " + strings.Join(parts, "; then ")
	return sc, true
}

func indexOf(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return len(xs)
}

// scenarioMarkdown writes the scenarios as test cases, with the blocked case for the first role that may not take each step.
func scenarioMarkdown(scs []Scenario) string {
	var b strings.Builder
	b.WriteString("# Test cases\n\n_" + PrototypeNote + "._\n")
	for i, sc := range scs {
		fmt.Fprintf(&b, "\n## TC-%02d %s\n\n", i+1, sc.Name)
		for j, s := range sc.Steps {
			switch {
			case s.From == "":
				fmt.Fprintf(&b, "%d. As %s, create a %s. Expected: it exists in state %q.\n", j+1, s.Role, s.Entity, s.To)
			default:
				fmt.Fprintf(&b, "%d. As %s, %s the %s. Expected: state changes from %q to %q.%s\n", j+1, s.Role, s.Action, s.Entity, s.From, s.To, map[bool]string{true: " (assumed order)", false: ""}[s.Assumed])
			}
		}
		for j, s := range sc.Steps {
			blocked := sortedKeys(blockedRoles(s))
			if len(blocked) == 0 {
				continue
			}
			v := s.Roles[blocked[0]]
			fmt.Fprintf(&b, "\n**Negative case %d.%d.** As %s, try to %s the %s. Expected: blocked. %s", i+1, j+1, blocked[0], strings.ToLower(s.Action), s.Entity, v.Reason)
			if v.Evidence != nil {
				fmt.Fprintf(&b, " Source: \"%s\"", v.Evidence.Quote)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func blockedRoles(s Step) map[string]bool {
	out := map[string]bool{}
	for r, v := range s.Roles {
		if !v.Allowed {
			out[r] = true
		}
	}
	return out
}
