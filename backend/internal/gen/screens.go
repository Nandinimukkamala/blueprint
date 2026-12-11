package gen

import "strings"

// IsAdmin reports whether a role has full access by design (named Admin/Administrator, or
// described as "has full access"). Such roles are treated as able to view and change everything.
func IsAdmin(r Role) bool {
	n := strings.ToLower(strings.TrimSpace(r.Name))
	if n == "admin" || n == "administrator" {
		return true
	}
	// shortcut: only the positive phrase "has full access" counts; any negation anywhere in the
	// description disqualifies it, so free text cannot silently switch findings off.
	d := strings.ToLower(r.Description)
	for _, neg := range []string{" not ", "n't", "cannot", " no ", "never", "without"} {
		if strings.Contains(" "+d+" ", neg) {
			return false
		}
	}
	return strings.Contains(d, "has full access")
}

// ScreenViewers lists the roles that can view a screen: roles holding a view permission on it,
// plus admin roles (full access by design). Names are sorted.
func ScreenViewers(m Model, screen string) []string {
	set := map[string]bool{}
	for _, p := range m.Permissions {
		if p.SubjectType == "screen" && p.Subject == screen && p.Action == "view" {
			set[p.Role] = true
		}
	}
	for _, r := range m.Roles {
		if IsAdmin(r) {
			set[r.Name] = true
		}
	}
	return sortedKeys(set)
}

// ScreenRow is one entry of the screen list artifact.
type ScreenRow struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Entity   string   `json:"entity"`
	Module   string   `json:"module"`
	Status   string   `json:"status"`
	Roles    []string `json:"roles"`
	Evidence []string `json:"evidence"`
}

// ScreenList is the table of screens with the roles that can view each one.
func ScreenList(m Model) []ScreenRow {
	out := []ScreenRow{}
	for _, s := range m.Screens {
		out = append(out, ScreenRow{s.Name, s.Kind, s.Entity, s.Module, s.Status, ScreenViewers(m, s.Name), evidenceIDs(s.Evidence)})
	}
	return out
}
