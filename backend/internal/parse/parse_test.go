package parse

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestChunkBlocks(t *testing.T) {
	sentence := "This is a sentence. "
	long := strings.Repeat(sentence, 400) // ~8000 chars, one paragraph
	tests := []struct {
		name   string
		blocks []Block
		check  func(t *testing.T, c []Chunk)
	}{
		{"empty", nil, func(t *testing.T, c []Chunk) {
			if len(c) != 0 {
				t.Fatalf("got %d chunks", len(c))
			}
		}},
		{"small sections merge, heading path kept", []Block{
			{Heading: 1, Text: "A"}, {Text: "one"}, {Heading: 2, Text: "B"}, {Text: "two"},
		}, func(t *testing.T, c []Chunk) {
			if len(c) != 1 || c[0].HeadingPath != "A" || !strings.Contains(c[0].Text, "two") {
				t.Fatalf("%+v", c)
			}
		}},
		{"long paragraph splits at sentences", []Block{{Heading: 1, Text: "H"}, {Text: long}}, func(t *testing.T, c []Chunk) {
			if len(c) < 3 {
				t.Fatalf("got %d chunks", len(c))
			}
			for i, ch := range c {
				if n := utf8.RuneCountInString(ch.Text); n > MaxChunk {
					t.Fatalf("chunk %d has %d runes", i, n)
				}
				if ch.Ordinal != i || ch.HeadingPath != "H" {
					t.Fatalf("bad chunk %+v", ch)
				}
				if !strings.HasSuffix(ch.Text, ".") {
					t.Fatalf("chunk %d split mid-sentence: %q", i, ch.Text[len(ch.Text)-10:])
				}
			}
		}},
		{"unicode never cut mid-rune", []Block{{Text: strings.Repeat("héllo wörld ", 600)}}, func(t *testing.T, c []Chunk) {
			for _, ch := range c {
				if !utf8.ValidString(ch.Text) {
					t.Fatal("invalid utf8")
				}
			}
		}},
		{"big section followed by heading starts new chunk", []Block{
			{Heading: 1, Text: "A"}, {Text: strings.Repeat("x ", 700)}, {Heading: 1, Text: "B"}, {Text: "tail"},
		}, func(t *testing.T, c []Chunk) {
			if len(c) != 2 || c[1].HeadingPath != "B" {
				t.Fatalf("%+v", c)
			}
		}},
		{"heading level skip is clamped", []Block{{Heading: 3, Text: "deep"}, {Text: "x"}}, func(t *testing.T, c []Chunk) {
			if c[0].HeadingPath != "deep" {
				t.Fatalf("%q", c[0].HeadingPath)
			}
		}},
		{"pdf page recorded", []Block{{Text: "p1", Page: 1}, {Text: "p2", Page: 2}}, func(t *testing.T, c []Chunk) {
			if c[0].Page != 1 {
				t.Fatalf("%+v", c)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ChunkBlocks(tt.blocks)
			tt.check(t, got)
			if !reflect.DeepEqual(got, ChunkBlocks(tt.blocks)) {
				t.Fatal("not reproducible")
			}
		})
	}
}

func TestMarkdown(t *testing.T) {
	md := "# Title\n\nPara one\nline two\n\n```\n# not a heading\n\ncode\n```\n\n## Sub ##\nbody\n#nospace\n"
	b := markdownBlocks(md)
	want := []Block{
		{1, "Title", 0}, {0, "Para one\nline two", 0},
		{0, "```\n# not a heading\n\ncode\n```", 0}, {2, "Sub", 0}, {0, "body\n#nospace", 0},
	}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("got %#v", b)
	}
}

func makeDocx(t *testing.T, body string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="x"><w:body>` + body + `</w:body></w:document>`))
	zw.Close()
	return buf.Bytes()
}

func TestDocx(t *testing.T) {
	data := makeDocx(t, `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Intro</w:t></w:r></w:p>`+
		`<w:p><w:r><w:t>Hello </w:t></w:r><w:r><w:t>wörld</w:t></w:r></w:p><w:p></w:p>`)
	mime, p, err := Detect("a.docx", data)
	if err != nil || !strings.Contains(mime, "wordprocessingml") {
		t.Fatalf("detect: %v %q", err, mime)
	}
	b, err := p.Parse(context.Background(), data)
	if err != nil || !reflect.DeepEqual(b, []Block{{1, "Intro", 0}, {0, "Hello wörld", 0}}) {
		t.Fatalf("got %#v %v", b, err)
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
	}{
		{"md", "a.md", []byte("# hi"), true},
		{"txt", "a.txt", []byte("hi"), true},
		{"pdf magic", "a.pdf", []byte("%PDF-1.7 ..."), true},
		{"exe renamed to md", "a.md", []byte("MZ\x90\x00\x03"), false},
		{"binary renamed to txt", "a.txt", []byte{0xff, 0xfe, 0, 1}, false},
		{"zip that is not docx", "a.docx", []byte("PK\x03\x04junk"), false},
		{"text with wrong extension", "a.csv", []byte("a,b"), false},
		{"empty", "a.md", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := Detect(tt.file, tt.data)
			if (err == nil) != tt.ok {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestPDFBlocks(t *testing.T) {
	b := pdfBlocks("one\n\ntwo\fthree\f")
	want := []Block{{0, "one", 1}, {0, "two", 1}, {0, "three", 2}}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("%#v", b)
	}
}

func TestDocxZipBombsAreRejected(t *testing.T) {
	// 30 MB of text compresses to a few KB, far below any upload limit
	big := makeDocx(t, `<w:p><w:r><w:t>`+strings.Repeat("a", 30<<20)+`</w:t></w:r></w:p>`)
	if len(big) > 1<<20 {
		t.Fatalf("test bomb should be tiny, got %d bytes", len(big))
	}
	_, p, err := Detect("bomb.docx", big)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Parse(context.Background(), big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
	// too many entries
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="x"><w:body></w:body></w:document>`))
	for i := 0; i <= maxDocxEntries; i++ {
		zw.Create(fmt.Sprintf("junk/%d", i))
	}
	zw.Close()
	if _, _, err := Detect("many.docx", buf.Bytes()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("too many entries must not be accepted as docx: %v", err)
	}
}

