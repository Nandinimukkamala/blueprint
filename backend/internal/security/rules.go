package security

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"blueprint/internal/gen"
)

func evOf(ev []gen.Evidence) []Evidence {
	out := []Evidence{}
	for i, e := range ev {
		if i == 3 {
			break
		}
		out = append(out, Evidence{EvidenceID: e.ID, ChunkID: e.ChunkID, Quote: e.Quote})
	}
	return out
}

// wordsOf splits "taxRegistrationNumber" / "tax_id" into lower-case words.
func wordsOf(s string) []string {
	var out []string
	for _, part := range regexp.MustCompile(`[^A-Za-z0-9]+`).Split(s, -1) {
		var cur []rune
		rs := []rune(part)
		for i, r := range rs {
			up := r >= 'A' && r <= 'Z'
			if up && len(cur) > 0 && (!(rs[i-1] >= 'A' && rs[i-1] <= 'Z') || (i+1 < len(rs) && rs[i+1] >= 'a' && rs[i+1] <= 'z')) {
				out = append(out, strings.ToLower(string(cur)))
				cur = nil
			}
			cur = append(cur, r)
		}
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
		}
	}
	return out
}

func has(ws []string, any ...string) bool {
	for _, w := range ws {
		for _, a := range any {
			if w == a {
				return true
			}
		}
	}
	return false
}

func isWrite(a string) bool { return a == "create" || a == "edit" || a == "delete" }

// Rules runs R1-R8 over the model and the documents. It is deterministic.
func Rules(ctx context.Context, m gen.Model, docs Docs) ([]Finding, error) {
	var fs []Finding
	fs = append(fs, r1ScreensViewable(m)...)
	fs = append(fs, r2WritableByEveryone(m)...)
	fs = append(fs, r3SensitiveFields(m)...)
	fs = append(fs, r4AuditTrail(m)...)
	fs = append(fs, r5SegregationOfDuties(m)...)
	fs = append(fs, r6RolesWithoutPermissions(m)...)
	r7, err := r7AuthDocumented(ctx, docs)
	if err != nil {
		return nil, err
	}
	fs = append(fs, r7...)
	r8, err := r8Restrictions(ctx, m, docs)
	if err != nil {
		return nil, err
	}
	return append(fs, r8...), nil
}

func r1ScreensViewable(m gen.Model) []Finding {
	var out []Finding
	for _, s := range m.Screens {
		if len(gen.ScreenViewers(m, s.Name)) == 0 {
			out = append(out, Finding{"R1", "medium", "screen", s.ID, s.Name,
				fmt.Sprintf("No role is allowed to view the screen %s.", s.Name),
				"Document which roles may open this screen, or remove the screen.", evOf(s.Evidence)})
		}
	}
	return out
}

func r2WritableByEveryone(m gen.Model) []Finding {
	var normal []string
	for _, r := range m.Roles {
		if !gen.IsAdmin(r) {
			normal = append(normal, r.Name)
		}
	}
	if len(normal) < 2 {
		return nil
	}
	var out []Finding
	for _, e := range m.Entities {
		writers := map[string]bool{}
		for _, p := range m.Permissions {
			if p.SubjectType == "entity" && p.Subject == e.Name && isWrite(p.Action) {
				writers[p.Role] = true
			}
		}
		all := true
		for _, r := range normal {
			all = all && writers[r]
		}
		if all {
			out = append(out, Finding{"R2", "medium", "entity", e.ID, e.Name,
				fmt.Sprintf("Every role can create, change or delete %s.", e.Name),
				"Restrict write access to the roles that need it (least privilege).", evOf(e.Evidence)})
		}
	}
	return out
}

func sensitive(field string) (kind, severity string, ok bool) {
	ws := wordsOf(field)
	switch {
	case has(ws, "password", "passcode", "secret"):
		return "credential", "high", true
	case has(ws, "salary", "wage", "bank", "iban", "ssn", "passport") ||
		(has(ws, "tax") && has(ws, "id", "number", "registration", "reg", "code", "no")) ||
		(has(ws, "account") && has(ws, "number", "no")):
		return "financial or identity data", "medium", true
	case has(ws, "email", "phone", "mobile", "address"):
		return "personal contact data", "low", true
	}
	return "", "", false
}

