// Package model holds the in-memory project model produced by the analyst and
// persisted by the store, plus the text helpers that evidence checks rely on.
package model

import (
	"strings"
	"unicode"
)

const (
	Stated  = "stated"
	Assumed = "assumed"
)

// Evidence links an item to a verbatim quote inside one chunk (ChunkID is a real chunk uuid).
type Evidence struct {
	ChunkID    string
	Quote      string
	Start, End int  // rune offsets of the quote in the chunk text; valid only when Located
	Located    bool // false = no exact match (stored as NULL offsets and marked approximate)
}

type Module struct {
	Name, Description, Status, Reason string
	Evidence                          []Evidence
}

type Field struct {
	Name, Type     string
	Required       bool
	EnumValues     []string
	Status, Reason string
}

type Entity struct {
	Name, Description, Module string
	Aliases                   []string
	Status, Reason            string
	Fields                    []Field
	Evidence                  []Evidence
}

type Relationship struct {
	From, To, Cardinality, Label string
	Status, Reason               string
	Evidence                     []Evidence
}

type Role struct {
	Name, Description, Status, Reason string
	Evidence                          []Evidence
}

type ScreenField struct {
	Label, EntityField, Widget string
	Required                   bool
}

type Screen struct {
	Name, Kind, Description, Entity string
	Fields                          []ScreenField
	Status, Reason                  string
	Evidence                        []Evidence
}

type Permission struct {
	Role, SubjectType, Subject, Action string
	Status, Reason                     string
	Evidence                           []Evidence
}

// FieldRestriction says a role must not see ("hidden") or not change ("readonly") one entity field.
type FieldRestriction struct {
	Role, Entity, Field, Restriction string
	Status, Reason                   string
	Evidence                         []Evidence
}

// Transition is a stated change of one status field: From and To are values of that field's enum.
type Transition struct {
	Entity, Field, From, To, Action, Role string // Role may be empty
	Status, Reason                        string
	Evidence                              []Evidence
}

type Model struct {
	Modules       []Module
	Entities      []Entity
	Relationships []Relationship
	Roles         []Role
	Screens       []Screen
	Permissions   []Permission
	// FieldRestrictions come from the permissions pass only.
	FieldRestrictions []FieldRestriction
	// Transitions come from the transitions pass only.
	Transitions []Transition
}

// NormalizeWS collapses every whitespace run to one space and trims the ends.
func NormalizeWS(s string) string { return strings.Join(strings.Fields(s), " ") }

// markdownMark reports characters that Markdown uses for emphasis and code. Models quote the
// rendered text ("Admin: has full access"), not the source ("**Admin:** has full access"), so
// these are ignored on both sides when matching.
func markdownMark(r rune) bool { return r == '*' || r == '_' || r == '`' }

// FindQuote locates quote inside text, ignoring differences in whitespace and Markdown emphasis marks.
// It returns rune offsets [start,end) into text (not into the normalized form).
func FindQuote(text, quote string) (start, end int, ok bool) {
	q := []rune(NormalizeWS(strings.Map(func(r rune) rune {
		if markdownMark(r) {
			return -1
		}
		return r
	}, quote)))
	if len(q) == 0 {
		return 0, 0, false
	}
	// normalized text with a map from each normalized rune back to its original index
	var norm []rune
	var orig []int
	prevSpace := true
	for i, r := range []rune(text) {
		if markdownMark(r) {
			continue
		}
		if unicode.IsSpace(r) {
			if !prevSpace {
				norm, orig, prevSpace = append(norm, ' '), append(orig, i), true
			}
			continue
		}
		norm, orig, prevSpace = append(norm, r), append(orig, i), false
	}
	idx := indexRunes(norm, q)
	if idx < 0 {
		return 0, 0, false
	}
	return orig[idx], orig[idx+len(q)-1] + 1, true
}

func indexRunes(hay, needle []rune) int {
	if len(needle) > len(hay) {
		return -1
	}
	for i := 0; i+len(needle) <= len(hay); i++ {
		j := 0
		for j < len(needle) && hay[i+j] == needle[j] {
			j++
		}
		if j == len(needle) {
			return i
		}
	}
	return -1
}
