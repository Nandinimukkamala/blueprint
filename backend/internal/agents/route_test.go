package agents

import "testing"

func TestRoute(t *testing.T) {
	for _, c := range []struct{ q, lens, item, want string }{
		{"Show me the PO form", "", "", "frontend"},
		{"how many entities are there?", "", "", "backend"},
		{"Which entities are in each module", "", "", "architecture"}, // 1 backend hit vs 1 architecture hit: tie, no lens -> alphabetical first
		{"Who can approve a purchase order?", "", "", "security"},
		{"draw the module diagram", "", "", "architecture"},
		{"what are the security risks and permissions", "data", "", "security"}, // keywords beat the lens
		{"tell me something", "screen", "", "frontend"},                         // no hits: lens
		{"tell me something", "", "role:Storekeeper", "security"},               // no lens: item type
		{"tell me something", "", "", "backend"},                                // nothing at all: default
		{"entity form", "screen", "", "frontend"},                               // tie broken by lens
		{"entity form", "risks", "entity:Vendor", "backend"},                    // lens agent not tied -> item type
		{"entity form", "risks", "", "backend"},                                 // neither tied: alphabetical
	} {
		if got := Route(c.q, c.lens, c.item); got != c.want {
			t.Errorf("Route(%q,%q,%q) = %s, want %s", c.q, c.lens, c.item, got, c.want)
		}
	}
}
