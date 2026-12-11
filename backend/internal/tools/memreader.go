package tools

import (
	"context"
	"encoding/json"
	"strings"

	"blueprint/internal/store"
)

// MemReader is an in-memory Reader for tests: it serves a fixed model document.
// Counts are computed from the document, chunks and evidence come from the maps.
type MemReader struct {
	Model    json.RawMessage
	Chunks   []store.ChunkHit
	Evidence map[string]store.EvidenceInfo
	Previews []store.ArtifactRef // returned for any kind
	IDs      map[string]bool     // "type:id" pairs that CitationExists should accept
}

func (m *MemReader) ModelJSONRun(context.Context, string) (json.RawMessage, error) {
	return m.Model, nil
}

func (m *MemReader) CountItems(_ context.Context, _ string, kind, module, status string) (int, bool, error) {
	var d struct {
		Entities, Relationships, Roles, Screens, Permissions, Modules []row
	}
	if err := json.Unmarshal(m.Model, &d); err != nil {
		return 0, false, err
	}
	var rows []row
	switch kind {
	case "entities":
		rows = d.Entities
	case "modules":
		rows = d.Modules
	case "roles":
		rows = d.Roles
	case "screens":
		rows = d.Screens
	case "relationships":
		rows = d.Relationships
	case "permissions":
		rows = d.Permissions
	case "fields":
		for _, e := range d.Entities {
			if fs, ok := e["fields"].([]any); ok {
				for _, f := range fs {
					if fr, ok := f.(map[string]any); ok {
						fr["module"] = e["module"]
						rows = append(rows, row(fr))
					}
				}
			}
		}
	default:
		return 0, false, nil
	}
	if module != "" && kind != "entities" && kind != "fields" && kind != "screens" {
		return 0, false, nil
	}
	n := 0
	for _, r := range rows {
		if (module == "" || lc(r.str("module")) == lc(module)) && (status == "" || r.str("status") == status) {
			n++
		}
	}
	return n, true, nil
}

func (m *MemReader) SearchChunks(_ context.Context, _ string, query string, limit int) ([]store.ChunkHit, error) {
	var out []store.ChunkHit
	for _, c := range m.Chunks {
		for _, term := range strings.Split(strings.ToLower(query), " or ") { // like websearch: "a or b" matches either
			if strings.Contains(strings.ToLower(c.Snippet), term) && len(out) < limit {
				out = append(out, c)
				break
			}
		}
	}
	return out, nil
}

func (m *MemReader) EvidenceInRun(_ context.Context, _ string, id string) (store.EvidenceInfo, error) {
	if e, ok := m.Evidence[id]; ok {
		return e, nil
	}
	return store.EvidenceInfo{}, store.ErrNotFound
}

func (m *MemReader) CitationExists(_ context.Context, _ string, typ, id string) (bool, error) {
	return m.IDs[typ+":"+id], nil
}

func (m *MemReader) ArtifactsInRun(context.Context, string, string) ([]store.ArtifactRef, error) {
	return m.Previews, nil
}
