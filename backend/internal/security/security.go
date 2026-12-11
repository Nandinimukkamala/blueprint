// Package security reviews the DESIGN described in the project documents: roles,
// permissions, sensitive data, approvals and documentation gaps. It does not review
// application code and never reports code vulnerabilities.
package security

import (
	"context"
	"sort"
	"strings"
)

// Disclaimer must accompany every set of findings.
const Disclaimer = "This review covers the design described in the project documents (roles, permissions, data and documented rules). " +
	"It does not review application code and does not find vulnerabilities in code."

type Evidence struct {
	EvidenceID string `json:"evidence_id,omitempty"`
	ChunkID    string `json:"chunk_id,omitempty"`
	Quote      string `json:"quote,omitempty"`
}

// Finding is one result. SubjectID is an id from the project model (empty for project-wide notes).
type Finding struct {
	Rule           string     `json:"rule"`
	Severity       string     `json:"severity"` // high | medium | low | info
	SubjectType    string     `json:"subject_type"`
	SubjectID      string     `json:"subject_id"`
	Subject        string     `json:"subject"`
	Message        string     `json:"message"`
	Recommendation string     `json:"recommendation"`
	Evidence       []Evidence `json:"evidence"`
}

// Excerpt is a piece of document text with the chunk it came from.
type Excerpt struct {
	ChunkID string
	Text    string
}

// Docs gives the rules read access to the project's documents (bound to one project by trusted code).
type Docs interface {
	Search(ctx context.Context, query string, limit int) ([]Excerpt, error)
	Chunks(ctx context.Context) ([]Excerpt, error)
}

var severityOrder = map[string]int{"high": 0, "medium": 1, "low": 2, "info": 3}

// Report is the stored artifact: findings sorted by severity, deduplicated, with counts.
type Report struct {
	Disclaimer string         `json:"disclaimer"`
	Findings   []Finding      `json:"findings"`
	Counts     map[string]int `json:"counts"`  // by severity
	ByRule     map[string]int `json:"by_rule"` // by rule
	Warnings   []string       `json:"warnings"`
}

// Build sorts (severity, rule, subject, message), removes exact duplicates and counts.
func Build(findings []Finding, warnings []string) Report {
	seen := map[string]bool{}
	out := []Finding{}
	for _, f := range findings {
		k := strings.Join([]string{f.Rule, f.SubjectType, f.SubjectID, f.Subject, f.Message}, "\x00")
		if seen[k] {
			continue
		}
		seen[k] = true
		if f.Evidence == nil {
			f.Evidence = []Evidence{}
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if severityOrder[a.Severity] != severityOrder[b.Severity] {
			return severityOrder[a.Severity] < severityOrder[b.Severity]
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Message < b.Message
	})
	r := Report{Disclaimer: Disclaimer, Findings: out, Counts: map[string]int{"high": 0, "medium": 0, "low": 0, "info": 0}, ByRule: map[string]int{}, Warnings: warnings}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
	for _, f := range out {
		r.Counts[f.Severity]++
		r.ByRule[f.Rule]++
	}
	return r
}
