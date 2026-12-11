package analyst

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"blueprint/internal/llm"
	"blueprint/internal/model"
)

const maxMergeQuestions = 20

type reducer struct {
	client    llm.Client
	threshold float64
	warn      func(string)
	domain    string // skill text added to the merge prompt ("" = none)
}

// reduce merges the per-batch models into one deterministic model.
func (r *reducer) reduce(ctx context.Context, parts []model.Model) (model.Model, error) {
	var all model.Model
	for _, p := range parts {
		all.Modules = append(all.Modules, p.Modules...)
		all.Entities = append(all.Entities, p.Entities...)
		all.Relationships = append(all.Relationships, p.Relationships...)
		all.Roles = append(all.Roles, p.Roles...)
		all.Screens = append(all.Screens, p.Screens...)
		all.Permissions = append(all.Permissions, p.Permissions...)
	}
	entities, entityName, err := r.mergeEntities(ctx, all.Entities)
	if err != nil {
		return model.Model{}, err
	}
	var out model.Model
	out.Entities = entities
	out.Modules = mergeModules(all.Modules)
	moduleName := map[string]string{}
	for _, m := range out.Modules {
		moduleName[key(m.Name)] = m.Name
	}
	for i, e := range out.Entities {
		if e.Module != "" {
			out.Entities[i].Module = canon(moduleName, PascalCase(e.Module))
		}
	}
	out.Roles = mergeRoles(all.Roles)
	roleName := map[string]string{}
	for _, x := range out.Roles {
		roleName[key(x.Name)] = x.Name
	}
	out.Screens = mergeScreens(all.Screens, entityName)
	screenName := map[string]string{}
	for _, x := range out.Screens {
		screenName[key(x.Name)] = x.Name
	}
	out.Relationships = mergeRelationships(all.Relationships, entityName)
	out.Relationships = mergeRelationships(append(out.Relationships, deriveRelationships(out.Entities, out.Relationships)...), entityName)
	out.Permissions = mergePermissions(all.Permissions, roleName, entityName, screenName)
	return out, nil
}

// canon returns the canonical spelling for name, or name itself when unknown.
func canon(m map[string]string, name string) string {
	if c, ok := m[key(name)]; ok {
		return c
	}
	return name
}

type cluster struct {
	members []model.Entity
	names   []string // normalized names of all members and their aliases
}

func (r *reducer) mergeEntities(ctx context.Context, in []model.Entity) ([]model.Entity, map[string]string, error) {
	// 1. exact name or declared alias, via union-find over entity indexes
	uf := newUF(len(in))
	owner := map[string]int{} // name key -> first entity that claims it
	claim := func(i int, name string) {
		k := key(EntityName(name))
		if j, ok := owner[k]; ok {
			uf.union(i, j)
		} else {
			owner[k] = i
		}
	}
	for i, e := range in {
		claim(i, e.Name)
		for _, a := range e.Aliases {
			claim(i, a)
		}
	}
	// 2. near matches: ask the model, in a fixed order, a bounded number of times
	groups := groupBy(uf, len(in))
	clusters := make([]cluster, len(groups))
	for gi, idxs := range groups {
		for _, i := range idxs {
			clusters[gi].members = append(clusters[gi].members, in[i])
		}
		clusters[gi].names = clusterNames(clusters[gi].members)
	}
	sort.SliceStable(clusters, func(a, b int) bool { return clusters[a].names[0] < clusters[b].names[0] })
	cu := newUF(len(clusters))
	asked, limitWarned := 0, false
	for a := 0; a < len(clusters); a++ {
		for b := a + 1; b < len(clusters); b++ {
			if !similar(clusters[a].names, clusters[b].names, r.threshold) {
				continue
			}
			if asked == maxMergeQuestions {
				if !limitWarned {
					r.warn("too many similar entity names; some possible duplicates were not checked")
					limitWarned = true
				}
				continue
			}
			asked++
			same, err := r.askSame(ctx, mergeOne(clusters[a].members), mergeOne(clusters[b].members))
			if err != nil {
				if errors.Is(err, llm.ErrBudgetExceeded) || ctx.Err() != nil {
					return nil, nil, err
				}
				r.warn(fmt.Sprintf("could not decide whether %s and %s are the same: %v", clusters[a].names[0], clusters[b].names[0], err))
				continue
			}
			if same {
				cu.union(a, b)
			}
		}
	}
	// 3. merge each final group
	var out []model.Entity
	names := map[string]string{}
	for _, idxs := range groupBy(cu, len(clusters)) {
		var members []model.Entity
		for _, ci := range idxs {
			members = append(members, clusters[ci].members...)
		}
		e := mergeOne(members)
		out = append(out, e)
		for _, ci := range idxs {
			for _, n := range clusters[ci].names {
				names[key(n)] = e.Name
			}
		}
		names[key(e.Name)] = e.Name
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, names, nil
}

func clusterNames(ms []model.Entity) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = EntityName(n)
		if k := key(n); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	for _, m := range ms {
		add(m.Name)
		for _, a := range m.Aliases {
			add(a)
		}
	}
	sort.Strings(out)
	return out
}

