package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Override is one person's decision about one item of the model.
type Override struct {
	SubjectType string `json:"subject_type"`
	Name        string `json:"name"` // entity "Vendor", field "Vendor.email", relationship "From>To", permission "Role|screen|Subject|action", field_restriction "Role|Entity.field"
	Action      string `json:"action"`
	NewValue    string `json:"new_value"`
}

var (
	overrideTypes   = []string{"module", "entity", "field", "relationship", "role", "screen", "permission", "field_restriction"}
	overrideActions = []string{"confirm", "edit", "reject"}
	fieldTypes      = []string{"string", "int", "decimal", "bool", "date", "datetime", "enum", "reference"}
	cardinalities   = []string{"one_to_one", "one_to_many", "many_to_many"}
)

// Validate checks an override from a request body. What "edit" changes depends on the type:
// field = its type, relationship = its cardinality, anything else = its description.
func (o Override) Validate() error {
	switch {
	case !slices.Contains(overrideTypes, o.SubjectType):
		return fmt.Errorf("unknown subject_type %q", o.SubjectType)
	case !slices.Contains(overrideActions, o.Action):
		return fmt.Errorf("unknown action %q", o.Action)
	case strings.TrimSpace(o.Name) == "" || len(o.Name) > 300:
		return fmt.Errorf("name must be 1-300 characters")
	case len(o.NewValue) > 2000:
		return fmt.Errorf("new_value is too long")
	case o.Action == "edit" && strings.TrimSpace(o.NewValue) == "":
		return fmt.Errorf("edit needs a new_value")
	case o.Action == "edit" && o.SubjectType == "field" && !slices.Contains(fieldTypes, o.NewValue):
		return fmt.Errorf("field type must be one of %v", fieldTypes)
	case o.Action == "edit" && o.SubjectType == "relationship" && !slices.Contains(cardinalities, o.NewValue):
		return fmt.Errorf("cardinality must be one of %v", cardinalities)
	case o.Action == "edit" && (o.SubjectType == "permission" || o.SubjectType == "field_restriction"):
		return fmt.Errorf("a %s can only be confirmed or rejected", strings.ReplaceAll(o.SubjectType, "_", " "))
	}
	return nil
}

// decision is a decision or its absence (Action nil).
type decision struct {
	Action   *string
	NewValue string
}

// HistoryEntry is one change of a decision. Prev/Action nil mean "no decision".
type HistoryEntry struct {
	ID          int64     `json:"id"`
	SubjectType string    `json:"subject_type"`
	Name        string    `json:"name"`
	PrevAction  *string   `json:"prev_action"`
	PrevValue   string    `json:"prev_value"`
	Action      *string   `json:"action"`
	NewValue    string    `json:"new_value"`
	Undone      bool      `json:"undone"`
	CreatedAt   time.Time `json:"created_at"`
}

var ErrNothingToUndo = errors.New("nothing to undo")

// change moves one item from its current decision to next (nil = clear) and records the step, all in one transaction.
func (s *Store) change(ctx context.Context, owner, projectID, subjectType, name string, next *Override) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("saving override: %w", err)
	}
	defer tx.Rollback(ctx)
	var uid string
	if err := tx.QueryRow(ctx, `select owner_id::text from projects where id=$1 and owner_id=$2`, projectID, owner).Scan(&uid); err != nil {
		return notFound(err)
	}
	var prev decision
	err = tx.QueryRow(ctx, `select action, new_value from model_overrides where project_id=$1 and subject_type=$2 and name=$3`, projectID, subjectType, name).Scan(&prev.Action, &prev.NewValue)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("reading override: %w", err)
	}
	var act *string
	var val string
	if next == nil {
		if prev.Action == nil {
			return nil // nothing to clear, nothing to record
		}
		_, err = tx.Exec(ctx, `delete from model_overrides where project_id=$1 and subject_type=$2 and name=$3`, projectID, subjectType, name)
	} else {
		act, val = &next.Action, next.NewValue
		_, err = tx.Exec(ctx, `insert into model_overrides (project_id, subject_type, name, action, new_value, user_id) values ($1,$2,$3,$4,$5,$6)
			on conflict (project_id, subject_type, name) do update set action=excluded.action, new_value=excluded.new_value, user_id=excluded.user_id, created_at=now()`,
			projectID, subjectType, name, next.Action, next.NewValue, uid)
	}
	if err != nil {
		return fmt.Errorf("saving override: %w", err)
	}
	if _, err := tx.Exec(ctx, `insert into override_history (project_id, user_id, subject_type, name, prev_action, prev_value, action, new_value) values ($1,$2,$3,$4,$5,$6,$7,$8)`,
		projectID, uid, subjectType, name, prev.Action, prev.NewValue, act, val); err != nil {
		return fmt.Errorf("recording history: %w", err)
	}
	return tx.Commit(ctx)
}

