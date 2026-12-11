package store

import (
	"context"
	"encoding/json"
	"fmt"

	"blueprint/internal/gen"
	"blueprint/internal/model"
)

// AnnotationSpan is one quote of one model item, placed in its chunk. Start and End are nil when the quote has no exact place.
type AnnotationSpan struct {
	EvidenceID  string `json:"evidence_id"`
	Start       *int   `json:"start"`
	End         *int   `json:"end"`
	SubjectType string `json:"subject_type"`
	SubjectID   string `json:"subject_id"`
	Status      string `json:"status"`
	Approximate bool   `json:"approximate"`
}

type ChunkAnnotations struct {
	ChunkID string           `json:"chunk_id"`
	Ordinal int              `json:"ordinal"`
	Spans   []AnnotationSpan `json:"spans"`
}

type DocAnnotations struct {
	DocumentID string             `json:"document_id"`
	Filename   string             `json:"filename"`
	Chunks     []ChunkAnnotations `json:"chunks"`
}

// PossibleGap is a sentence with a normative cue that no annotation overlaps (a word-list heuristic, see gen.UncoveredNormative).
type PossibleGap struct {
	DocumentID string `json:"document_id"`
	ChunkID    string `json:"chunk_id"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Text       string `json:"text"`
}

type Annotations struct {
	Version      int              `json:"version"`
	Documents    []DocAnnotations `json:"documents"`
	PossibleGaps []PossibleGap    `json:"possible_gaps"`
}

var subjectKeys = [][2]string{{"modules", "module"}, {"entities", "entity"}, {"relationships", "relationship"}, {"roles", "role"}, {"screens", "screen"}, {"permissions", "permission"}, {"field_restrictions", "field_restriction"}}

type evPlace struct {
	chunkID    string
	start, end *int
	approx     bool
}

// Annotations places every quote of the chosen version's model (overrides applied, so rejected items are absent) in its
// document chunks, and lists the normative sentences nothing covers. Version 0 = latest finished.
func (s *Store) Annotations(ctx context.Context, owner, projectID string, version int) (Annotations, error) {
	runID, v, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return Annotations{}, err
	}
	raw, err := s.ModelJSONRun(ctx, runID)
	if err != nil {
		return Annotations{}, err
	}
	var snap map[string]json.RawMessage // the snapshot also holds version, status and summary
	if err := json.Unmarshal(raw, &snap); err != nil {
		return Annotations{}, fmt.Errorf("decoding model: %w", err)
	}
	rows, err := s.pool.Query(ctx, `select e.id, e.chunk_id, e.quote, e.start_offset, e.end_offset, e.approximate,
		case when e.start_offset is null and not e.approximate then c.text end
		from evidence e join chunks c on c.id=e.chunk_id where e.run_id=$1`, runID)
	if err != nil {
		return Annotations{}, fmt.Errorf("loading evidence offsets: %w", err)
	}
	defer rows.Close()
	place := map[string]evPlace{}
	for rows.Next() {
		var id, chunk, quote string
		var p evPlace
		var text *string
		if err := rows.Scan(&id, &chunk, &quote, &p.start, &p.end, &p.approx, &text); err != nil {
			return Annotations{}, fmt.Errorf("scanning evidence offsets: %w", err)
		}
		p.chunkID = chunk
		if text != nil { // stored before offsets existed: locate it now
			if a, b, ok := model.FindQuote(*text, quote); ok {
				p.start, p.end = &a, &b
			} else {
				p.approx = true
			}
		}
		place[id] = p
	}
	if err := rows.Err(); err != nil {
		return Annotations{}, err
	}
	mrows, err := s.manualRows(ctx, projectID)
	if err != nil {
		return Annotations{}, err
	}
	for _, r := range mrows {
		for _, e := range r.Evidence {
			a, b := int(e["start"].(float64)), int(e["end"].(float64))
			place[e["id"].(string)] = evPlace{chunkID: e["chunk_id"].(string), start: &a, end: &b}
		}
	}
	dismissed := map[[3]string]bool{}
	drows, err := s.pool.Query(ctx, `select chunk_id::text, start_offset, end_offset from dismissed_gaps where project_id=$1`, projectID)
	if err != nil {
		return Annotations{}, fmt.Errorf("loading dismissed gaps: %w", err)
	}
	for drows.Next() {
		var c string
		var a, b int
		if err := drows.Scan(&c, &a, &b); err != nil {
			drows.Close()
			return Annotations{}, fmt.Errorf("scanning dismissed gap: %w", err)
		}
		dismissed[[3]string{c, fmt.Sprint(a), fmt.Sprint(b)}] = true
	}
	drows.Close()
	chunks, err := s.ChunksForProject(ctx, projectID)
	if err != nil {
		return Annotations{}, err
	}
	spans := map[string][]AnnotationSpan{}
	for _, k := range subjectKeys {
		var items []struct {
			ID, Status string
			Evidence   []struct{ ID string }
			Fields     []struct { // entity fields carry evidence only when a person attached a quote
				ID, Status string
				Evidence   []struct{ ID string }
			}
		}
		if err := json.Unmarshal(snap[k[0]], &items); err != nil && snap[k[0]] != nil {
			return Annotations{}, fmt.Errorf("decoding model %s: %w", k[0], err)
		}
		for _, it := range items {
			for _, e := range it.Evidence {
				if p, ok := place[e.ID]; ok {
					spans[p.chunkID] = append(spans[p.chunkID], AnnotationSpan{EvidenceID: e.ID, Start: p.start, End: p.end, SubjectType: k[1], SubjectID: it.ID, Status: it.Status, Approximate: p.approx})
				}
			}
			for _, f := range it.Fields {
				for _, e := range f.Evidence {
					if p, ok := place[e.ID]; ok {
						spans[p.chunkID] = append(spans[p.chunkID], AnnotationSpan{EvidenceID: e.ID, Start: p.start, End: p.end, SubjectType: "field", SubjectID: f.ID, Status: f.Status, Approximate: p.approx})
					}
				}
			}
		}
	}
	out := Annotations{Version: v, Documents: []DocAnnotations{}, PossibleGaps: []PossibleGap{}}
	docAt := map[string]int{}
	for _, c := range chunks {
		var covered []gen.Span
		for _, sp := range spans[c.ID] {
			if sp.Start != nil {
				covered = append(covered, gen.Span{Start: *sp.Start, End: *sp.End})
			}
		}
		for _, g := range gen.UncoveredNormative(c.Text, covered) {
			if dismissed[[3]string{c.ID, fmt.Sprint(g.Start), fmt.Sprint(g.End)}] {
				continue
			}
			out.PossibleGaps = append(out.PossibleGaps, PossibleGap{DocumentID: c.DocumentID, ChunkID: c.ID, Start: g.Start, End: g.End, Text: runeSlice(c.Text, g.Start, g.End)})
		}
		if len(spans[c.ID]) == 0 {
			continue
		}
		i, ok := docAt[c.DocumentID]
		if !ok {
			i = len(out.Documents)
			docAt[c.DocumentID] = i
			out.Documents = append(out.Documents, DocAnnotations{DocumentID: c.DocumentID, Filename: c.Filename, Chunks: []ChunkAnnotations{}})
		}
		out.Documents[i].Chunks = append(out.Documents[i].Chunks, ChunkAnnotations{ChunkID: c.ID, Ordinal: c.Ordinal, Spans: spans[c.ID]})
	}
	return out, nil
}

type DocumentContent struct {
	DocumentID string  `json:"document_id"`
	Filename   string  `json:"filename"`
	Chunks     []Chunk `json:"chunks"`
}

// DocumentContent returns every chunk of one document in order (text and heading path), for the document view.
func (s *Store) DocumentContent(ctx context.Context, owner, docID string) (DocumentContent, error) {
	d := DocumentContent{DocumentID: docID, Chunks: []Chunk{}}
	if err := s.pool.QueryRow(ctx, `select d.filename from documents d join projects p on p.id=d.project_id where d.id=$1 and p.owner_id=$2`, docID, owner).Scan(&d.Filename); err != nil {
		return d, notFound(err)
	}
	rows, err := s.pool.Query(ctx, `select id, ordinal, coalesce(heading_path,''), page, text from chunks where document_id=$1 order by ordinal`, docID)
	if err != nil {
		return d, fmt.Errorf("loading document chunks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c Chunk
		if err := rows.Scan(&c.ID, &c.Ordinal, &c.HeadingPath, &c.Page, &c.Text); err != nil {
			return d, fmt.Errorf("scanning chunk: %w", err)
		}
		d.Chunks = append(d.Chunks, c)
	}
	return d, rows.Err()
}

// runeSlice cuts text by rune offsets, clamped to its length.
func runeSlice(text string, start, end int) string {
	r := []rune(text)
	end = min(end, len(r))
	if start < 0 || start >= end {
		return ""
	}
	return string(r[start:end])
}
