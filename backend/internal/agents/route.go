package agents

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Auto is the agent name that asks the router to choose.
const Auto = "auto"

var words = regexp.MustCompile(`[a-z0-9]+`)

// keywords per agent, singular form (plurals are folded before matching).
var keywords = map[string][]string{
	"frontend":     {"screen", "layout", "form", "page", "ui", "button", "widget", "preview", "dashboard"},
	"backend":      {"count", "many", "entity", "table", "endpoint", "field", "api", "database", "schema", "column", "sql"},
	"architecture": {"module", "diagram", "architecture", "component", "structure", "fit"},
	"security":     {"risk", "permission", "secure", "security", "approve", "approval", "restriction", "hidden", "vulnerability"},
}

// byLens is where a tie goes: the lens of the current selection, then the kind of the selected object.
var byLens = map[string]string{"data": "backend", "screen": "frontend", "access": "security", "risks": "security", "evidence": "architecture"}
var byItem = map[string]string{"entity": "backend", "screen": "frontend", "role": "security", "module": "architecture"}

// Route picks the agent for a question without calling a model. Most keyword hits wins. A tie
// (or no hits) goes to the lens of the current selection, then to the selected item's type, if
// that agent is one of the tied; otherwise the first tied agent alphabetically, so it is stable. No hits at all: backend.
func Route(question, lens, item string) string {
	hits := map[string]int{}
	for _, w := range words.FindAllString(strings.ToLower(question), -1) {
		if strings.HasSuffix(w, "ies") {
			w = w[:len(w)-3] + "y"
		} else if strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = w[:len(w)-1]
		}
		for a, ks := range keywords {
			if slices.Contains(ks, w) {
				hits[a]++
			}
		}
	}
	top := 0
	for _, n := range hits {
		top = max(top, n)
	}
	var tied []string
	for _, a := range slices.Sorted(maps.Keys(keywords)) {
		if hits[a] == top {
			tied = append(tied, a)
		}
	}
	if len(tied) == 1 {
		return tied[0]
	}
	for _, a := range []string{byLens[lens], byItem[strings.SplitN(item, ":", 2)[0]]} {
		if slices.Contains(tied, a) {
			return a
		}
	}
	if top == 0 {
		return "backend"
	}
	return tied[0]
}
