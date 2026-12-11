package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"blueprint/internal/gen"
	"blueprint/internal/llm"
	"blueprint/internal/store"
	"blueprint/internal/tools"
)

const maxChoices = 12

func hasKind(as []Attachment, kind string) bool {
	for _, a := range as {
		if a.Kind == kind {
			return true
		}
	}
	return false
}

func squashName(s string) string {
	return strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.ToLower(s))
}

// acronym of the words in a name: "PurchaseOrderForm" -> "pof".
func acronym(name string) string {
	var b strings.Builder
	prev := ' '
	for _, r := range name {
		if unicode.IsLetter(r) && (!unicode.IsLetter(prev) || unicode.IsUpper(r) && unicode.IsLower(prev)) {
			b.WriteRune(unicode.ToLower(r))
		}
		prev = r
	}
	return b.String()
}

// matchScreens resolves a spoken screen name. exact is set when one screen is clearly meant;
// otherwise cands lists the screens that fit (several = ambiguous, none = unknown).
// Every word of the query must occur in the name or be an initialism of its words ("PO form").
func matchScreens(names []string, q string) (exact string, cands []string) {
	sq := squashName(q)
	for _, n := range names {
		if squashName(n) == sq {
			return n, nil
		}
	}
	var words []string
	for _, w := range strings.Fields(strings.ToLower(strings.NewReplacer("_", " ", "-", " ").Replace(q))) {
		if w != "screen" && w != "page" && w != "the" { // filler: "the master screen"
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return "", nil
	}
	for _, n := range names {
		sn, ac, ok := squashName(n), acronym(n), true
		for _, w := range words {
			if !strings.Contains(sn, w) && !strings.HasPrefix(ac, w) {
				ok = false
			}
		}
		if ok {
			cands = append(cands, n)
		}
	}
	if len(cands) == 1 {
		return cands[0], nil
	}
	return "", cands
}

// uiSpecTool builds get_ui_spec for one agent run. It returns the cached ui_spec of the screen for
// this model version, or generates and stores it. Screen names offered to the user are added to *choices.
func uiSpecTool(st *store.Store, c llm.Client, projectID, runID string, choices *[]string) tools.Tool {
	offer := func(names []string) {
		*choices = append((*choices)[:0], names[:min(len(names), maxChoices)]...)
	}
	return tools.Tool{
		Name:        "get_ui_spec",
		Description: "Get the rendered UI preview of a screen. Pass the screen name as the user said it; it is matched case-insensitively against list_screens. Returns {artifact_id, screen, fields_count}: attach it as {\"kind\":\"ui_spec\",\"ref\":artifact_id}. If several screens fit it returns candidates: ask the user which one. If none fits it returns the list of screens.",
		Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["screen"],"properties":{"screen":{"type":"string","minLength":1,"maxLength":200}}}`),
		Run: func(ctx context.Context, args json.RawMessage) (tools.Result, error) {
			var a struct{ Screen string }
			if err := json.Unmarshal(args, &a); err != nil {
				return tools.Result{}, err
			}
			raw, err := st.ModelJSONRun(ctx, runID)
			if err != nil {
				return tools.Result{}, fmt.Errorf("loading model: %w", err)
			}
			m, err := gen.Decode(raw)
			if err != nil {
				return tools.Result{}, err
			}
			var names []string
			for _, s := range m.Screens {
				names = append(names, s.Name)
			}
			exact, cands := matchScreens(names, a.Screen)
			if exact == "" && len(cands) > 1 {
				offer(cands)
				return reply(map[string]any{"ambiguous": true, "candidates": cands, "note": "ask the user which screen they mean"}, fmt.Sprintf("%d screens match", len(cands))), nil
			}
			if exact == "" {
				offer(names)
				return reply(map[string]any{"error": "no screen matches " + a.Screen, "screens": names}, "no matching screen"), nil
			}
			var screen gen.Screen
			for _, s := range m.Screens {
				if s.Name == exact {
					screen = s
				}
			}
			id, err := cachedOrNewUISpec(ctx, st, c, projectID, runID, m, screen)
			if err != nil {
				return tools.Result{}, err
			}
			return reply(map[string]any{"artifact_id": id, "screen": exact, "fields_count": len(screen.Fields)}, "preview of "+exact), nil
		},
	}
}

func reply(v any, summary string) tools.Result {
	b, _ := json.Marshal(v)
	return tools.Result{Content: string(b), Summary: summary}
}

func cachedOrNewUISpec(ctx context.Context, st *store.Store, c llm.Client, projectID, runID string, m gen.Model, s gen.Screen) (string, error) {
	find := func() (string, error) {
		refs, err := st.ArtifactsInRun(ctx, runID, "ui_spec")
		if err != nil {
			return "", err
		}
		for _, r := range refs {
			if r.Name == s.Name {
				return r.ID, nil
			}
		}
		return "", nil
	}
	if id, err := find(); err != nil || id != "" {
		return id, err
	}
	spec, warnings, by, err := oneUISpec(ctx, m, s, c)
	if err != nil {
		return "", fmt.Errorf("generating preview: %w", err)
	}
	if warnings == nil {
		warnings = []string{}
	}
	if err := st.UpsertArtifact(ctx, projectID, runID, "frontend", "ui_spec", s.Name, content(map[string]any{"spec": spec, "warnings": warnings, "generated_by": by})); err != nil {
		return "", err
	}
	return find()
}