func r3SensitiveFields(m gen.Model) []Finding {
	var out []Finding
	for _, e := range m.Entities {
		for _, f := range e.Fields {
			kind, sev, ok := sensitive(f.Name)
			if !ok {
				continue
			}
			out = append(out, Finding{"R3", sev, "field", f.ID, e.Name + "." + f.Name,
				fmt.Sprintf("%s.%s looks like %s.", e.Name, f.Name, kind),
				"Review who may see and change this field; consider masking, encryption at rest and an access log.", evOf(e.Evidence)})
		}
	}
	return out
}

func r4AuditTrail(m gen.Model) []Finding {
	var out []Finding
	for _, e := range m.Entities {
		status, amountOrDate, createdBy := false, false, false
		for _, f := range e.Fields {
			ws := wordsOf(f.Name)
			status = status || has(ws, "status", "state")
			amountOrDate = amountOrDate || f.Type == "decimal" && has(ws, "amount", "total", "price") || f.Type == "date" || f.Type == "datetime"
			createdBy = createdBy || (has(ws, "created", "approved", "updated") && has(ws, "by"))
		}
		if !status || !amountOrDate || createdBy {
			continue
		}
		logged := false
		for _, r := range m.Relationships {
			other := ""
			if r.From == e.Name {
				other = r.To
			} else if r.To == e.Name {
				other = r.From
			}
			logged = logged || has(wordsOf(other), "log", "audit", "history", "approval", "event")
		}
		if logged {
			continue
		}
		out = append(out, Finding{"R4", "medium", "entity", e.ID, e.Name,
			fmt.Sprintf("%s has a status and amounts or dates but no audit fields (who created or approved it) and no audit or approval record.", e.Name),
			"Add created_by/created_at fields and an audit trail or approval log for changes of status.", evOf(e.Evidence)})
	}
	return out
}

func r5SegregationOfDuties(m gen.Model) []Finding {
	admin := map[string]bool{}
	for _, r := range m.Roles {
		admin[r.Name] = gen.IsAdmin(r)
	}
	type key struct{ role, entity string }
	acts := map[key]map[string]bool{}
	var order []key
	ids := map[string]string{}
	ev := map[string][]gen.Evidence{}
	for _, e := range m.Entities {
		ids[e.Name], ev[e.Name] = e.ID, e.Evidence
	}
	for _, p := range m.Permissions {
		if p.SubjectType != "entity" || admin[p.Role] {
			continue
		}
		k := key{p.Role, p.Subject}
		if acts[k] == nil {
			acts[k] = map[string]bool{}
			order = append(order, k)
		}
		acts[k][p.Action] = true
		if p.Action == "approve" && len(p.Evidence) > 0 {
			ev[p.Subject] = p.Evidence
		}
	}
	var out []Finding
	for _, k := range order { // permissions arrive sorted; Build sorts the findings anyway
		if acts[k]["create"] && acts[k]["approve"] {
			out = append(out, Finding{"R5", "high", "entity", ids[k.entity], k.entity,
				fmt.Sprintf("The role %s can both create and approve %s (no segregation of duties).", k.role, k.entity),
				"Let a different role approve than the one that creates, or document a compensating control.", evOf(ev[k.entity])})
		}
	}
	return out
}

func r6RolesWithoutPermissions(m gen.Model) []Finding {
	has := map[string]bool{}
	for _, p := range m.Permissions {
		has[p.Role] = true
	}
	var out []Finding
	for _, r := range m.Roles {
		if has[r.Name] || gen.IsAdmin(r) {
			continue
		}
		out = append(out, Finding{"R6", "low", "role", r.ID, r.Name,
			fmt.Sprintf("The role %s is described in the documents but has no permissions in the model.", r.Name),
			"State what this role may view and do, or remove the role.", []Evidence{}})
	}
	return out
}

const authQuery = `password OR authentication OR login OR "sign in" OR session OR sso OR mfa OR "two-factor"`

func r7AuthDocumented(ctx context.Context, docs Docs) ([]Finding, error) {
	hits, err := docs.Search(ctx, authQuery, 3)
	if err != nil {
		return nil, fmt.Errorf("searching documents for authentication rules: %w", err)
	}
	if len(hits) > 0 {
		return nil, nil
	}
	return []Finding{{"R7", "medium", "project", "", "Authentication",
		"The documents say nothing about authentication, passwords or sessions.",
		"Document how users sign in, password and session rules, and whether multi-factor authentication is required.", []Evidence{}}}, nil
}
