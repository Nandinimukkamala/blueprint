package tools

import (
	"blueprint/internal/gen"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// row is one decoded model item (entity, screen, ...) as stored in the model JSON.
type row map[string]any

type document struct {
	Entities, Relationships, Roles, Screens, Permissions, Modules []row
}

func (tb *Toolbox) load(ctx context.Context) (*document, error) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if tb.doc != nil {
		return tb.doc, nil
	}
	raw, err := tb.r.ModelJSONRun(ctx, tb.runID)
	if err != nil {
		return nil, fmt.Errorf("loading model: %w", err)
	}
	var d document
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("decoding model: %w", err)
	}
	tb.doc = &d
	return tb.doc, nil
}

func (r row) str(k string) string { s, _ := r[k].(string); return s }

func (r row) pick(keys ...string) row {
	out := row{}
	for _, k := range keys {
		if v, ok := r[k]; ok {
			out[k] = v
		}
	}
	return out
}

func lc(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// listArgs are the paging arguments shared by list tools.
type listArgs struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

func (a listArgs) bounds() (limit, offset int) {
	limit, offset = a.Limit, a.Offset
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	return limit, max(offset, 0)
}

// listResult pages items and trims them to fit maxResultBytes, flagging what was left out.
func listResult(what string, items []row, a listArgs) Result {
	limit, offset := a.bounds()
	total := len(items)
	if offset > total {
		offset = total
	}
	page := items[offset:min(offset+limit, total)]
	truncated := false
	for {
		more := offset+len(page) < total
		b, _ := json.Marshal(map[string]any{"items": page, "total": total, "offset": offset, "more_available": more, "truncated": truncated})
		if len(b) <= maxResultBytes || len(page) <= 1 {
			return Result{Content: string(b), Summary: fmt.Sprintf("%d of %d %s", len(page), total, what), Truncated: truncated || more}
		}
		page, truncated = page[:len(page)/2], true
	}
}

func objectResult(summary string, v row) Result {
	b, _ := json.Marshal(v)
	if len(b) <= maxResultBytes {
		return Result{Content: string(b), Summary: summary}
	}
	// too large: drop evidence, then trim long lists, and say so
	small := row{}
	for k, val := range v {
		if k != "evidence" {
			small[k] = val
		}
	}
	for _, k := range []string{"fields"} {
		for n := 100; n >= 1; n /= 2 {
			if l, ok := small[k].([]any); ok && len(l) > n {
				small[k] = l[:n]
			}
			small["truncated"] = true
			b, _ = json.Marshal(small)
			if len(b) <= maxResultBytes {
				break
			}
		}
	}
	return Result{Content: string(b), Summary: summary + " (truncated)", Truncated: true}
}

func schema(props string, required ...string) json.RawMessage {
	req := "[]"
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		req = string(b)
	}
	return json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,"required":%s,"properties":{%s}}`, req, props))
}

const paging = `"limit":{"type":"integer","minimum":1,"maximum":100},"offset":{"type":"integer","minimum":0}`

func (tb *Toolbox) builtins() []Tool {
	str := func(desc string) string {
		return fmt.Sprintf(`{"type":"string","maxLength":200,"description":%q}`, desc)
	}
	statusEnum := `{"type":"string","enum":["stated","assumed"],"description":"only items with this status"}`
	return []Tool{
		{Name: "list_modules", Description: "List the modules of the project model.", Schema: schema(paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a listArgs
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				items := make([]row, len(d.Modules))
				for i, m := range d.Modules {
					items[i] = m.pick("id", "name", "description", "status")
				}
				return listResult("modules", items, a), nil
			}},
		{Name: "list_entities", Description: "List entities (name, module, status, aliases). Filter by module and/or status.",
			Schema: schema(`"module":` + str("module name") + `,"status":` + statusEnum + `,` + paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct {
					listArgs
					Module, Status string
				}
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				var items []row
				for _, e := range d.Entities {
					if (a.Module == "" || lc(e.str("module")) == lc(a.Module)) && (a.Status == "" || e.str("status") == a.Status) {
						item := e.pick("id", "name", "module", "status", "aliases", "description")
						if f, ok := e["fields"].([]any); ok {
							item["field_count"] = len(f)
						}
						items = append(items, item)
					}
				}
				return listResult("entities", items, a.listArgs), nil
			}},
		{Name: "get_entity", Description: "Get one entity by name or alias, with its fields and evidence ids.",
			Schema: schema(`"name":`+str("entity name or alias"), "name"),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Name string }
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				for _, e := range d.Entities {
					if lc(e.str("name")) == lc(a.Name) || aliasMatch(e, a.Name) {
						return objectResult("entity "+e.str("name"), e), nil
					}
				}
				return Result{}, fmt.Errorf("no entity named %q in this model", a.Name)
			}},
		{Name: "count_entities", Description: "Count entities with a SQL COUNT. Use for any 'how many entities' question. Optional module and status filters.",
			Schema: schema(`"module":` + str("module name") + `,"status":` + statusEnum),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Module, Status string }
				_ = json.Unmarshal(args, &a)
				return tb.count(ctx, "entities", a.Module, a.Status)
			}},
		{Name: "get_folder_tree", Description: "Generate the backend folder structure from the model (deterministic code, not guessed). Optional stack (go or spring_boot, default go) and module filter.",
			Schema: schema(`"stack":{"type":"string","enum":["go","spring_boot"]},"module":` + str("module name")),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Stack, Module string }
				_ = json.Unmarshal(args, &a)
				if a.Stack == "" {
					a.Stack = "go"
				}
				raw, err := tb.r.ModelJSONRun(ctx, tb.runID)
				if err != nil {
					return Result{}, fmt.Errorf("loading model: %w", err)
				}
				m, err := gen.Decode(raw)
				if err != nil {
					return Result{}, err
				}
				if a.Module != "" {
					found := false
					for _, mod := range m.Modules {
						found = found || strings.EqualFold(mod.Name, a.Module)
					}
					if !found {
						return Result{}, fmt.Errorf("no module named %q in this model", a.Module)
					}
				}
				n, err := gen.FolderTree(m, a.Stack, a.Module)
				if err != nil {
					return Result{}, err
				}
				text, truncated := n.Text(), false
				if len(text) > maxResultBytes-200 {
					text, truncated = text[:maxResultBytes-200], true
				}
				b, _ := json.Marshal(map[string]any{"stack": a.Stack, "tree": text, "truncated": truncated})
				return Result{Content: string(b), Summary: "folder tree (" + a.Stack + ")", Truncated: truncated}, nil
			}},
		{Name: "count_items", Description: "Count items of one kind with a SQL COUNT. Use for any 'how many ...' question. The module filter works for entities, fields and screens only.",
			Schema: schema(`"kind":{"type":"string","enum":["entities","fields","modules","relationships","roles","screens","permissions"]},"module":`+str("module name")+`,"status":`+statusEnum, "kind"),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Kind, Module, Status string }
				_ = json.Unmarshal(args, &a)
				return tb.count(ctx, a.Kind, a.Module, a.Status)
			}},
		{Name: "list_relationships", Description: "List relationships. Filter by entity name (either end).",
			Schema: schema(`"entity":` + str("entity name") + `,` + paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct {
					listArgs
					Entity string
				}
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				var items []row
				for _, r := range d.Relationships {
					if a.Entity == "" || lc(r.str("from")) == lc(a.Entity) || lc(r.str("to")) == lc(a.Entity) {
						items = append(items, r.pick("id", "from", "to", "cardinality", "label", "status"))
					}
				}
				return listResult("relationships", items, a.listArgs), nil
			}},
		{Name: "list_roles", Description: "List roles.", Schema: schema(paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a listArgs
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				items := make([]row, len(d.Roles))
				for i, r := range d.Roles {
					items[i] = r.pick("id", "name", "description", "status")
				}
				return listResult("roles", items, a), nil
			}},
		{Name: "list_screens", Description: "List screens (name, kind, entity, module). Filter by module or kind.",
			Schema: schema(`"module":` + str("module name") + `,"kind":{"type":"string","enum":["dashboard","list","form","detail","report","other"]},` + paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct {
					listArgs
					Module, Kind string
				}
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				var items []row
				for _, s := range d.Screens {
					if (a.Module == "" || lc(s.str("module")) == lc(a.Module)) && (a.Kind == "" || s.str("kind") == a.Kind) {
						items = append(items, s.pick("id", "name", "kind", "entity", "module", "status", "description"))
					}
				}
				return listResult("screens", items, a.listArgs), nil
			}},
		{Name: "get_screen", Description: "Get one screen by name, with its fields and evidence ids.",
			Schema: schema(`"name":`+str("screen name"), "name"),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Name string }
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				for _, s := range d.Screens {
					if lc(s.str("name")) == lc(a.Name) {
						return objectResult("screen "+s.str("name"), s), nil
					}
				}
				return Result{}, fmt.Errorf("no screen named %q in this model", a.Name)
			}},
		{Name: "find_ui_preview", Description: "Find the stored UI preview of a screen by name (substring match; empty name lists all). Returns artifact ids; cite one as {\"type\":\"artifact\",\"id\":...} so the user gets a link to the rendered preview. Empty if 'Run all agents' has not generated it yet.",
			Schema: schema(`"name":` + str("screen name or part of it; empty lists all previews")),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Name string }
				_ = json.Unmarshal(args, &a)
				refs, err := tb.r.ArtifactsInRun(ctx, tb.runID, "ui_spec")
				if err != nil {
					return Result{}, err
				}
				var hits []map[string]string
				for _, r := range refs {
					if strings.Contains(squash(r.Name), squash(a.Name)) { // "purchase order" matches PurchaseOrderForm
						hits = append(hits, map[string]string{"artifact_id": r.ID, "screen": r.Name})
					}
				}
				if len(hits) == 0 {
					return Result{Content: `{"previews":[],"note":"no preview has been generated for this screen"}`, Summary: "no preview found"}, nil
				}
				b, _ := json.Marshal(map[string]any{"previews": hits})
				return Result{Content: string(b), Summary: fmt.Sprintf("%d preview(s)", len(hits))}, nil
			}},
		{Name: "find_artifact", Description: "Find a stored artifact of one kind for this model version. Returns artifact ids; use one as the ref of a diagram or table attachment. Empty if 'Run all agents' has not generated it yet.",
			Schema: schema(`"kind":{"type":"string","enum":["er_diagram","module_diagram","entity_catalog","endpoints","module_summary","security_findings"]}`),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ Kind string }
				_ = json.Unmarshal(args, &a)
				kinds := []string{a.Kind}
				if a.Kind == "" { // no kind: look in all of them
					kinds = []string{"er_diagram", "module_diagram", "entity_catalog", "endpoints", "module_summary", "security_findings"}
				}
				hits := []map[string]string{}
				for _, k := range kinds {
					refs, err := tb.r.ArtifactsInRun(ctx, tb.runID, k)
					if err != nil {
						return Result{}, err
					}
					for _, r := range refs {
						hits = append(hits, map[string]string{"artifact_id": r.ID, "kind": k, "name": r.Name})
					}
				}
				if len(hits) == 0 && tb.Generate != nil && a.Kind != "" { // not made yet: make it now
					if err := tb.Generate(ctx, a.Kind); err != nil {
						return Result{Content: `{"artifacts":[],"note":"could not be generated: ` + trim(strings.ReplaceAll(err.Error(), `"`, "'"), 200) + `"}`, Summary: "none found, generation failed"}, nil
					}
					refs, err := tb.r.ArtifactsInRun(ctx, tb.runID, a.Kind)
					if err != nil {
						return Result{}, err
					}
					for _, r := range refs {
						hits = append(hits, map[string]string{"artifact_id": r.ID, "kind": a.Kind, "name": r.Name})
					}
				}
				if len(hits) == 0 {
					return Result{Content: `{"artifacts":[],"note":"not generated yet"}`, Summary: "none found"}, nil
				}
				b, _ := json.Marshal(map[string]any{"artifacts": hits})
				return Result{Content: string(b), Summary: fmt.Sprintf("%d artifact(s)", len(hits))}, nil
			}},
		{Name: "list_permissions", Description: "List permissions (role, action, subject). Filter by role, subject name or action.",
			Schema: schema(`"role":` + str("role name") + `,"subject":` + str("entity or screen name") +
				`,"action":{"type":"string","enum":["view","create","edit","delete","approve"]},` + paging),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct {
					listArgs
					Role, Subject, Action string
				}
				_ = json.Unmarshal(args, &a)
				d, err := tb.load(ctx)
				if err != nil {
					return Result{}, err
				}
				var items []row
				for _, p := range d.Permissions {
					if (a.Role == "" || lc(p.str("role")) == lc(a.Role)) && (a.Subject == "" || lc(p.str("subject")) == lc(a.Subject)) &&
						(a.Action == "" || p.str("action") == a.Action) {
						items = append(items, p.pick("id", "role", "action", "subject_type", "subject", "status"))
					}
				}
				return listResult("permissions", items, a.listArgs), nil
			}},
		{Name: "search_docs", Description: "Full-text search over the uploaded documents. Returns chunk ids and short snippets.",
			Schema: schema(`"query":{"type":"string","minLength":1,"maxLength":200},"limit":{"type":"integer","minimum":1,"maximum":10}`, "query"),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct {
					Query string
					Limit int
				}
				_ = json.Unmarshal(args, &a)
				if a.Limit == 0 {
					a.Limit = 5
				}
				hits, err := tb.r.SearchChunks(ctx, tb.projectID, a.Query, a.Limit)
				if err != nil {
					return Result{}, err
				}
				out := map[string]any{}
				if words := searchWords(a.Query); len(hits) == 0 && len(words) > 1 { // all words must match; retry with any of them
					if hits, err = tb.r.SearchChunks(ctx, tb.projectID, strings.Join(words, " or "), a.Limit); err != nil {
						return Result{}, err
					}
					out["matched"] = "any of the words"
				}
				for i := range hits {
					hits[i].Snippet = trim(hits[i].Snippet, 400)
				}
				out["items"], out["total"] = hits, len(hits)
				summary := fmt.Sprintf("%d document passages", len(hits))
				if len(hits) == 0 {
					out["note"] = "0 matches (also tried any of the words). The documents may not cover this topic: report it as a possible documentation gap instead of searching again."
					summary += " (possible documentation gap)"
				}
				b, _ := json.Marshal(out)
				return Result{Content: string(b), Summary: summary}, nil
			}},
		{Name: "get_evidence", Description: "Get an evidence item (quote and source document) by the evidence id shown on model items.",
			Schema: schema(`"id":{"type":"string","maxLength":64}`, "id"),
			Run: func(ctx context.Context, args json.RawMessage) (Result, error) {
				var a struct{ ID string }
				_ = json.Unmarshal(args, &a)
				e, err := tb.r.EvidenceInRun(ctx, tb.runID, a.ID)
				if err != nil {
					return Result{}, fmt.Errorf("no evidence with id %q in this model", a.ID)
				}
				b, _ := json.Marshal(e)
				return Result{Content: string(b), Summary: "evidence from " + e.Document}, nil
			}},
	}
}

