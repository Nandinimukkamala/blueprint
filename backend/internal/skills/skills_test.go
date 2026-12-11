package skills

import (
	"strings"
	"testing"
	"testing/fstest"
)

func one(name, content string) fstest.MapFS {
	return fstest.MapFS{"d/" + name: {Data: []byte(content)}}
}

func TestEmbeddedSkillsAreValid(t *testing.T) {
	s, err := Default()
	if err != nil || len(s.List()) != 4 {
		t.Fatalf("err=%v n=%d", err, len(s.List()))
	}
}

func TestInvalidSkillsFailWithSpecificErrors(t *testing.T) {
	ok := "---\nname: a\ndescription: d\nagents: [backend]\n---\nbody"
	tests := []struct{ name, content, want string }{
		{"no frontmatter", "body only", "missing frontmatter"},
		{"missing name", "---\ndescription: d\nagents: [backend]\n---\nbody", "missing name"},
		{"unknown agent", "---\nname: a\ndescription: d\nagents: [wizard]\n---\nbody", `unknown agent "wizard"`},
		{"oversize", "---\nname: a\ndescription: d\nagents: [backend]\n---\n" + strings.Repeat("x", MaxBody+1), "limit is 4000"},
	}
	for _, tt := range tests {
		if _, err := Load(one("a.md", tt.content), "d"); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err=%v want %q", tt.name, err, tt.want)
		}
	}
	dup := fstest.MapFS{"d/a.md": {Data: []byte(ok)}, "d/b.md": {Data: []byte(ok)}}
	if _, err := Load(dup, "d"); err == nil || !strings.Contains(err.Error(), "duplicate skill name") {
		t.Errorf("duplicate: %v", err)
	}
}

func TestIndexAndAccessAreAgentScoped(t *testing.T) {
	s, _ := Default()
	idx := s.Index("frontend")
	if !strings.Contains(idx, "ui-spec-guidelines") || strings.Contains(idx, "go-folder-conventions") || strings.Contains(idx, "security-review") {
		t.Fatalf("frontend index: %s", idx)
	}
	if _, ok := s.Get("frontend", "go-folder-conventions"); ok {
		t.Fatal("frontend must not load a backend skill")
	}
	if s.Index("architecture") != "" {
		t.Fatal("no skills means no section")
	}
	var off *Set
	if off.Index("backend") != "" || len(off.List()) != 0 {
		t.Fatal("nil set is empty")
	}
}

func TestDomainKeywordGate(t *testing.T) {
	s, _ := Default()
	kw := []string{"purchase order", "inventory"}
	if s.Domain("procurement-erp-domain", kw, "A Purchase Order has lines") == "" || s.Domain("procurement-erp-domain", kw, "a clinic books visits") != "" {
		t.Fatal("keyword gate")
	}
}