// SetOverride saves (or replaces) the owner's decision for one item.
func (s *Store) SetOverride(ctx context.Context, owner, projectID string, o Override) error {
	return s.change(ctx, owner, projectID, o.SubjectType, o.Name, &o)
}

// ClearOverride removes a decision, so the item shows as the analysis found it again.
func (s *Store) ClearOverride(ctx context.Context, owner, projectID, subjectType, name string) error {
	return s.change(ctx, owner, projectID, subjectType, name, nil)
}

// UndoOverride reverts the newest change that is not yet undone and marks it undone.
func (s *Store) UndoOverride(ctx context.Context, owner, projectID string) (HistoryEntry, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("undoing: %w", err)
	}
	defer tx.Rollback(ctx)
	var h HistoryEntry
	err = tx.QueryRow(ctx, `select h.id, h.subject_type, h.name, h.prev_action, h.prev_value, h.action, h.new_value, h.created_at
		from override_history h join projects p on p.id=h.project_id
		where h.project_id=$1 and p.owner_id=$2 and not h.undone order by h.id desc limit 1 for update of h`, projectID, owner).
		Scan(&h.ID, &h.SubjectType, &h.Name, &h.PrevAction, &h.PrevValue, &h.Action, &h.NewValue, &h.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, ErrNothingToUndo
	}
	if err != nil {
		return h, fmt.Errorf("undoing: %w", err)
	}
	if h.PrevAction == nil {
		_, err = tx.Exec(ctx, `delete from model_overrides where project_id=$1 and subject_type=$2 and name=$3`, projectID, h.SubjectType, h.Name)
	} else {
		_, err = tx.Exec(ctx, `insert into model_overrides (project_id, subject_type, name, action, new_value, user_id) values ($1,$2,$3,$4,$5,$6)
			on conflict (project_id, subject_type, name) do update set action=excluded.action, new_value=excluded.new_value, user_id=excluded.user_id, created_at=now()`,
			projectID, h.SubjectType, h.Name, *h.PrevAction, h.PrevValue, owner)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `update override_history set undone=true where id=$1`, h.ID)
	}
	if err != nil {
		return h, fmt.Errorf("undoing: %w", err)
	}
	h.Undone = true
	return h, tx.Commit(ctx)
}

