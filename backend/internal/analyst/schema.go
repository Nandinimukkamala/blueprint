package analyst

import "encoding/json"

type rawEvidence struct {
	ChunkID string `json:"chunk_id"`
	Quote   string `json:"quote"`
}

type rawExtraction struct {
	Modules []struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Evidence    []rawEvidence `json:"evidence"`
	} `json:"modules"`
	Entities []struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Module      string   `json:"module"`
		Aliases     []string `json:"aliases"`
		Status      string   `json:"status"`
		Reason      string   `json:"reason"`
		Fields      []struct {
			Name       string   `json:"name"`
			Type       string   `json:"type"`
			Required   bool     `json:"required"`
			EnumValues []string `json:"enum_values"`
			Status     string   `json:"status"`
			Reason     string   `json:"reason"`
		} `json:"fields"`
		Evidence []rawEvidence `json:"evidence"`
	} `json:"entities"`
	Relationships []struct {
		From        string        `json:"from"`
		To          string        `json:"to"`
		Cardinality string        `json:"cardinality"`
		Label       string        `json:"label"`
		Status      string        `json:"status"`
		Reason      string        `json:"reason"`
		Evidence    []rawEvidence `json:"evidence"`
	} `json:"relationships"`
	Roles []struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Evidence    []rawEvidence `json:"evidence"`
	} `json:"roles"`
	Screens []struct {
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		Description string `json:"description"`
		Entity      string `json:"entity"`
		Fields      []struct {
			Label       string `json:"label"`
			EntityField string `json:"entity_field"`
			Widget      string `json:"widget"`
			Required    bool   `json:"required"`
		} `json:"fields"`
		Evidence []rawEvidence `json:"evidence"`
	} `json:"screens"`
	Permissions []struct {
		Role        string        `json:"role"`
		SubjectType string        `json:"subject_type"`
		Subject     string        `json:"subject"`
		Action      string        `json:"action"`
		Evidence    []rawEvidence `json:"evidence"`
	} `json:"permissions"`
}

// extractionSchema is flat on purpose (no $ref, no oneOf) so that both the Go
// validator and a provider's schema mode can use it.
func extractionSchema() json.RawMessage {
	str := map[string]any{"type": "string"}
	boolean := map[string]any{"type": "boolean"}
	enum := func(vals ...string) map[string]any { return map[string]any{"type": "string", "enum": vals} }
	arr := func(item map[string]any) map[string]any { return map[string]any{"type": "array", "items": item} }
	obj := func(required []string, props map[string]any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	evidence := arr(obj([]string{"chunk_id", "quote"}, map[string]any{"chunk_id": str, "quote": str}))
	status := enum("stated", "assumed")

	schema := obj([]string{"modules", "entities", "relationships", "roles", "screens", "permissions"}, map[string]any{
		"modules": arr(obj([]string{"name", "description", "evidence"},
			map[string]any{"name": str, "description": str, "evidence": evidence})),
		"entities": arr(obj([]string{"name", "description", "status", "evidence"}, map[string]any{
			"name": str, "description": str, "module": str, "aliases": arr(str), "status": status, "reason": str,
			"fields": arr(obj([]string{"name", "type", "status"}, map[string]any{
				"name": str, "required": boolean, "enum_values": arr(str), "status": status, "reason": str,
				"type": enum("string", "int", "decimal", "bool", "date", "datetime", "enum", "reference"),
			})),
			"evidence": evidence,
		})),
		"relationships": arr(obj([]string{"from", "to", "cardinality", "status", "evidence"}, map[string]any{
			"from": str, "to": str, "label": str, "status": status, "reason": str, "evidence": evidence,
			"cardinality": enum("one_to_one", "one_to_many", "many_to_many"),
		})),
		"roles": arr(obj([]string{"name", "description", "evidence"},
			map[string]any{"name": str, "description": str, "evidence": evidence})),
		"screens": arr(obj([]string{"name", "kind", "evidence"}, map[string]any{
			"name": str, "description": str, "entity": str, "evidence": evidence,
			"kind": enum("dashboard", "list", "form", "detail", "report", "other"),
			"fields": arr(obj([]string{"label"}, map[string]any{
				"label": str, "entity_field": str, "widget": str, "required": boolean})),
		})),
		"permissions": arr(obj([]string{"role", "subject_type", "subject", "action", "evidence"}, map[string]any{
			"role": str, "subject": str, "evidence": evidence,
			"subject_type": enum("screen", "entity"),
			"action":       enum("view", "create", "edit", "delete", "approve"),
		})),
	})
	b, err := json.Marshal(schema) // map keys are sorted, so the output is deterministic
	if err != nil {
		panic(err) // static structure; cannot fail
	}
	return b
}
