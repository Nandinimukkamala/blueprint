package render

import (
	"encoding/json"
	"strings"

	"blueprint/internal/gen"
)

var widgetByType = map[string]string{"string": "text", "int": "number", "decimal": "decimal", "bool": "checkbox",
	"date": "date", "datetime": "date", "enum": "select", "reference": "select"}

// Fallback builds a plain UI spec from a screen's stored fields without any LLM. It is used
// when the model's layout stays invalid. Lists become a data table, dashboards a single KPI
// card, everything else one section.
func Fallback(m gen.Model, s gen.Screen) json.RawMessage {
	title := strings.Join(strings.Fields(s.Name), " ")
	var ent gen.Entity
	if e, ok := m.FindEntity(s.Entity); ok {
		ent = e
	}
	type col = map[string]any
	var cols []col
	for _, f := range s.Fields {
		c := col{"label": f.Label, "widget": pickWidget(ent, f)}
		if f.EntityField != "" && ent.Name != "" {
			c["entity_field"] = ent.Name + "." + f.EntityField
		}
		cols = append(cols, c)
	}
	var block map[string]any
	switch {
	case s.Kind == "list" && len(cols) > 0:
		block = map[string]any{"type": "data_table", "title": title, "columns": cols}
	case s.Kind == "dashboard" || s.Kind == "report":
		block = map[string]any{"type": "kpi_cards", "title": title, "cards": []any{col{"label": title}}}
	default:
		fields := []col{}
		for i, c := range cols {
			if s.Fields[i].Required {
				c["required"] = true
			}
			fields = append(fields, c)
		}
		block = map[string]any{"type": "section", "title": title, "fields": fields}
	}
	b, _ := json.Marshal(map[string]any{"screen": s.Name, "title": title, "layout": []any{block}})
	return b
}

func pickWidget(e gen.Entity, f gen.ScreenField) string {
	for _, ef := range e.Fields {
		if strings.EqualFold(ef.Name, f.EntityField) {
			if w := widgetByType[ef.Type]; w != "" {
				return w
			}
		}
	}
	for _, w := range Widgets {
		if w == f.Widget {
			return w
		}
	}
	return "text"
}
