package model

import (
	"strings"
	"testing"
)

// BenchmarkFindQuote looks up a quote near the end of a ~60 KB chunk, with markdown
// marks and irregular whitespace so the normalizing path is the one measured.
func BenchmarkFindQuote(b *testing.B) {
	text := strings.Repeat("The *buyer*  may edit a draft order.\n", 1500) + "Prices and amounts must not be visible to the Storekeeper."
	quote := "Prices and amounts must not be visible to the Storekeeper"
	b.SetBytes(int64(len(text)))
	for i := 0; i < b.N; i++ {
		if _, _, ok := FindQuote(text, quote); !ok {
			b.Fatal("quote not found")
		}
	}
}