func aliasMatch(e row, name string) bool {
	al, _ := e["aliases"].([]any)
	for _, a := range al {
		if s, _ := a.(string); lc(s) == lc(name) {
			return true
		}
	}
	return false
}

func trim(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (tb *Toolbox) count(ctx context.Context, kind, module, status string) (Result, error) {
	n, ok, err := tb.r.CountItems(ctx, tb.runID, kind, module, status)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, fmt.Errorf("cannot count %s with module %q", kind, module)
	}
	tb.recordCount(Count{Kind: kind, Module: module, Status: status, N: n})
	b, _ := json.Marshal(map[string]any{"kind": kind, "module": module, "status": status, "count": n, "source": "SQL COUNT"})
	return Result{Content: string(b), Summary: fmt.Sprintf("%d %s", n, kind)}, nil
}

// squash lowercases and drops spaces, underscores and hyphens.
func squash(s string) string {
	return strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.ToLower(s))
}

var stopWords = map[string]bool{"the": true, "and": true, "for": true, "are": true, "with": true, "that": true, "this": true, "what": true, "how": true, "does": true, "any": true, "our": true}

// searchWords keeps the words worth searching for (more than two letters, not a filler word).
func searchWords(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 2 && !stopWords[w] && w != "or" {
			out = append(out, w)
		}
	}
	return out
}