func pdfFixture(t *testing.T, name string) []byte {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed")
	}
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPDFFailurePaths(t *testing.T) {
	ctx := context.Background()
	if blocks, err := (PDF{}).Parse(ctx, pdfFixture(t, "text.pdf")); err != nil || len(blocks) != 1 || blocks[0].Text != "Vendors supply items." {
		t.Fatalf("text pdf: %v %+v", err, blocks)
	}
	// image-only (scanned) and empty pages parse without error but yield no text: the upload handler reports it
	if blocks, err := (PDF{}).Parse(ctx, pdfFixture(t, "blank.pdf")); err != nil || len(blocks) != 0 {
		t.Fatalf("blank pdf: %v %+v", err, blocks)
	}
	if _, err := (PDF{}).Parse(ctx, pdfFixture(t, "locked.pdf")); err == nil {
		t.Fatal("a password-protected PDF must fail")
	}
	if _, err := (PDF{}).Parse(ctx, []byte("%PDF-1.4 truncated")); err == nil {
		t.Fatal("a corrupt PDF must fail")
	}
	// a parse that outlives its deadline is killed, not waited for
	dead, cancel := context.WithTimeout(ctx, time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if _, err := (PDF{}).Parse(dead, pdfFixture(t, "text.pdf")); err == nil {
		t.Fatal("an expired context must stop the parse")
	}
}

func TestTablesAndListsAreNotCutInsideARow(t *testing.T) {
	rows := func(n int) string {
		var b strings.Builder
		b.WriteString("| Field | Type | Meaning |\n|---|---|---|\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "| field%03d | string | the value of field %03d, shown on the order form |\n", i, i)
		}
		return strings.TrimRight(b.String(), "\n")
	}
	chunksOf := func(body string) []Chunk { return ChunkBlocks([]Block{{Heading: 2, Text: "Fields"}, {Text: body}}) }

	small := chunksOf(rows(60)) // about 4 KB: bigger than a normal chunk, still one table
	if len(small) != 1 || !strings.HasPrefix(small[0].Text, "Fields\n\n| Field |") {
		t.Fatalf("a table up to MaxTable stays in one chunk with its heading, got %d chunks", len(small))
	}

	big := chunksOf(rows(300)) // about 20 KB: must be cut, but only between rows
	if len(big) < 2 {
		t.Fatalf("a table over MaxTable is cut, got %d chunk", len(big))
	}
	seen := 0
	for _, c := range big {
		for _, line := range strings.Split(c.Text, "\n") {
			if strings.HasPrefix(line, "| field") {
				seen++
				if !strings.HasSuffix(line, "form |") {
					t.Fatalf("a row was cut: %q", line)
				}
			}
		}
	}
	if seen != 300 {
		t.Fatalf("every row appears exactly once, got %d of 300", seen)
	}
}

func TestPptxSlidesInOrderWithTitlesAndPages(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	add("ppt/presentation.xml", `<p:presentation xmlns:p="x"/>`)
	// slide 10 is written first: order must follow the number, not the zip order
	add("ppt/slides/slide10.xml", `<p:sld xmlns:p="x" xmlns:a="y"><p:sp><p:txBody><a:p><a:r><a:t>Last</a:t></a:r></a:p></p:txBody></p:sp></p:sld>`)
	add("ppt/slides/slide2.xml", `<p:sld xmlns:p="x" xmlns:a="y"><p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Roles</a:t></a:r></a:p></p:txBody></p:sp>`+
		`<p:sp><p:txBody><a:p><a:r><a:t>Admin </a:t></a:r><a:r><a:t>can edit</a:t></a:r></a:p></p:txBody></p:sp></p:sld>`)
	add("ppt/notesSlides/notesSlide2.xml", `<p:notes xmlns:p="x" xmlns:a="y"><a:p><a:r><a:t>secret</a:t></a:r></a:p></p:notes>`)
	zw.Close()
	mime, p, err := Detect("deck.pptx", buf.Bytes())
	if err != nil || !strings.Contains(mime, "presentationml") {
		t.Fatalf("detect: %v %q", err, mime)
	}
	b, err := p.Parse(context.Background(), buf.Bytes())
	want := []Block{{1, "Roles", 2}, {0, "Admin can edit", 2}, {0, "Last", 10}}
	if err != nil || !reflect.DeepEqual(b, want) {
		t.Fatalf("got %#v %v", b, err)
	}
}
