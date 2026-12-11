package analyst

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"unicode"

	"blueprint/internal/store"
)

// Batch is a run of consecutive chunks sent to the model in one call.
type Batch struct {
	Index  int
	Chunks []store.ChunkRef
}

const chunkOverheadTokens = 30 // labels and headings added around each chunk's text

// EstimateTokens guesses how many model tokens a text costs, without a tokenizer: letters and spaces cost
// about a quarter token each, digits and punctuation (tables, ids) half a token, and non-ASCII characters
// one token each. It is a heuristic; it only has to rank batches by size, not match the provider's count.
func EstimateTokens(s string) int {
	var t float64
	for _, r := range s {
		switch {
		case r > unicode.MaxASCII:
			t++
		case unicode.IsLetter(r) || unicode.IsSpace(r):
			t += 0.25
		default:
			t += 0.5
		}
	}
	return int(math.Ceil(t))
}

// ChunkHash is a stable content hash of everything the model sees of a chunk (not its database id), so a chunk
// that has not changed has the same hash in every analysis.
func ChunkHash(c store.ChunkRef) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s", c.Filename, c.HeadingPath, c.Page, c.Text)))
	return hex.EncodeToString(sum[:])
}

func sameSection(a, b store.ChunkRef) bool {
	return a.DocumentID == b.DocumentID && a.HeadingPath == b.HeadingPath
}

// MakeBatches groups chunks, in order, so each batch costs at most maxTokens (estimated).
//   - Chunks are never cut, so a table or list that the chunker kept whole stays whole, and a heading stays
//     with its text.
//   - A section that spans several chunks is moved to the next batch as a whole when the limit forces a cut.
//   - Besides the limit, a batch ends once it holds half of it, at the first chunk whose content hash says
//     "cut here". The cut depends on the content of the chunk before it, not on how many chunks came before,
//     so an edit changes the batch it is in and the cuts after it line up again within a batch or two; the
//     other batches stay identical and can be reused. The price is smaller batches (about 60% of the limit on
//     average) and so a few more calls on a cold run.
//
// A chunk bigger than the limit gets a batch of its own.
func MakeBatches(chunks []store.ChunkRef, maxTokens int) []Batch {
	var out []Batch
	var cur []store.ChunkRef
	size := 0
	cost := func(c store.ChunkRef) int { return EstimateTokens(c.Text) + chunkOverheadTokens }
	flush := func() {
		if len(cur) > 0 {
			out = append(out, Batch{Index: len(out), Chunks: cur})
			cur, size = nil, 0
		}
	}
	for i, c := range chunks {
		n := cost(c)
		continues := i > 0 && sameSection(chunks[i-1], c)
		switch {
		case len(cur) > 0 && size+n > maxTokens:
			var carry []store.ChunkRef
			if continues { // do not leave the start of a section behind
				k := len(cur)
				for k > 0 && sameSection(cur[k-1], c) {
					k--
				}
				if k > 0 {
					carry, cur = cur[k:], cur[:k]
				}
			}
			flush()
			cur = carry
			for _, x := range carry {
				size += cost(x)
			}
		case len(cur) > 0 && !continues && size >= maxTokens/cutMinDiv && cutAfter(chunks[i-1]):
			flush()
		}
		cur = append(cur, c)
		size += n
	}
	flush()
	return out
}

// cutAfter decides from the chunk's own content whether a batch may end after it (8 chunks in 16).
// A variable so tests can switch the content-defined cuts off.
var cutHexMax byte = '7'
var cutMinDiv = 2 // a batch may end once it holds 1/cutMinDiv of the limit

var cutAfter = func(c store.ChunkRef) bool {
	return ChunkHash(c)[0] <= cutHexMax // the first hex digit of the content hash: 0-7 of 0-f
}
