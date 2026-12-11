package gen

import (
	"regexp"
	"unicode"
)

// A sentence "needs" a rule when it contains one of these cues. This is a word list, not understanding:
// it misses rules phrased without a cue and flags sentences that only mention one ("the user can see the list").
var normativeCue = regexp.MustCompile(`(?i)\b(must|shall|should|can|cannot|only|not be visible|approves?|approved|required|at least|up to|above|below)\b`)

// Span is a half-open range of rune offsets in a chunk's text.
type Span struct{ Start, End int }

// Sentences splits text into sentences by rune offset. A sentence ends at . ! ? followed by space, or at a line break
// (so list items and headings stand alone). Leading and trailing white space is excluded.
func Sentences(text string) []Span {
	rs := []rune(text)
	var out []Span
	start := 0
	flush := func(end int) {
		s, e := start, end
		for s < e && unicode.IsSpace(rs[s]) {
			s++
		}
		for e > s && unicode.IsSpace(rs[e-1]) {
			e--
		}
		if e > s {
			out = append(out, Span{s, e})
		}
		start = end
	}
	for i, r := range rs {
		switch {
		case r == '\n':
			flush(i)
		case (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])):
			flush(i + 1)
		}
	}
	flush(len(rs))
	return out
}

// UncoveredNormative returns the sentences of text that contain a normative cue and overlap none of the covered spans.
func UncoveredNormative(text string, covered []Span) []Span {
	rs := []rune(text)
	var out []Span
	for _, s := range Sentences(text) {
		if !normativeCue.MatchString(string(rs[s.Start:s.End])) {
			continue
		}
		hit := false
		for _, c := range covered {
			if c.Start < s.End && c.End > s.Start {
				hit = true
				break
			}
		}
		if !hit {
			out = append(out, s)
		}
	}
	return out
}
