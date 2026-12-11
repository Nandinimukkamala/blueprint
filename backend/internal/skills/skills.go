// Package skills loads the instruction packs agents can load on demand (spec 09).
// Skills ship inside the binary; they are never uploaded by users.
package skills

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"unicode/utf8"
)

//go:embed files/*.md
var files embed.FS

const MaxBody = 4000

// ValidAgents are the names a skill's `agents:` list may use.
var ValidAgents = map[string]bool{"analyst": true, "backend": true, "frontend": true, "architecture": true, "security": true}

type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Agents      []string `json:"agents"`
	Body        string   `json:"-"`
}

// Set is a validated, immutable collection of skills. A nil *Set has no skills (SKILLS=off).
type Set struct{ byName map[string]Skill }

// Default loads the embedded skills; it fails with every problem found.
func Default() (*Set, error) { return Load(files, "files") }

// Load parses and validates every .md file in dir.
func Load(fsys fs.FS, dir string) (*Set, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("reading skills: %w", err)
	}
	s := &Set{byName: map[string]Skill{}}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := fs.ReadFile(fsys, dir+"/"+e.Name())
		if err != nil {
			errs = append(errs, fmt.Errorf("skill %s: %w", e.Name(), err))
			continue
		}
		sk, err := parse(string(b))
		if err == nil && s.byName[sk.Name].Name != "" {
			err = fmt.Errorf("duplicate skill name %q", sk.Name)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("skill %s: %w", e.Name(), err))
			continue
		}
		s.byName[sk.Name] = sk
	}
	return s, errors.Join(errs...)
}

func parse(text string) (Skill, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return Skill{}, errors.New("missing frontmatter (file must start with ---)")
	}
	head, body, ok := strings.Cut(rest, "\n---")
	if !ok {
		return Skill{}, errors.New("frontmatter is not closed with ---")
	}
	var sk Skill
	for _, line := range strings.Split(head, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if i := strings.Index(v, " #"); i >= 0 { // inline comment
			v = v[:i]
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "name":
			sk.Name = v
		case "description":
			sk.Description = v
		case "agents":
			for _, a := range strings.Split(strings.Trim(v, "[]"), ",") {
				if a = strings.TrimSpace(a); a != "" {
					sk.Agents = append(sk.Agents, a)
				}
			}
		}
	}
	sk.Body = strings.TrimSpace(strings.TrimPrefix(body, "\n"))
	switch {
	case sk.Name == "":
		return sk, errors.New("missing name")
	case sk.Description == "":
		return sk, errors.New("missing description")
	case len(sk.Agents) == 0:
		return sk, errors.New("missing agents")
	case sk.Body == "":
		return sk, errors.New("empty body")
	case utf8.RuneCountInString(sk.Body) > MaxBody:
		return sk, fmt.Errorf("body is %d characters, the limit is %d", utf8.RuneCountInString(sk.Body), MaxBody)
	}
	for _, a := range sk.Agents {
		if !ValidAgents[a] {
			return sk, fmt.Errorf("unknown agent %q", a)
		}
	}
	return sk, nil
}

// Allowed reports whether the agent may load the named skill.
func (s *Set) Get(agent, name string) (Skill, bool) {
	if s == nil {
		return Skill{}, false
	}
	sk, ok := s.byName[name]
	if !ok {
		return Skill{}, false
	}
	for _, a := range sk.Agents {
		if a == agent {
			return sk, true
		}
	}
	return Skill{}, false
}

// List returns all skills sorted by name.
func (s *Set) List() []Skill {
	if s == nil {
		return []Skill{}
	}
	out := make([]Skill, 0, len(s.byName))
	for _, sk := range s.byName {
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// For returns the skills the agent may load.
func (s *Set) For(agent string) []Skill {
	var out []Skill
	for _, sk := range s.List() {
		if _, ok := s.Get(agent, sk.Name); ok {
			out = append(out, sk)
		}
	}
	return out
}

// Index is the prompt section listing the agent's skills ("" when it has none).
func (s *Set) Index(agent string) string {
	list := s.For(agent)
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Available skills (call load_skill with a name to read one; at most 2 per run):")
	for _, sk := range list {
		b.WriteString("\n- " + sk.Name + ": " + sk.Description)
	}
	return b.String()
}

// Domain returns the body of a skill for the analyst, but only when text contains one
// of the keywords (a code decision, not an LLM one).
func (s *Set) Domain(name string, keywords []string, text string) string {
	sk, ok := s.Get("analyst", name)
	if !ok {
		return ""
	}
	low := strings.ToLower(text)
	for _, k := range keywords {
		if strings.Contains(low, k) {
			return sk.Body
		}
	}
	return ""
}
