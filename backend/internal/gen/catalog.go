package gen

// EntityCatalog is the entity list with fields and evidence ids, straight from the model.
func EntityCatalog(m Model) map[string]any {
	type field struct {
		Name             string   `json:"name"`
		Type             string   `json:"type"`
		Required         bool     `json:"required"`
		EnumValues       []string `json:"enum_values,omitempty"`
		Status           string   `json:"status"`
		AssumptionReason string   `json:"assumption_reason,omitempty"`
	}
	type entity struct {
		Name             string   `json:"name"`
		Module           string   `json:"module"`
		Aliases          []string `json:"aliases"`
		Description      string   `json:"description"`
		Status           string   `json:"status"`
		AssumptionReason string   `json:"assumption_reason,omitempty"`
		Fields           []field  `json:"fields"`
		Evidence         []string `json:"evidence"`
	}
	out := []entity{}
	for _, e := range m.Entities {
		ent := entity{e.Name, e.Module, orEmpty(e.Aliases), e.Description, e.Status, e.AssumptionReason, []field{}, evidenceIDs(e.Evidence)}
		for _, f := range e.Fields {
			ent.Fields = append(ent.Fields, field{f.Name, f.Type, f.Required, f.EnumValues, f.Status, f.AssumptionReason})
		}
		out = append(out, ent)
	}
	return map[string]any{"entities": out, "total": len(out)}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
