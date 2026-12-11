package gen

import (
	"fmt"
	"sort"
	"strings"
)

// Node is one folder or file in a generated tree.
type Node struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"` // dir | file
	Children []*Node `json:"children,omitempty"`
}

func (n *Node) child(name, typ string) *Node {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	c := &Node{Name: name, Type: typ}
	n.Children = append(n.Children, c)
	return c
}

func (n *Node) add(path string) {
	cur := n
	parts := strings.Split(path, "/")
	for i, p := range parts {
		typ := "dir"
		if i == len(parts)-1 {
			typ = "file"
		}
		cur = cur.child(p, typ)
	}
}

func (n *Node) sort() {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Type != b.Type {
			return a.Type == "dir"
		}
		return a.Name < b.Name
	})
	for _, c := range n.Children {
		c.sort()
	}
}

// Text renders the tree like `tree` does.
func (n *Node) Text() string {
	var b strings.Builder
	b.WriteString(n.Name + "/\n")
	var walk func(*Node, string)
	walk = func(p *Node, prefix string) {
		for i, c := range p.Children {
			branch, next := "├── ", "│   "
			if i == len(p.Children)-1 {
				branch, next = "└── ", "    "
			}
			name := c.Name
			if c.Type == "dir" {
				name += "/"
			}
			b.WriteString(prefix + branch + name + "\n")
			walk(c, prefix+next)
		}
	}
	walk(n, "")
	return b.String()
}

func pkgName(s string) string {
	p := strings.Join(words(s), "")
	if p == "" {
		return "core"
	}
	if p[0] >= '0' && p[0] <= '9' {
		p = "m" + p
	}
	return p
}

func pascal(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	if b.Len() == 0 {
		return "Entity"
	}
	return b.String()
}

// Stacks is the list of supported folder-tree targets.
var Stacks = []string{"go", "spring_boot"}

// FolderTree builds the project layout for a stack ("go" or "spring_boot"). A non-empty
// module limits the tree to that module (case-insensitive). The unknown stack is an error.
func FolderTree(m Model, stack, module string) (*Node, error) {
	root := &Node{Name: "app", Type: "dir"}
	mu := unique()
	dir := map[string]string{}
	switch stack {
	case "go":
		root.add("go.mod")
		root.add("cmd/api/main.go")
		root.add("migrations/0001_init.sql")
	case "spring_boot":
		root.add("pom.xml")
		root.add("src/main/java/com/example/app/Application.java")
		root.add("src/main/resources/application.yml")
		root.add("src/main/resources/db/migration/V1__init.sql")
	default:
		return nil, fmt.Errorf("unknown stack %q (supported: %s)", stack, strings.Join(Stacks, ", "))
	}
	for _, e := range m.Entities {
		mod := moduleOf(e)
		if module != "" && !strings.EqualFold(module, mod) {
			continue
		}
		d, ok := dir[mod]
		if !ok {
			d = mu(pkgName(mod))
			dir[mod] = d
		}
		if stack == "go" {
			f := snake(e.Name) + ".go"
			for _, layer := range []string{"handler", "service", "repo", "model"} {
				root.add("internal/" + d + "/" + layer + "/" + f)
			}
			continue
		}
		base := "src/main/java/com/example/app/" + d + "/"
		p := pascal(e.Name)
		root.add(base + "controller/" + p + "Controller.java")
		root.add(base + "service/" + p + "Service.java")
		root.add(base + "repository/" + p + "Repository.java")
		root.add(base + "model/" + p + ".java")
	}
	root.sort()
	return root, nil
}
