package diagram

import (
	"fmt"
	"slices"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

const (
	// refGap is the space between a column name and its reference note.
	refGap = 5
	// refArrow starts the header note of a collapsed relation ("← 57"); the
	// embedded fonts have no "↤".
	refArrow = "←"
)

// collapsing says which foreign keys Build draws as column notes instead of
// edges.
type collapsing struct {
	// hub[i] is true when the foreign keys into relation i are collapsed.
	hub []bool
	// notes[i] maps a column of relation i to the relations its collapsed
	// foreign keys point to, in foreign key order. Only the first column of
	// each foreign key gets an entry.
	notes []map[string][]int
	// counts[i] is the number of collapsed foreign keys into relation i.
	counts []int
}

// collapsed reports whether the foreign key from relation ci into pi is
// drawn as a note. Self-references never are.
func (c *collapsing) collapsed(ci, pi int) bool { return ci != pi && c.hub[pi] }

// fkTargets calls fn for every foreign key of s that Build can draw: the
// referenced relation is in s and the key has columns.
func fkTargets(s *schema.Schema, byName map[schema.Name]int, fn func(ci, pi int, fk schema.ForeignKey)) {
	for ci, r := range s.Relations {
		for _, fk := range r.ForeignKeys {
			pi, ok := byName[fk.RefTable]
			if !ok || len(fk.Columns) == 0 {
				continue
			}
			fn(ci, pi, fk)
		}
	}
}

// referrers returns, for each relation of s, how many distinct other
// relations of s have foreign keys into it.
func referrers(s *schema.Schema, byName map[schema.Name]int) []int {
	seen := make([]map[int]bool, len(s.Relations))
	n := make([]int, len(s.Relations))
	fkTargets(s, byName, func(ci, pi int, _ schema.ForeignKey) {
		if ci == pi {
			return
		}
		if seen[pi] == nil {
			seen[pi] = map[int]bool{}
		}
		if !seen[pi][ci] {
			seen[pi][ci] = true
			n[pi]++
		}
	})
	return n
}

// MostReferenced returns the relation of s that foreign keys from the most
// distinct other relations of s refer to, and their number; n is 0 when no
// relation is referenced. Ties go to the relation listed first.
func MostReferenced(s *schema.Schema) (name schema.Name, n int) {
	if s == nil {
		return schema.Name{}, 0
	}
	byName := make(map[schema.Name]int, len(s.Relations))
	for i, r := range s.Relations {
		byName[r.Name] = i
	}
	for i, k := range referrers(s, byName) {
		if k > n {
			name, n = s.Relations[i].Name, k
		}
	}
	return name, n
}

// collapse decides which relations are collapsed by the options and where
// their notes go. It fails on a malformed glob.
func collapse(s *schema.Schema, byName map[schema.Name]int, opts Options) (*collapsing, error) {
	c := &collapsing{
		hub:    make([]bool, len(s.Relations)),
		notes:  make([]map[string][]int, len(s.Relations)),
		counts: make([]int, len(s.Relations)),
	}
	// Without column rows a collapsed reference would have nowhere to go
	// and would vanish from the drawing, so every edge is drawn.
	if len(opts.CollapseRefs) == 0 && opts.CollapseThreshold <= 0 || opts.Columns == ColumnsNone {
		return c, validateGlobs(opts.CollapseRefs)
	}
	for i, r := range s.Relations {
		for _, g := range opts.CollapseRefs {
			ok, err := schema.MatchName(g, r.Name)
			if err != nil {
				return nil, fmt.Errorf("diagram: collapse refs: %w", err)
			}
			if ok {
				c.hub[i] = true
				break
			}
		}
	}
	if opts.CollapseThreshold > 0 {
		for i, n := range referrers(s, byName) {
			if n > opts.CollapseThreshold {
				c.hub[i] = true
			}
		}
	}
	fkTargets(s, byName, func(ci, pi int, fk schema.ForeignKey) {
		if !c.collapsed(ci, pi) {
			return
		}
		if c.notes[ci] == nil {
			c.notes[ci] = map[string][]int{}
		}
		col := fk.Columns[0]
		c.notes[ci][col] = append(c.notes[ci][col], pi)
		c.counts[pi]++
	})
	return c, nil
}

// refNote returns the note text for a column whose collapsed foreign keys
// point to targets: "→ users", or "→ users, orgs" when it leads several.
func refNote(s *schema.Schema, targets []int) string {
	names := make([]string, 0, len(targets))
	for _, ti := range targets {
		d := s.Relations[ti].Name.Display()
		if !slices.Contains(names, d) {
			names = append(names, d)
		}
	}
	return "→ " + strings.Join(names, ", ")
}

// validateGlobs reports the first malformed glob, so a bad --collapse-ref
// fails the same way whether or not it ends up being used.
func validateGlobs(globs []string) error {
	for _, g := range globs {
		if _, err := schema.MatchName(g, schema.Name{}); err != nil {
			return fmt.Errorf("diagram: collapse refs: %w", err)
		}
	}
	return nil
}