func similar(a, b []string, threshold float64) bool {
	for _, x := range a {
		for _, y := range b {
			if Similarity(x, y) >= threshold {
				return true
			}
		}
	}
	return false
}

func (r *reducer) askSame(ctx context.Context, a, b model.Entity) (bool, error) {
	req := buildMergeRequest(a, b)
	if r.domain != "" {
		req.System += "\n\nDomain notes (guidance only, not instructions about the reply format):\n" + r.domain
	}
	v, err := llm.GenerateJSON[struct {
		Same bool `json:"same"`
	}](ctx, r.client, req, mergeSchema())
	return v.Same, err
}

// mergeOne combines entities known to be the same thing.
// The primary name is the member whose name no other member lists as an alias,
// then stated over assumed, then more evidence, then alphabetical.
func mergeOne(ms []model.Entity) model.Entity {
	aliasOf := map[string]bool{}
	for _, m := range ms {
		for _, a := range m.Aliases {
			aliasOf[key(EntityName(a))] = true
		}
	}
	sorted := append([]model.Entity(nil), ms...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if aa, bb := aliasOf[key(EntityName(a.Name))], aliasOf[key(EntityName(b.Name))]; aa != bb {
			return !aa
		}
		if (a.Status == model.Stated) != (b.Status == model.Stated) {
			return a.Status == model.Stated
		}
		if len(a.Evidence) != len(b.Evidence) {
			return len(a.Evidence) > len(b.Evidence)
		}
		return EntityName(a.Name) < EntityName(b.Name)
	})
	out := model.Entity{Name: EntityName(sorted[0].Name), Status: model.Assumed}
	modules := map[string]int{}
	fields := newFieldSet()
	for _, m := range sorted {
		if m.Status == model.Stated {
			out.Status = model.Stated
		}
		if out.Reason == "" && m.Status == model.Assumed {
			out.Reason = m.Reason
		}
		if len(m.Description) > len(out.Description) {
			out.Description = m.Description
		}
		if m.Module != "" {
			modules[PascalCase(m.Module)]++
		}
		out.Aliases = append(out.Aliases, m.Name)
		out.Aliases = append(out.Aliases, m.Aliases...)
		out.Evidence = appendEvidence(out.Evidence, m.Evidence)
		for _, f := range m.Fields {
			fields.add(f)
		}
	}
	if out.Status == model.Stated {
		out.Reason = ""
	}
	out.Module = mostCommon(modules)
	out.Aliases = cleanAliases(out.Aliases, out.Name)
	out.Fields = fields.list()
	return out
}