// OverrideHistory lists the newest 100 changes, newest first.
func (s *Store) OverrideHistory(ctx context.Context, owner, projectID string) ([]HistoryEntry, error) {
	rows, err := s.pool.Query(ctx, `select h.id, h.subject_type, h.name, h.prev_action, h.prev_value, h.action, h.new_value, h.undone, h.created_at
		from override_history h join projects p on p.id=h.project_id where h.project_id=$1 and p.owner_id=$2 order by h.id desc limit 100`, projectID, owner)
	if err != nil {
		return nil, fmt.Errorf("reading history: %w", err)
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.ID, &h.SubjectType, &h.Name, &h.PrevAction, &h.PrevValue, &h.Action, &h.NewValue, &h.Undone, &h.CreatedAt); err != nil {
			return nil, fmt.Errorf("reading history: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Overrides lists the decisions of a project.
func (s *Store) Overrides(ctx context.Context, projectID string) ([]Override, error) {
	rows, err := s.pool.Query(ctx, `select subject_type, name, action, new_value from model_overrides where project_id=$1 order by created_at`, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing overrides: %w", err)
	}
	defer rows.Close()
	out := []Override{}
	for rows.Next() {
		var o Override
		if err := rows.Scan(&o.SubjectType, &o.Name, &o.Action, &o.NewValue); err != nil {
			return nil, fmt.Errorf("reading override: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

type obj = map[string]any

func items(m obj, key string) []obj {
	l, _ := m[key].([]any)
	out := make([]obj, 0, len(l))
	for _, x := range l {
		if o, ok := x.(obj); ok {
			out = append(out, o)
		}
	}
	return out
}

func str(o obj, k string) string { s, _ := o[k].(string); return s }

// keep returns the items for which drop is false, as a JSON-ready slice.
func keep(l []obj, drop func(obj) bool) []any {
	out := make([]any, 0, len(l))
	for _, o := range l {
		if !drop(o) {
			out = append(out, o)
		}
	}
	return out
}

func confirm(o obj, desc string) {
	o["status"], o["assumption_reason"], o["reviewed"] = "stated", nil, true // reviewed: stated by the reviewer
	if desc != "" {
		o["description"] = desc
	}
}

// ApplyOverrides lays people's decisions over a model document (the JSON of ModelJSONRun).
// Confirm and edit make an item "stated"; reject removes it together with whatever hangs off it.
// It works on names, so the same decisions apply to every later analysis. Unmatched decisions are ignored.
func ApplyOverrides(raw json.RawMessage, ovs []Override) (json.RawMessage, error) {
	if len(ovs) == 0 {
		return raw, nil
	}
	var m obj
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decoding model: %w", err)
	}
	for _, o := range ovs {
		applyOne(m, o)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("encoding model: %w", err)
	}
	return out, nil
}

func applyOne(m obj, o Override) {
	reject := o.Action == "reject"
	desc := ""
	if o.Action == "edit" {
		desc = o.NewValue
	}
	switch o.SubjectType {
	case "module", "role":
		key := o.SubjectType + "s"
		for _, x := range items(m, key) {
			if str(x, "name") == o.Name {
				confirm(x, desc)
			}
		}
		if reject {
			m[key] = keep(items(m, key), func(x obj) bool { return str(x, "name") == o.Name })
			if o.SubjectType == "role" {
				m["permissions"] = keep(items(m, "permissions"), func(p obj) bool { return str(p, "role") == o.Name })
				m["field_restrictions"] = keep(items(m, "field_restrictions"), func(p obj) bool { return str(p, "role") == o.Name })
			} else {
				for _, e := range items(m, "entities") {
					if str(e, "module") == o.Name {
						e["module"] = nil
					}
				}
			}
		}
	case "entity", "screen":
		key := "screens"
		if o.SubjectType == "entity" {
			key = "entities"
		}
		for _, x := range items(m, key) {
			if str(x, "name") == o.Name {
				confirm(x, desc)
			}
		}
		if !reject {
			return
		}
		m[key] = keep(items(m, key), func(x obj) bool { return str(x, "name") == o.Name })
		m["permissions"] = keep(items(m, "permissions"), func(p obj) bool { return str(p, "subject_type") == o.SubjectType && str(p, "subject") == o.Name })
		if o.SubjectType == "entity" {
			m["field_restrictions"] = keep(items(m, "field_restrictions"), func(r obj) bool { return str(r, "entity") == o.Name })
			m["relationships"] = keep(items(m, "relationships"), func(r obj) bool { return str(r, "from") == o.Name || str(r, "to") == o.Name })
			for _, s := range items(m, "screens") {
				if str(s, "entity") == o.Name {
					s["entity"] = nil
				}
			}
		}
	case "field":
		ent, f, _ := strings.Cut(o.Name, ".")
		for _, e := range items(m, "entities") {
			if str(e, "name") != ent {
				continue
			}
			for _, x := range items(e, "fields") {
				if str(x, "name") == f {
					confirm(x, "")
					if o.Action == "edit" {
						x["type"] = o.NewValue
					}
				}
			}
			if reject {
				e["fields"] = keep(items(e, "fields"), func(x obj) bool { return str(x, "name") == f })
				m["field_restrictions"] = keep(items(m, "field_restrictions"), func(r obj) bool { return str(r, "entity") == ent && str(r, "field") == f })
			}
		}
	case "relationship":
		from, to, _ := strings.Cut(o.Name, ">")
		match := func(r obj) bool { return str(r, "from") == from && str(r, "to") == to }
		for _, r := range items(m, "relationships") {
			if match(r) {
				confirm(r, "")
				if o.Action == "edit" {
					r["cardinality"] = o.NewValue
				}
			}
		}
		if reject {
			m["relationships"] = keep(items(m, "relationships"), match)
		}
	case "field_restriction":
		match := func(r obj) bool { return str(r, "role")+"|"+str(r, "entity")+"."+str(r, "field") == o.Name }
		for _, r := range items(m, "field_restrictions") {
			if match(r) {
				confirm(r, "")
			}
		}
		if reject {
			m["field_restrictions"] = keep(items(m, "field_restrictions"), match)
		}
	case "permission":
		match := func(p obj) bool {
			return strings.Join([]string{str(p, "role"), str(p, "subject_type"), str(p, "subject"), str(p, "action")}, "|") == o.Name
		}
		for _, p := range items(m, "permissions") {
			if match(p) {
				confirm(p, "")
			}
		}
		if reject {
			m["permissions"] = keep(items(m, "permissions"), match)
		}
	}
}
