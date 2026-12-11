package parse

import (
	"strings"
	"unicode/utf8"
)

const (
	MinChunk = 1200
	MaxChunk = 3000
	MaxTable = 9000 // a table or list up to this size stays in one chunk; a bigger one is cut between rows
)

// Chunk is one stored passage of a document.
type Chunk struct {
	Ordinal     int
	HeadingPath string
	Page        int // 0 if unknown
	Text        string
}

// ChunkBlocks groups blocks into chunks of roughly MinChunk..MaxChunk characters.
// A new heading closes the current chunk once it holds MinChunk characters, so
// small sections merge into neighbours; an oversized paragraph is split at
// sentence boundaries. The output depends only on the input (reproducible).
func ChunkBlocks(blocks []Block) []Chunk {
	var (
		chunks  []Chunk
		stack   []string // heading path by level
		cur     strings.Builder
		curPath string
		curPage int
		hasBody bool // current chunk holds more than headings
	)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, Chunk{Ordinal: len(chunks), HeadingPath: curPath, Page: curPage, Text: s})
		}
		cur.Reset()
		curPage, hasBody = 0, false
	}
	add := func(text, path string, page int) {
		if cur.Len() == 0 {
			curPath, curPage = path, page
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(text)
	}
	for _, b := range blocks {
		if b.Heading > 0 {
			if utf8.RuneCountInString(cur.String()) >= MinChunk {
				flush()
			}
			if b.Heading > len(stack)+1 {
				b.Heading = len(stack) + 1
			}
			stack = append(stack[:b.Heading-1], b.Text)
			add(b.Text, strings.Join(stack, " > "), b.Page)
			continue
		}
		path := strings.Join(stack, " > ")
		// leave headroom so a heading kept with its first paragraph stays under MaxChunk;
		// a table or list is kept whole (up to MaxTable) so no row or item is separated from its header or siblings
		limit := MaxChunk - 200
		if isTableOrList(b.Text) {
			limit = MaxTable
		}
		for _, piece := range splitLong(b.Text, limit) {
			if hasBody && utf8.RuneCountInString(cur.String())+utf8.RuneCountInString(piece)+2 > MaxChunk {
				flush()
			}
			add(piece, path, b.Page)
			hasBody = true
		}
		if b.Page != 0 && utf8.RuneCountInString(cur.String()) >= MinChunk {
			flush() // PDFs: keep chunks within a page boundary once big enough
		}
	}
	flush()
	return chunks
}

// splitLong splits text longer than max runes at sentence ends, then spaces, then hard.
func splitLong(text string, max int) []string {
	var out []string
	r := []rune(text)
	for len(r) > max {
		cut := lastBreak(r[:max])
		out = append(out, strings.TrimSpace(string(r[:cut])))
		r = []rune(strings.TrimSpace(string(r[cut:])))
	}
	if len(r) > 0 {
		out = append(out, string(r))
	}
	return out
}

// isTableOrList reports whether every line of a block is a markdown table row or a list item.
func isTableOrList(text string) bool {
	lines := 0
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		lines++
		item := strings.HasPrefix(l, "|") || strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* ") || strings.HasPrefix(l, "+ ")
		if !item {
			i := 0
			for i < len(l) && l[i] >= '0' && l[i] <= '9' {
				i++
			}
			item = i > 0 && i+1 < len(l) && (l[i] == '.' || l[i] == ')') && l[i+1] == ' '
		}
		if !item {
			return false
		}
	}
	return lines > 1
}

func lastBreak(r []rune) int {
	floor := len(r) / 2
	for i := len(r) - 1; i > floor; i-- { // prefer a row or item boundary
		if r[i] == '\n' {
			return i
		}
	}
	for i := len(r) - 1; i > floor; i-- {
		if (r[i-1] == '.' || r[i-1] == '!' || r[i-1] == '?' || r[i-1] == '。') && (r[i] == ' ' || r[i] == '\n') {
			return i
		}
	}
	for i := len(r) - 1; i > floor; i-- {
		if r[i] == ' ' || r[i] == '\n' {
			return i
		}
	}
	return len(r)
}