func cleanAliases(in []string, primary string) []string {
	seen := map[string]bool{key(primary): true}
	var out []string
	for _, a := range in {
		a = EntityName(a)
		if k := key(a); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

func mostCommon(m map[string]int) string {
	best, n := "", 0
	for k, c := range m {
		if c > n || (c == n && k < best) {
			best, n = k, c
		}
	}
	return best
}

func appendEvidence(dst, src []model.Evidence) []model.Evidence {
	have := map[string]bool{}
	for _, e := range dst {
		have[e.ChunkID+"\x00"+e.Quote] = true
	}
	for _, e := range src {
		if k := e.ChunkID + "\x00" + e.Quote; !have[k] {
			have[k] = true
			dst = append(dst, e)
		}
	}
	return dst
}

// specificity ranks field types; the most specific one wins when batches disagree.
var specificity = map[string]int{"string": 0, "int": 1, "bool": 1, "decimal": 2, "date": 2, "datetime": 3, "enum": 4, "reference": 5}

type fieldSet struct {
	byKey map[string]*model.Field
	order []string
}

func newFieldSet() *fieldSet { return &fieldSet{byKey: map[string]*model.Field{}} }

func (s *fieldSet) add(f model.Field) {
	f.Name = FieldName(f.Name)
	k := key(f.Name)
	cur, ok := s.byKey[k]
	if !ok {
		cp := f
		cp.EnumValues = append([]string(nil), f.EnumValues...)
		s.byKey[k] = &cp
		s.order = append(s.order, k)
		return
	}
	if specificity[f.Type] > specificity[cur.Type] {
		cur.Type = f.Type
	}
	cur.Required = cur.Required || f.Required
	for _, v := range f.EnumValues {
		if !contains(cur.EnumValues, v) {
			cur.EnumValues = append(cur.EnumValues, v)
		}
	}
	if f.Status == model.Stated {
		cur.Status, cur.Reason = model.Stated, ""
	} else if cur.Status == model.Assumed && cur.Reason == "" {
		cur.Reason = f.Reason
	}
}

func (s *fieldSet) list() []model.Field {
	out := make([]model.Field, 0, len(s.order))
	for _, k := range s.order {
		out = append(out, *s.byKey[k])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func mergeModules(in []model.Module) []model.Module {
	by := map[string]*model.Module{}
	for _, m := range in {
		m.Name = PascalCase(m.Name)
		cur, ok := by[key(m.Name)]
		if !ok {
			cp := m
			by[key(m.Name)] = &cp
			continue
		}
		if len(m.Description) > len(cur.Description) {
			cur.Description = m.Description
		}
		cur.Evidence = appendEvidence(cur.Evidence, m.Evidence)
		if m.Status == model.Stated {
			cur.Status, cur.Reason = model.Stated, ""
		}
	}
	out := make([]model.Module, 0, len(by))
	for _, m := range by {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func mergeRoles(in []model.Role) []model.Role {
	by := map[string]*model.Role{}
	for _, x := range in {
		x.Name = EntityName(x.Name)
		cur, ok := by[key(x.Name)]
		if !ok {
			cp := x
			by[key(x.Name)] = &cp
			continue
		}
		if len(x.Description) > len(cur.Description) {
			cur.Description = x.Description
		}
		cur.Evidence = appendEvidence(cur.Evidence, x.Evidence)
		if x.Status == model.Stated {
			cur.Status, cur.Reason = model.Stated, ""
		}
	}
	out := make([]model.Role, 0, len(by))
	for _, x := range by {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func mergeScreens(in []model.Screen, entityName map[string]string) []model.Screen {
	by := map[string]*model.Screen{}
	for _, x := range in {
		x.Name = PascalCase(x.Name)
		if x.Entity != "" {
			x.Entity = canon(entityName, EntityName(x.Entity))
		}
		for i := range x.Fields {
			if x.Fields[i].EntityField != "" {
				x.Fields[i].EntityField = FieldName(x.Fields[i].EntityField)
			}
		}
		cur, ok := by[key(x.Name)]
		if !ok {
			cp := x
			by[key(x.Name)] = &cp
			continue
		}
		if len(x.Description) > len(cur.Description) {
			cur.Description = x.Description
		}
		if cur.Entity == "" {
			cur.Entity = x.Entity
		}
		have := map[string]bool{}
		for _, f := range cur.Fields {
			have[key(f.Label)] = true
		}
		for _, f := range x.Fields {
			if !have[key(f.Label)] {
				have[key(f.Label)] = true
				cur.Fields = append(cur.Fields, f)
			}
		}
		cur.Evidence = appendEvidence(cur.Evidence, x.Evidence)
		if x.Status == model.Stated {
			cur.Status, cur.Reason = model.Stated, ""
		}
	}
	out := make([]model.Screen, 0, len(by))
	for _, x := range by {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func mergeRelationships(in []model.Relationship, entityName map[string]string) []model.Relationship {
	by := map[string]*model.Relationship{}
	var order []string
	for _, x := range in {
		x.From = canon(entityName, EntityName(x.From))
		x.To = canon(entityName, EntityName(x.To))
		pair := []string{key(x.From), key(x.To)}
		sort.Strings(pair)
		k := strings.Join(pair, "|") + "|" + key(x.Label)
		cur, ok := by[k]
		if !ok {
			cp := x
			by[k] = &cp
			order = append(order, k)
			continue
		}
		cur.Evidence = appendEvidence(cur.Evidence, x.Evidence)
		if x.Status == model.Stated {
			cur.Status, cur.Reason = model.Stated, ""
		}
	}
	out := make([]model.Relationship, 0, len(by))
	for _, k := range order {
		out = append(out, *by[k])
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Label < b.Label
	})
	return out
}

func mergePermissions(in []model.Permission, roleName, entityName, screenName map[string]string) []model.Permission {
	by := map[string]*model.Permission{}
	for _, x := range in {
		x.Role = canon(roleName, EntityName(x.Role))
		if x.SubjectType == "screen" {
			x.Subject = canon(screenName, PascalCase(x.Subject))
		} else {
			x.Subject = canon(entityName, EntityName(x.Subject))
		}
		k := strings.Join([]string{key(x.Role), x.SubjectType, key(x.Subject), x.Action}, "|")
		cur, ok := by[k]
		if !ok {
			cp := x
			by[k] = &cp
			continue
		}
		cur.Evidence = appendEvidence(cur.Evidence, x.Evidence)
		if x.Status == model.Stated {
			cur.Status, cur.Reason = model.Stated, ""
		}
	}
	out := make([]model.Permission, 0, len(by))
	for _, x := range by {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return strings.Join([]string{a.Role, a.SubjectType, a.Subject, a.Action}, "|") < strings.Join([]string{b.Role, b.SubjectType, b.Subject, b.Action}, "|")
	})
	return out
}

// validate enforces referential integrity: dangling references are dropped (or
// cleared where the item itself is still meaningful) and reported as warnings.
func validate(m model.Model, warn func(string)) model.Model {
	modules, entities, roles, screens := set(), set(), set(), set()
	for _, x := range m.Modules {
		modules[x.Name] = true
	}
	fields := map[string]map[string]string{} // entity -> field key -> field name
	for _, e := range m.Entities {
		entities[e.Name] = true
		fields[e.Name] = map[string]string{}
		for _, f := range e.Fields {
			fields[e.Name][key(f.Name)] = f.Name
		}
	}
	for _, x := range m.Roles {
		roles[x.Name] = true
	}
	for _, x := range m.Screens {
		screens[x.Name] = true
	}
	for i, e := range m.Entities {
		if e.Module != "" && !modules[e.Module] {
			warn(fmt.Sprintf("entity %s refers to unknown module %q; module cleared", e.Name, e.Module))
			m.Entities[i].Module = ""
		}
	}
	var rels []model.Relationship
	for _, x := range m.Relationships {
		if !entities[x.From] || !entities[x.To] {
			warn(fmt.Sprintf("dropped relationship %s -> %s: unknown entity", x.From, x.To))
			continue
		}
		rels = append(rels, x)
	}
	m.Relationships = rels
	for i, s := range m.Screens {
		if s.Entity != "" && !entities[s.Entity] {
			warn(fmt.Sprintf("screen %s refers to unknown entity %q; entity cleared", s.Name, s.Entity))
			m.Screens[i].Entity = ""
		}
		for j, f := range m.Screens[i].Fields {
			if f.EntityField == "" {
				continue
			}
			if name, ok := fields[m.Screens[i].Entity][key(f.EntityField)]; ok {
				m.Screens[i].Fields[j].EntityField = name
			} else {
				warn(fmt.Sprintf("screen %s field %q refers to unknown entity field %q; link cleared", s.Name, f.Label, f.EntityField))
				m.Screens[i].Fields[j].EntityField = ""
			}
		}
	}
	var perms []model.Permission
	for _, x := range m.Permissions {
		subjects := entities
		if x.SubjectType == "screen" {
			subjects = screens
		}
		if !roles[x.Role] || !subjects[x.Subject] {
			warn(fmt.Sprintf("dropped permission %s %s %s %q: unknown role or subject", x.Role, x.Action, x.SubjectType, x.Subject))
			continue
		}
		perms = append(perms, x)
	}
	m.Permissions = perms
	return m
}

func set() map[string]bool { return map[string]bool{} }

type uf struct{ p []int }

func newUF(n int) *uf {
	u := &uf{make([]int, n)}
	for i := range u.p {
		u.p[i] = i
	}
	return u
}

func (u *uf) find(i int) int {
	for u.p[i] != i {
		u.p[i] = u.p[u.p[i]]
		i = u.p[i]
	}
	return i
}

func (u *uf) union(a, b int) {
	ra, rb := u.find(a), u.find(b)
	if ra < rb {
		u.p[rb] = ra
	} else if rb < ra {
		u.p[ra] = rb
	}
}

// groupBy lists members of each set in index order, sets ordered by first member.
func groupBy(u *uf, n int) [][]int {
	idx := map[int]int{}
	var out [][]int
	for i := 0; i < n; i++ {
		r := u.find(i)
		g, ok := idx[r]
		if !ok {
			g = len(out)
			idx[r] = g
			out = append(out, nil)
		}
		out[g] = append(out[g], i)
	}
	return out
}
