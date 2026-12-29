package schema

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
)

// Filter selects the relations to draw. The zero value keeps every table
// and drops views.
type Filter struct {
	// Schemas keeps only relations in these schemas (glob patterns); empty
	// keeps all schemas.
	Schemas []string
	// Include keeps only relations matching one of these globs; Exclude
	// drops relations matching one of them. A glob is matched against
	// "schema.name" and against the bare name, so "user*" and "auth.*" work.
	Include, Exclude []string
	// Views keeps views and materialized views.
	Views bool
	// Focus keeps only the relations within Depth steps of a relation
	// matching one of these globs. Steps follow foreign keys and view
	// dependencies in both directions.
	Focus []string
	Depth int
	// CollapsePartitions drops partitions and points references to them at
	// their partitioned parent.
	CollapsePartitions bool
}

// ErrFocusNoMatch is returned when Focus patterns match no kept relation.
var ErrFocusNoMatch = errors.New("schema: focus matches no relation")

// Apply returns a deep copy of the schema with only the relations the filter
// keeps. Foreign keys and dependencies that point at dropped relations stay
// in the model; the diagram skips them.
func (s *Schema) Apply(f Filter) (*Schema, error) {
	for _, list := range [][]string{f.Schemas, f.Include, f.Exclude, f.Focus} {
		for _, p := range list {
			if _, err := path.Match(p, ""); err != nil {
				return nil, fmt.Errorf("schema: bad pattern %q: %w", p, err)
			}
		}
	}
	if f.Depth < 0 {
		return nil, fmt.Errorf("schema: negative focus depth %d", f.Depth)
	}

	out := s.Clone()
	if f.CollapsePartitions {
		out.collapsePartitions()
	}
	kept := out.Relations[:0]
	for _, r := range out.Relations {
		if f.keeps(r) {
			kept = append(kept, r)
		}
	}
	out.Relations = slices.Clip(kept)

	if len(f.Focus) > 0 {
		if err := out.focus(f.Focus, f.Depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// keeps applies the schema, include, exclude and view rules to one relation.
func (f *Filter) keeps(r *Relation) bool {
	if r.Kind.IsView() && !f.Views {
		return false
	}
	if len(f.Schemas) > 0 && !matchAny(f.Schemas, r.Name.Schema) {
		return false
	}
	if len(f.Include) > 0 && !matchName(f.Include, r.Name) {
		return false
	}
	return !matchName(f.Exclude, r.Name)
}

// matchName matches the globs against "schema.name" and the bare name.
func matchName(globs []string, n Name) bool {
	return matchAny(globs, n.String()) || matchAny(globs, n.Name)
}

// MatchName reports whether glob matches n the way Filter globs do: against
// "schema.name" or the bare name. A malformed glob is an error wrapping
// path.ErrBadPattern.
func MatchName(glob string, n Name) (bool, error) {
	if _, err := path.Match(glob, ""); err != nil {
		return false, fmt.Errorf("schema: bad pattern %q: %w", glob, err)
	}
	return matchName([]string{glob}, n), nil
}

// matchAny reports whether s matches one of the globs. The globs were
// checked by Apply, so match errors cannot happen here.
func matchAny(globs []string, s string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(g, s); ok {
			return true
		}
	}
	return false
}

// collapsePartitions drops every partition and redirects foreign keys and
// view dependencies that name a partition to its topmost parent.
func (s *Schema) collapsePartitions() {
	byName := make(map[Name]*Relation, len(s.Relations))
	for _, r := range s.Relations {
		byName[r.Name] = r
	}
	root := func(n Name) Name {
		for range len(s.Relations) { // bounded: a parent cycle cannot loop forever
			r := byName[n]
			if r == nil || r.PartitionOf == nil {
				return n
			}
			n = *r.PartitionOf
		}
		return n
	}
	kept := s.Relations[:0]
	for _, r := range s.Relations {
		if r.PartitionOf != nil && byName[*r.PartitionOf] != nil {
			continue
		}
		kept = append(kept, r)
	}
	s.Relations = slices.Clip(kept)
	for _, r := range s.Relations {
		for i := range r.ForeignKeys {
			r.ForeignKeys[i].RefTable = root(r.ForeignKeys[i].RefTable)
		}
		if len(r.DependsOn) > 0 {
			for i := range r.DependsOn {
				r.DependsOn[i] = root(r.DependsOn[i])
			}
			slices.SortFunc(r.DependsOn, compareName)
			r.DependsOn = slices.Compact(r.DependsOn)
		}
	}
}

// focus keeps the relations within depth undirected steps of the relations
// matching the globs.
func (s *Schema) focus(globs []string, depth int) error {
	present := make(map[Name]bool, len(s.Relations))
	for _, r := range s.Relations {
		present[r.Name] = true
	}
	adj := make(map[Name][]Name)
	link := func(a, b Name) {
		if a != b && present[a] && present[b] {
			adj[a] = append(adj[a], b)
			adj[b] = append(adj[b], a)
		}
	}
	dist := make(map[Name]int)
	var queue []Name
	for _, r := range s.Relations {
		for _, fk := range r.ForeignKeys {
			link(r.Name, fk.RefTable)
		}
		for _, d := range r.DependsOn {
			link(r.Name, d)
		}
		if matchName(globs, r.Name) {
			dist[r.Name] = 0
			queue = append(queue, r.Name)
		}
	}
	if len(queue) == 0 {
		return ErrFocusNoMatch
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if dist[n] == depth {
			continue
		}
		for _, m := range adj[n] {
			if _, seen := dist[m]; !seen {
				dist[m] = dist[n] + 1
				queue = append(queue, m)
			}
		}
	}
	s.Relations = slices.DeleteFunc(s.Relations, func(r *Relation) bool {
		_, ok := dist[r.Name]
		return !ok
	})
	return nil
}

func compareName(a, b Name) int {
	return cmp.Or(cmp.Compare(a.Schema, b.Schema), cmp.Compare(a.Name, b.Name))
}

// Clone returns a deep copy of the schema.
func (s *Schema) Clone() *Schema {
	out := &Schema{Relations: make([]*Relation, 0, len(s.Relations))}
	for _, r := range s.Relations {
		if r != nil {
			out.Relations = append(out.Relations, r.Clone())
		}
	}
	if s.Enums != nil {
		out.Enums = make(map[string][]string, len(s.Enums))
		for k, v := range s.Enums {
			out.Enums[k] = slices.Clone(v)
		}
	}
	if s.Migrations != nil {
		out.Migrations = slices.Clone(s.Migrations)
		for i := range out.Migrations {
			out.Migrations[i].Changes = slices.Clone(out.Migrations[i].Changes)
		}
	}
	return out
}

// Clone returns a deep copy of the relation.
func (r *Relation) Clone() *Relation {
	c := *r
	c.Columns = slices.Clone(r.Columns)
	c.PrimaryKey = slices.Clone(r.PrimaryKey)
	c.Uniques = slices.Clone(r.Uniques)
	for i := range c.Uniques {
		c.Uniques[i].Columns = slices.Clone(c.Uniques[i].Columns)
	}
	c.ForeignKeys = slices.Clone(r.ForeignKeys)
	for i := range c.ForeignKeys {
		c.ForeignKeys[i].Columns = slices.Clone(c.ForeignKeys[i].Columns)
		c.ForeignKeys[i].RefColumns = slices.Clone(c.ForeignKeys[i].RefColumns)
	}
	c.Indexes = slices.Clone(r.Indexes)
	for i := range c.Indexes {
		c.Indexes[i].Columns = slices.Clone(c.Indexes[i].Columns)
		c.Indexes[i].Include = slices.Clone(c.Indexes[i].Include)
	}
	c.DependsOn = slices.Clone(r.DependsOn)
	if r.PartitionOf != nil {
		p := *r.PartitionOf
		c.PartitionOf = &p
	}
	c.Inherits = slices.Clone(r.Inherits)
	return &c
}
