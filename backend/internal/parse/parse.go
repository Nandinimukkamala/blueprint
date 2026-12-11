// Package parse turns uploaded files into deterministic text chunks.
package parse

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"unicode/utf8"
)

// Block is a unit of parsed text with its structural position.
type Block struct {
	Heading int    // heading level (1-6), 0 for body text
	Text    string // heading text or paragraph text
	Page    int    // 1-based page, 0 if unknown
}

// Parser extracts ordered blocks from file bytes.
type Parser interface {
	Parse(ctx context.Context, data []byte) ([]Block, error)
}

var ErrUnsupported = errors.New("unsupported file type")

// Detect checks magic bytes (not the extension) and returns the mime type and parser.
func Detect(filename string, data []byte) (string, Parser, error) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf", PDF{}, nil
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		if zipHas(data, "word/document.xml") {
			return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", DOCX{}, nil
		}
		if zipHas(data, "ppt/presentation.xml") {
			return "application/vnd.openxmlformats-officedocument.presentationml.presentation", PPTX{}, nil
		}
		return "", nil, ErrUnsupported
	case isText(data):
		lower := strings.ToLower(filename)
		if strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".markdown") {
			return "text/markdown", Markdown{}, nil
		}
		if strings.HasSuffix(lower, ".txt") {
			return "text/plain", Text{}, nil
		}
	}
	return "", nil, ErrUnsupported
}

func isText(data []byte) bool {
	return utf8.Valid(data) && !bytes.Contains(data, []byte{0})
}

func zipHas(data []byte, name string) bool {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) > maxDocxEntries {
		return false
	}
	for _, f := range zr.File {
		if f.Name == name {
			return true
		}
	}
	return false
}

// Markdown splits on ATX headings (# ...) and blank-line paragraphs.
type Markdown struct{}

func (Markdown) Parse(_ context.Context, data []byte) ([]Block, error) {
	return markdownBlocks(string(data)), nil
}

func markdownBlocks(s string) []Block {
	var blocks []Block
	var para []string
	inFence := false
	flush := func() {
		if len(para) > 0 {
			blocks = append(blocks, Block{Text: strings.Join(para, "\n")})
			para = nil
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
		}
		if !inFence {
			if lvl, text := atxHeading(trim); lvl > 0 {
				flush()
				blocks = append(blocks, Block{Heading: lvl, Text: text})
				continue
			}
			if trim == "" {
				flush()
				continue
			}
		}
		para = append(para, strings.TrimRight(line, " \t"))
	}
	flush()
	return blocks
}

func atxHeading(line string) (int, string) {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || len(line) <= n || line[n] != ' ' {
		return 0, ""
	}
	return n, strings.TrimSpace(strings.TrimRight(line[n:], "# "))
}

// Text splits plain text into blank-line paragraphs.
type Text struct{}

func (Text) Parse(_ context.Context, data []byte) ([]Block, error) {
	var blocks []Block
	for _, p := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			blocks = append(blocks, Block{Text: p})
		}
	}
	return blocks, nil
}

// DOCX reads word/document.xml; paragraph styles Heading1..6 become headings.
type DOCX struct{}

// Zip-bomb guards: a real document has a few dozen entries and well under 20 MB of body XML.
const (
	maxDocxXML     = 20 << 20
	maxDocxEntries = 2000
)

var ErrTooLarge = errors.New("document expands to too much text")

// capReader fails (instead of silently truncating) once more than max bytes have been read.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > c.left {
		p = p[:c.left+1] // read one extra byte so exceeding the cap is detected
	}
	n, err := c.r.Read(p)
	if int64(n) > c.left {
		return int(c.left), ErrTooLarge
	}
	c.left -= int64(n)
	return n, err
}

func (DOCX) Parse(_ context.Context, data []byte) ([]Block, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("opening docx: %w", err)
	}
	if len(zr.File) > maxDocxEntries {
		return nil, fmt.Errorf("docx has %d entries: %w", len(zr.File), ErrTooLarge)
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("opening document.xml: %w", err)
		}
		defer rc.Close()
		return docxBlocks(&capReader{r: rc, left: maxDocxXML})
	}
	return nil, errors.New("docx has no word/document.xml")
}

func docxBlocks(r io.Reader) ([]Block, error) {
	dec := xml.NewDecoder(r)
	var blocks []Block
	var text strings.Builder
	level, inText := 0, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return blocks, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading docx xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				text.Reset()
				level = 0
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" && strings.HasPrefix(a.Value, "Heading") && len(a.Value) == 8 {
						level = int(a.Value[7] - '0')
					}
				}
			case "t":
				inText = true
			case "tab":
				text.WriteByte(' ')
			case "br":
				text.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if s := strings.TrimSpace(text.String()); s != "" {
					if level < 1 || level > 6 {
						level = 0
					}
					blocks = append(blocks, Block{Heading: level, Text: s})
				}
			}
		}
	}
}

// PDF shells out to pdftotext (poppler-utils); pages are separated by form feeds.
type PDF struct{}

func (PDF) Parse(ctx context.Context, data []byte) ([]Block, error) {
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("pdftotext failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return pdfBlocks(out.String()), nil
}

func pdfBlocks(s string) []Block {
	var blocks []Block
	for i, page := range strings.Split(s, "\f") {
		for _, p := range strings.Split(strings.ReplaceAll(page, "\r\n", "\n"), "\n\n") {
			if p = strings.TrimSpace(p); p != "" {
				blocks = append(blocks, Block{Text: p, Page: i + 1})
			}
		}
	}
	return blocks
}

// PPTX reads the text of every slide (ppt/slides/slideN.xml) in slide-number order; the slide number is the page.
// A title placeholder becomes a level-1 heading. Speaker notes and embedded objects are not read.
type PPTX struct{}

func (PPTX) Parse(_ context.Context, data []byte) ([]Block, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("opening pptx: %w", err)
	}
	if len(zr.File) > maxDocxEntries {
		return nil, fmt.Errorf("pptx has %d entries: %w", len(zr.File), ErrTooLarge)
	}
	slides := map[int]*zip.File{}
	var nums []int
	for _, f := range zr.File {
		var n int
		if _, err := fmt.Sscanf(f.Name, "ppt/slides/slide%d.xml", &n); err == nil && f.Name == fmt.Sprintf("ppt/slides/slide%d.xml", n) {
			slides[n] = f
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	var blocks []Block
	left := int64(maxDocxXML) // one cap for the whole file
	for _, n := range nums {
		rc, err := slides[n].Open()
		if err != nil {
			return nil, fmt.Errorf("opening slide %d: %w", n, err)
		}
		cr := &capReader{r: rc, left: left}
		bs, err := pptxBlocks(cr, n)
		rc.Close()
		if err != nil {
			return nil, err
		}
		left = cr.left
		blocks = append(blocks, bs...)
	}
	return blocks, nil
}

func pptxBlocks(r io.Reader, page int) ([]Block, error) {
	dec := xml.NewDecoder(r)
	var blocks []Block
	var text strings.Builder
	title, inText := false, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return blocks, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading slide %d xml: %w", page, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sp":
				title = false
			case "ph":
				for _, a := range t.Attr {
					if a.Name.Local == "type" && (a.Value == "title" || a.Value == "ctrTitle") {
						title = true
					}
				}
			case "p":
				text.Reset()
			case "t":
				inText = true
			case "br":
				text.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if s := strings.TrimSpace(text.String()); s != "" {
					b := Block{Text: s, Page: page}
					if title {
						b.Heading = 1
					}
					blocks = append(blocks, b)
				}
			}
		}
	}
}
