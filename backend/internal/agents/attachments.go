package agents

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"blueprint/internal/tools"
)

// checkAttachments keeps only attachments that exist in this model version (artifact of the right
// kind, or a stat whose kind was counted) and fills in the SQL value of stats. gone counts the dropped ones.
func checkAttachments(ctx context.Context, tb *tools.Toolbox, in []Attachment) (out []Attachment, gone int) {
	out = []Attachment{}
	seen := map[Attachment]bool{}
	for _, a := range in {
		a = Attachment{Kind: a.Kind, Ref: a.Ref}
		if seen[a] {
			continue
		}
		seen[a] = true
		if a.Kind == "stat" {
			if v, ok := lastCount(tb.Counts(), a.Ref); ok {
				a.Value, a.Label = &v.N, statLabel(v)
				out = append(out, a)
				continue
			}
		} else if kinds, ok := attachmentKinds[a.Kind]; ok {
			if ok, err := tb.ArtifactOfKind(ctx, a.Ref, kinds...); err == nil && ok {
				out = append(out, a)
				continue
			}
		}
		gone++
	}
	return out, gone
}

func lastCount(counts []tools.Count, kind string) (tools.Count, bool) {
	for i := len(counts) - 1; i >= 0; i-- {
		if counts[i].Kind == kind {
			return counts[i], true
		}
	}
	return tools.Count{}, false
}

func statLabel(c tools.Count) string {
	s := c.Kind
	if c.N == 1 {
		s = singulars[c.Kind]
	}
	if c.Module != "" {
		s += " in " + c.Module
	}
	return s
}

// bareRe matches a question that only asks for one number, such as "How many entities?".
var bareRe = regexp.MustCompile(`(?i)^\s*(?:how many|number of|count(?: of)?)\s+(?:the\s+|all\s+)?(entit(?:y|ies)|fields?|relationships?|roles?|screens?|modules?|permissions?)(?:\s+(?:are there|do we have|are there in total|in total|in the model|in this model|exist))?\s*[?.!]*\s*$`)

// bareCountKind returns the counted kind of a bare counting question, or "".
func bareCountKind(q string) string {
	m := bareRe.FindStringSubmatch(q)
	if m == nil {
		return ""
	}
	ks := countKinds(q)
	if len(ks) != 1 {
		return ""
	}
	return ks[0]
}

// fastCount answers a bare counting question from SQL with no model call; ok is false if the count failed.
func (r *Runner) fastCount(ctx context.Context, tb *tools.Toolbox, kind string, emit Event) (Outcome, bool) {
	args, _ := json.Marshal(map[string]string{"kind": kind})
	emit("tool_call", map[string]any{"name": "count_items", "args": string(args)})
	res, err := tb.Call(ctx, "count_items", args)
	if err != nil { // the model path reports a failed count in its own way
		emit("tool_result", map[string]any{"name": "count_items", "error": err.Error()})
		return Outcome{}, false
	}
	emit("tool_result", map[string]any{"name": "count_items", "summary": res.Summary})
	c, _ := lastCount(tb.Counts(), kind)
	ans := Answer{AnswerMarkdown: strings.TrimSpace(sentence(c)), Citations: []Citation{}, Assumptions: []string{},
		Attachments: []Attachment{{Kind: "stat", Ref: kind, Label: statLabel(c), Value: &c.N}}}
	return Outcome{Answer: ans}, true
}
