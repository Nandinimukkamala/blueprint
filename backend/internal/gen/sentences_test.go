package gen

import "testing"

func TestUncoveredNormative(t *testing.T) {
	text := "Vendors supply items. Prices and amounts must not be visible to the Storekeeper. A buyer can approve orders up to 5000.\n- Admin has full access\nScan the page."
	rs := []rune(text)
	at := func(sub string) Span { // rune span of sub
		for i := range rs {
			if len(string(rs[i:])) >= len(sub) && string(rs[i:i+len([]rune(sub))]) == sub {
				return Span{i, i + len([]rune(sub))}
			}
		}
		t.Fatalf("%q not found", sub)
		return Span{}
	}
	text1 := func(spans []Span) (out []string) {
		for _, s := range spans {
			out = append(out, string(rs[s.Start:s.End]))
		}
		return
	}
	got := text1(UncoveredNormative(text, nil))
	want := []string{"Prices and amounts must not be visible to the Storekeeper.", "A buyer can approve orders up to 5000."}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] { // "Scan" must not match "can"; "Admin has full access" has no cue
		t.Fatalf("got %q", got)
	}
	// a quote inside the first sentence covers it
	got = text1(UncoveredNormative(text, []Span{at("must not be visible")}))
	if len(got) != 1 || got[0] != want[1] {
		t.Fatalf("after covering: %q", got)
	}
}
