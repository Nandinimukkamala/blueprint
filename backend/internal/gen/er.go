package gen

import (
	"fmt"
	"strings"
)

// mermaidID makes a name safe as a Mermaid identifier (letters, digits, underscore).
func mermaidID(s string) string {
	id := nonWord.ReplaceAllString(s, "_")
	id = strings.Trim(id, "_")
	if id == "" || (id[0] >= '0' && id[0] <= '9') {
		id = "X" + id
	}
	return id
}

// mermaidText makes free text safe inside a double-quoted Mermaid label.
func mermaidText(s string) string {
	s = oneLine(strings.NewReplacer(`"`, "'", "[", "(", "]", ")", "{", "(", "}", ")", "<", "", ">", "", "|", "/").Replace(s))
	return s
}

// ERDiagram returns Mermaid erDiagram source.
func ERDiagram(m Model) string {
	var b strings.Builder
	b.WriteString("erDiagram\n")
	ids := map[string]string{} // entity name -> unique mermaid id
	uniq := unique()
	for _, e := range m.Entities {
		ids[e.Name] = uniq(mermaidID(e.Name))
	}
	for _, e := range m.Entities {
		fmt.Fprintf(&b, "    %s {\n        uuid id PK\n", ids[e.Name])
		fu := unique()
		fu("id")
		for _, f := range e.Fields {
			name := fu(mermaidID(f.Name))
			comment := ""
			if f.Status == "assumed" {
				comment = ` "assumed"`
			}
			key := ""
			if f.Type == "reference" {
				key = " FK"
			}
			fmt.Fprintf(&b, "        %s %s%s%s\n", f.Type, name, key, comment)
		}
		b.WriteString("    }\n")
	}
	for _, r := range m.Relationships {
		from, ok1 := ids[r.From]
		to, ok2 := ids[r.To]
		if !ok1 || !ok2 {
			continue
		}
		op := map[string]string{"one_to_one": "||--o|", "one_to_many": "||--o{", "many_to_many": "}o--o{"}[r.Cardinality]
		if op == "" {
			continue
		}
		label := mermaidText(r.Label)
		if label == "" {
			label = "relates to"
		}
		fmt.Fprintf(&b, "    %s %s %s : \"%s\"\n", from, op, to, label)
	}
	return b.String()
}
