package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"blueprint/internal/model"
)

// ErrInvalid marks a request that is well-formed but cannot be applied (the handler answers 400).
var ErrInvalid = errors.New("invalid")

// Selection is a stretch of one chunk, in rune offsets.
type Selection struct {
	ChunkID string `json:"chunk_id"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

// ManualItem is "add this item" or "attach this quote to that item", made from a selection in a document.
// Names follow Override: field "Entity.field", permission "Role|subject_type|Subject|action", field_restriction "Role|Entity.field".
type ManualItem struct {
	Action      string    `json:"action"` // add | attach
	SubjectType string    `json:"subject_type"`
	Name        string    `json:"name"`
	NewValue    string    `json:"new_value"` // entity/role description, field type, or the restriction (hidden|readonly)
	Selection   Selection `json:"selection"`
}

var addTypes = []string{"entity", "role", "field", "permission", "field_restriction"}

func (m ManualItem) Validate() error {
	switch {
	case m.Action != "add" && m.Action != "attach":
		return fmt.Errorf("action must be add or attach")
	case !slices.Contains(overrideTypes, m.SubjectType):
		return fmt.Errorf("unknown subject_type %q", m.SubjectType)
	case m.Action == "add" && !slices.Contains(addTypes, m.SubjectType):
		return fmt.Errorf("only %v can be added", addTypes)
	case strings.TrimSpace(m.Name) == "" || len(m.Name) > 300:
		return fmt.Errorf("name must be 1-300 characters")
	case len(m.NewValue) > 2000:
		return fmt.Errorf("new_value is too long")
	case m.Selection.ChunkID == "" || m.Selection.Start < 0 || m.Selection.End <= m.Selection.Start:
		return fmt.Errorf("selection needs a chunk_id and start < end")
	case m.Action == "add" && m.SubjectType == "field" && !slices.Contains(fieldTypes, orDefault(m.NewValue, "string")):
		return fmt.Errorf("field type must be one of %v", fieldTypes)
	case m.Action == "add" && m.SubjectType == "field_restriction" && !slices.Contains([]string{"hidden", "readonly"}, orDefault(m.NewValue, "hidden")):
		return fmt.Errorf("restriction must be hidden or readonly")
	case m.Action == "add" && (m.SubjectType == "permission" || m.SubjectType == "field_restriction" || m.SubjectType == "field") && !validShape(m.SubjectType, m.Name):
		return fmt.Errorf("name does not have the shape for a %s", strings.ReplaceAll(m.SubjectType, "_", " "))
	}
	return nil
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func validShape(t, name string) bool {
	switch t {
	case "field":
		e, f, ok := strings.Cut(name, ".")
		return ok && e != "" && f != ""
	case "permission":
		return len(strings.Split(name, "|")) == 4
	default: // field_restriction: Role|Entity.field
		r, rest, ok := strings.Cut(name, "|")
		return ok && r != "" && validShape("field", rest)
	}
}

// AddManual stores a manual item for the owner's project; the quote is cut from the real chunk text, never taken from the client.
func (s *Store) AddManual(ctx context.Context, owner, projectID string, m ManualItem) error {
	var text string
	err := s.pool.QueryRow(ctx, `select c.text from chunks c join documents d on d.id=c.document_id join projects p on p.id=d.project_id
		where c.id=$1 and p.id=$2 and p.owner_id=$3`, m.Selection.ChunkID, projectID, owner).Scan(&text)
	if err != nil {
		return notFound(err)
	}
	rs := []rune(text)
	if m.Selection.End > len(rs) {
		return fmt.Errorf("selection is outside the chunk: %w", ErrInvalid)
	}
	quote := model.NormalizeWS(string(rs[m.Selection.Start:m.Selection.End]))
	if r := []rune(quote); len(r) > 200 {
		quote = string(r[:200])
	}
	if utf8.RuneCountInString(quote) < 3 {
		return fmt.Errorf("selection is too short to be a quote: %w", ErrInvalid)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("saving manual item: %w", err)
	}
	defer tx.Rollback(ctx)
	var evID string
	if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&evID); err != nil {
		return fmt.Errorf("new evidence id: %w", err)
	}
	ev, _ := json.Marshal([]map[string]any{{"id": evID, "chunk_id": m.Selection.ChunkID, "quote": quote, "start": m.Selection.Start, "end": m.Selection.End}})
	// a second selection for the same item adds a quote; the newest value wins
	if _, err := tx.Exec(ctx, `insert into manual_items (project_id, subject_type, name, action, new_value, evidence, user_id) values ($1,$2,$3,$4,$5,$6,$7)
		on conflict (project_id, subject_type, name, action) do update set new_value=excluded.new_value, evidence=manual_items.evidence || excluded.evidence`,
		projectID, m.SubjectType, m.Name, m.Action, m.NewValue, ev, owner); err != nil {
		return fmt.Errorf("saving manual item: %w", err)
	}
	return tx.Commit(ctx)
}

// DeleteManual removes a manual item (all its quotes).
func (s *Store) DeleteManual(ctx context.Context, owner, projectID, action, subjectType, name string) error {
	tag, err := s.pool.Exec(ctx, `delete from manual_items mi using projects p where p.id=mi.project_id and p.id=$1 and p.owner_id=$2
		and mi.action=$3 and mi.subject_type=$4 and mi.name=$5`, projectID, owner, action, subjectType, name)
	if err != nil {
		return fmt.Errorf("deleting manual item: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type manualRow struct {
	ID, SubjectType, Name, Action, NewValue string
	Evidence                                []map[string]any
}

func (s *Store) manualRows(ctx context.Context, projectID string) ([]manualRow, error) {
	rows, err := s.pool.Query(ctx, `select id::text, subject_type, name, action, new_value, evidence from manual_items where project_id=$1 order by created_at, id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing manual items: %w", err)
	}
	defer rows.Close()
	var out []manualRow
	for rows.Next() {
		var r manualRow
		var ev []byte
		if err := rows.Scan(&r.ID, &r.SubjectType, &r.Name, &r.Action, &r.NewValue, &ev); err != nil {
			return nil, fmt.Errorf("reading manual item: %w", err)
		}
		if err := json.Unmarshal(ev, &r.Evidence); err != nil {
			return nil, fmt.Errorf("decoding manual evidence: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func evidenceList(ev []map[string]any) []any {
	out := make([]any, 0, len(ev))
	for _, e := range ev {
		out = append(out, map[string]any{"id": e["id"], "chunk_id": e["chunk_id"], "quote": e["quote"]})
	}
	return out
}

// applyManual lays manual items over a model document. It runs before ApplyOverrides, so a person can still reject an item they added.
func applyManual(raw json.RawMessage, rows []manualRow) (json.RawMessage, error) {
	if len(rows) == 0 {
		return raw, nil
	}
	var m obj
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decoding model: %w", err)
	}
	for _, r := range rows {
		if t := manualTarget(m, r.SubjectType, r.Name); t != nil {
			t["evidence"] = append(anySlice(t["evidence"]), evidenceList(r.Evidence)...) // attach, or "add" of something that already exists
			continue
		}
		if r.Action == "add" {
			addManual(m, r)
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("encoding model: %w", err)
	}
	return out, nil
}

func anySlice(v any) []any { l, _ := v.([]any); return l }

func manualTarget(m obj, t, name string) obj {
	find := func(key string, match func(obj) bool) obj {
		for _, x := range items(m, key) {
			if match(x) {
				return x
			}
		}
		return nil
	}
	switch t {
	case "module", "role", "entity", "screen":
		return find(plural(t), func(x obj) bool { return str(x, "name") == name })
	case "field":
		ent, f, _ := strings.Cut(name, ".")
		if e := find("entities", func(x obj) bool { return str(x, "name") == ent }); e != nil {
			for _, x := range items(e, "fields") {
				if str(x, "name") == f {
					return x
				}
			}
		}
	case "relationship":
		from, to, _ := strings.Cut(name, ">")
		return find("relationships", func(x obj) bool { return str(x, "from") == from && str(x, "to") == to })
	case "permission":
		return find("permissions", func(p obj) bool {
			return strings.Join([]string{str(p, "role"), str(p, "subject_type"), str(p, "subject"), str(p, "action")}, "|") == name
		})
	case "field_restriction":
		return find("field_restrictions", func(r obj) bool { return str(r, "role")+"|"+str(r, "entity")+"."+str(r, "field") == name })
	}
	return nil
}

func plural(t string) string {
	if t == "entity" {
		return "entities"
	}
	return t + "s"
}

func addManual(m obj, r manualRow) {
	ev := evidenceList(r.Evidence)
	push := func(key string, o obj) { m[key] = append(anySlice(m[key]), o) }
	switch r.SubjectType {
	case "entity":
		push("entities", obj{"id": r.ID, "name": r.Name, "aliases": []any{}, "description": r.NewValue, "module": nil, "status": "stated", "assumption_reason": nil, "fields": []any{}, "evidence": ev})
	case "role":
		push("roles", obj{"id": r.ID, "name": r.Name, "description": r.NewValue, "status": "stated", "assumption_reason": nil, "evidence": ev})
	case "field":
		ent, f, _ := strings.Cut(r.Name, ".")
		for _, e := range items(m, "entities") {
			if str(e, "name") == ent {
				e["fields"] = append(anySlice(e["fields"]), obj{"id": r.ID, "name": f, "type": orDefault(r.NewValue, "string"), "required": false, "enum_values": nil, "status": "stated", "assumption_reason": nil, "evidence": ev})
			}
		}
	case "permission":
		p := strings.Split(r.Name, "|")
		push("permissions", obj{"id": r.ID, "role": p[0], "subject_type": p[1], "subject": p[2], "subject_id": "", "action": p[3], "status": "stated", "assumption_reason": nil, "evidence": ev})
	case "field_restriction":
		role, rest, _ := strings.Cut(r.Name, "|")
		ent, f, _ := strings.Cut(rest, ".")
		push("field_restrictions", obj{"id": r.ID, "role": role, "entity": ent, "field": f, "restriction": orDefault(r.NewValue, "hidden"), "status": "stated", "assumption_reason": nil, "evidence": ev})
	}
}

// DismissGap hides one possible-gap sentence of the owner's project.
func (s *Store) DismissGap(ctx context.Context, owner, projectID string, g Selection) error {
	tag, err := s.pool.Exec(ctx, `insert into dismissed_gaps (project_id, chunk_id, start_offset, end_offset)
		select p.id, c.id, $4, $5 from chunks c join documents d on d.id=c.document_id join projects p on p.id=d.project_id
		where c.id=$3 and p.id=$1 and p.owner_id=$2 on conflict do nothing`, projectID, owner, g.ChunkID, g.Start, g.End)
	if err != nil {
		return fmt.Errorf("dismissing gap: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var n int // already dismissed is fine; a chunk that is not theirs is not
		if err := s.pool.QueryRow(ctx, `select count(*) from chunks c join documents d on d.id=c.document_id join projects p on p.id=d.project_id where c.id=$1 and p.id=$2 and p.owner_id=$3`, g.ChunkID, projectID, owner).Scan(&n); err != nil || n == 0 {
			return ErrNotFound
		}
	}
	return nil
}
