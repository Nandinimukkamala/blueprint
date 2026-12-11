package analyst

import (
	"strings"
	"unicode"
)

// words splits "Purchase Orders", "purchase_order", "PurchaseOrderLine" and "POLine" into words.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = nil
		}
	}
	r := []rune(s)
	for i, c := range r {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(c) {
			prev := r[i-1]
			nextLower := i+1 < len(r) && unicode.IsLower(r[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, c)
	}
	flush()
	return out
}

// singular drops a plural ending from a single word (English rules only).
// shortcut: handles regular plurals only (no "people", "data"); extend if a real document needs it.
func singular(w string) string {
	l := strings.ToLower(w)
	switch {
	case len(l) > 4 && strings.HasSuffix(l, "ies"):
		return w[:len(w)-3] + "y"
	case len(l) > 4 && (strings.HasSuffix(l, "sses") || strings.HasSuffix(l, "xes") || strings.HasSuffix(l, "zes") ||
		strings.HasSuffix(l, "ches") || strings.HasSuffix(l, "shes")):
		return w[:len(w)-2]
	case len(l) > 3 && strings.HasSuffix(l, "s") && !strings.HasSuffix(l, "ss") && !strings.HasSuffix(l, "us") && !strings.HasSuffix(l, "is"):
		return w[:len(w)-1]
	}
	return w
}

func titleWord(w string) string {
	if len(w) <= 3 && w == strings.ToUpper(w) { // keep short acronyms: PO, ID
		return w
	}
	r := []rune(strings.ToLower(w))
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func pascal(ws []string) string {
	var b strings.Builder
	for _, w := range ws {
		b.WriteString(titleWord(w))
	}
	return b.String()
}

// PascalCase formats a name like "purchase order list" as PurchaseOrderList.
func PascalCase(s string) string { return pascal(words(s)) }

// EntityName formats a name as singular PascalCase ("Purchase Orders" -> PurchaseOrder).
func EntityName(s string) string {
	ws := words(s)
	if len(ws) > 0 {
		ws[len(ws)-1] = singular(ws[len(ws)-1])
	}
	return pascal(ws)
}

// FieldName formats a name as lowerCamelCase ("Vendor Code" -> vendorCode).
func FieldName(s string) string {
	ws := words(s)
	for i, w := range ws {
		if i == 0 {
			ws[i] = strings.ToLower(w)
		} else {
			ws[i] = titleWord(w)
		}
	}
	return strings.Join(ws, "")
}

// key reduces a name to lowercase letters and digits for comparisons.
func key(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func trigrams(s string) map[string]struct{} {
	r := []rune(s)
	out := map[string]struct{}{}
	if len(r) < 3 {
		out[s] = struct{}{}
		return out
	}
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = struct{}{}
	}
	return out
}

// Similarity is the Jaccard index of the character trigrams of two names (0..1).
func Similarity(a, b string) float64 {
	ka, kb := key(a), key(b)
	if ka == "" || kb == "" {
		return 0
	}
	ta, tb := trigrams(ka), trigrams(kb)
	inter := 0
	for t := range ta {
		if _, ok := tb[t]; ok {
			inter++
		}
	}
	union := len(ta) + len(tb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
