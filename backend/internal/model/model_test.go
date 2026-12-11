package model

import (
	"strings"
	"testing"
)

func TestFindQuote(t *testing.T) {
	text := "Each vendor has a\n  vendor code,   name,\temail."
	tests := []struct {
		name, quote string
		ok          bool
		want        string
	}{
		{"exact", "vendor code", true, "vendor code"},
		{"whitespace differs", "has a vendor code, name, email", true, "has a\n  vendor code,   name,\temail"},
		{"leading/trailing space in quote", "  name,  ", true, "name,"},
		{"fabricated", "vendors must be approved", false, ""},
		{"case matters", "Vendor Code", false, ""},
		{"empty", "   ", false, ""},
		{"longer than text", text + " more", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e, ok := FindQuote(text, tt.quote)
			if ok != tt.ok {
				t.Fatalf("ok=%v", ok)
			}
			if ok && string([]rune(text)[s:e]) != tt.want {
				t.Fatalf("got %q want %q", string([]rune(text)[s:e]), tt.want)
			}
		})
	}
	if s, e, ok := FindQuote("Zoë ordered  café", "ordered café"); !ok || string([]rune("Zoë ordered  café")[s:e]) != "ordered  café" {
		t.Fatal("unicode offsets must be rune-based")
	}
}

func TestFindQuoteIgnoresMarkdownEmphasis(t *testing.T) {
	text := "## Roles\n- **Admin:** has full access to everything.\n- `Storekeeper`: creates goods_receipts."
	for _, q := range []string{"Admin: has full access to everything.", "**Admin:** has full access", "Storekeeper: creates goodsreceipts"} {
		s, e, ok := FindQuote(text, q)
		if !ok || s >= e {
			t.Errorf("quote %q not found", q)
		}
	}
	if s, e, _ := FindQuote(text, "Admin: has full"); !strings.HasPrefix(string([]rune(text)[s:e]), "Admin:**") {
		t.Errorf("offsets must point into the original text, got %q", string([]rune(text)[s:e]))
	}
	if _, _, ok := FindQuote(text, "Admin has full access"); ok {
		t.Error("a missing colon must not match")
	}
}
