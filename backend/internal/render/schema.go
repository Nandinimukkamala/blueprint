// Package render defines the UI spec (v1): a JSON description of a screen that a fixed
// React renderer draws. It validates specs, resolves entity fields and builds a fallback
// spec from the model. Generated HTML or JS is never produced or executed.
package render

import "encoding/json"

// Widgets and block types the renderer supports.
var (
	Widgets    = []string{"text", "number", "decimal", "date", "select", "textarea", "checkbox", "readonly"}
	BlockTypes = []string{"section", "lines_table", "kpi_cards", "chart", "data_table", "action_bar"}
)

func enum(vs []string) string {
	b, _ := json.Marshal(vs)
	return string(b)
}

// Schema returns the JSON schema of UI spec v1 (no $ref, so it can also be sent to a provider).
// `custom` is set by code, never by the model; any value the model sends is overwritten.
func Schema() json.RawMessage {
	field := `{"type":"object","additionalProperties":false,"required":["label","widget"],"properties":{
		"label":{"type":"string","minLength":1},"widget":{"type":"string","enum":` + enum(Widgets) + `},
		"required":{"type":"boolean"},"readonly":{"type":"boolean"},"entity_field":{"type":"string"},"custom":{"type":"boolean"}}}`
	column := `{"type":"object","additionalProperties":false,"required":["label","widget"],"properties":{
		"label":{"type":"string","minLength":1},"widget":{"type":"string","enum":` + enum(Widgets) + `},
		"entity_field":{"type":"string"},"custom":{"type":"boolean"}}}`
	str := `{"type":"string","minLength":1}`
	block := func(typ, props string, req string) string {
		return `{"type":"object","additionalProperties":false,"required":["type"` + req + `],"properties":{"type":{"enum":["` + typ + `"]},` + props + `}}`
	}
	blocks := []string{
		block("section", `"title":`+str+`,"columns":{"type":"integer","minimum":1,"maximum":4},"fields":{"type":"array","items":`+field+`}`, `,"title","fields"`),
		block("lines_table", `"title":`+str+`,"columns":{"type":"array","minItems":1,"items":`+column+`},"totals":{"type":"array","items":`+str+`}`, `,"title","columns"`),
		block("kpi_cards", `"title":`+str+`,"cards":{"type":"array","minItems":1,"items":{"type":"object","additionalProperties":false,"required":["label"],"properties":{"label":`+str+`,"hint":{"type":"string"}}}}`, `,"cards"`),
		block("chart", `"title":`+str+`,"chart_type":{"type":"string","enum":["bar","line"]},"series":{"type":"array","minItems":1,"items":`+str+`}`, `,"title","chart_type","series"`),
		block("data_table", `"title":`+str+`,"columns":{"type":"array","minItems":1,"items":`+column+`},"filters":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["label","widget"],"properties":{"label":`+str+`,"widget":{"type":"string","enum":`+enum(Widgets)+`}}}}`, `,"title","columns"`),
		block("action_bar", `"actions":{"type":"array","minItems":1,"items":{"type":"object","additionalProperties":false,"required":["label"],"properties":{"label":`+str+`,"role":{"type":"string"}}}}`, `,"actions"`),
	}
	s := `{"type":"object","additionalProperties":false,"required":["screen","title","layout"],"properties":{
		"screen":` + str + `,"title":` + str + `,"layout":{"type":"array","minItems":1,"items":{"oneOf":[`
	for i, b := range blocks {
		if i > 0 {
			s += ","
		}
		s += b
	}
	return json.RawMessage(s + `]}}}}`)
}
