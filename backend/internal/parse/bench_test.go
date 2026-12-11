package parse

import (
	"context"
	"os"
	"testing"
)

// BenchmarkParseAndChunk parses the largest sample markdown and splits it into chunks.
func BenchmarkParseAndChunk(b *testing.B) {
	raw, err := os.ReadFile("../../../sample/purchase-order-module.md")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	for i := 0; i < b.N; i++ {
		blocks, err := Markdown{}.Parse(context.Background(), raw)
		if err != nil {
			b.Fatal(err)
		}
		_ = ChunkBlocks(blocks)
	}
}
