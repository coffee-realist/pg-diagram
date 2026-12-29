package schema

import (
	"fmt"
	"slices"
	"strings"
)

// Migration is one migration of the history a schema was built from: the
// files of a migrations directory, applied in order.
type Migration struct {
	// Version is the version the file name starts with ("0042",
	// "20240101120000", "1.2"), or empty when the name has none.
	Version string `json:"version,omitempty"`
	// Name is the description the file name carries ("add invoice status").
	Name string `json:"name"`
	// File is the path of the file, relative to the directory.
	File    string   `json:"file"`
	Changes []Change `json:"changes,omitempty"`
}

// Label returns the version and the name, as the history lists them.
func (m Migration) Label() string {
	if m.Version == "" {
		return m.Name
	}
	if m.Name == "" {
		return m.Version
	}
	return m.Version + " " + m.Name
}

// ChangeOp is what a migration did to an object.
type ChangeOp string

// Change operations.
const (
	OpAdd    ChangeOp = "add"
	OpDrop   ChangeOp = "drop"
	OpAlter  ChangeOp = "alter"
	OpRename ChangeOp = "rename"
)

// ChangeObject is the kind of object a change is about.
type ChangeObject string

// Kinds of changed objects.
const (
	ObjRelation   ChangeObject = "relation"
	ObjColumn     ChangeObject = "column"
	ObjPrimaryKey ChangeObject = "primaryKey"
	ObjForeignKey ChangeObject = "foreignKey"
	ObjUnique     ChangeObject = "unique"
	ObjIndex      ChangeObject = "index"
	ObjType       ChangeObject = "type"
)

// Change is one difference a migration made to the schema.
type Change struct {
	Op     ChangeOp     `json:"op"`
	Object ChangeObject `json:"object"`
	// Relation is the relation the object belongs to, or the relation
	// itself, under its name after the migration (before it, for a drop).
	// It is zero for a type.
	Relation Name `json:"relation,omitzero"`
	// Name is the column, constraint, index or type ("schema.type"); empty
	// for a relation.
	Name string `json:"name,omitempty"`
	// OldName is the name before a rename: "schema.name" for a relation.
	OldName string `json:"oldName,omitempty"`
	// Detail says what changed, for people: "integer → bigint, not null".
	Detail string `json:"detail,omitempty"`
}

// Rename tells Diff that a relation or a column was renamed, so that it
// shows a rename instead of a drop and an add.
type Rename struct {
	// Relation is the relation under its name after the rename.
	Relation Name
	// OldRelation is the old name of a renamed or moved relation; zero for
	// a column rename.
	OldRelation Name
	// Column and OldColumn are the new and old names of a renamed column;
	// empty for a relation rename.
	Column, OldColumn string
}

// Diff returns the changes that turn old into new. Renames lists, in the
// order they were made, the renames between the two; without them a renamed
// object shows as dropped and added. Changes come in the order of new's
// relations (dropped ones in the order of old's), each relation's own
// change first, then its columns, keys and indexes, then the types.
func Diff(old, new *Schema, renames []Rename) []Change {
	m := matchRenames(old, renames)
	oldBy := make(map[Name]*Relation, len(old.Relations))
	for _, r := range old.Relations {
		oldBy[r.Name] = r
	}
	var out []Change
	matched := map[Name]bool{}
	for _, nr := range new.Relations {
		var or *Relation
		if k, ok := m.origin[nr.Name]; ok {
			or = oldBy[k]
		}
		if or == nil {
			out = append(out, Change{Op: OpAdd, Object: ObjRelation, Relation: nr.Name, Detail: nr.Kind.String()})
			continue
		}
		matched[or.Name] = true
		out = append(out, diffRelation(or, nr, m)...)
	}
	for _, or := range old.Relations {
		if !matched[or.Name] {
			out = append(out, Change{Op: OpDrop, Object: ObjRelation, Relation: or.Name, Detail: or.Kind.String()})
		}
	}
	return append(out, diffEnums(old.Enums, new.Enums)...)
}

// renameMap follows the renames from old's names to new's.
type renameMap struct {
	// rel maps a relation's name in old to its name now.
	rel map[Name]Name
	// columns maps, per relation of old, a column's old name to its name now.
	columns map[Name]map[string]string
	// origin is rel reversed: the name in old of the relation now named so.
	origin map[Name]Name
}

func matchRenames(old *Schema, renames []Rename) renameMap {
	m := renameMap{rel: map[Name]Name{}, columns: map[Name]map[string]string{}}
	for _, r := range old.Relations {
		m.rel[r.Name] = r.Name
	}
	// origin finds the relation of old now called n.
	origin := func(n Name) (Name, bool) {
		for k, v := range m.rel {
			if v == n {
				return k, true
			}
		}
		return Name{}, false
	}
	for _, rn := range renames {
		if rn.Column == "" {
			if k, ok := origin(rn.OldRelation); ok {
				m.rel[k] = rn.Relation
			}
			continue
		}
		k, ok := origin(rn.Relation)
		if !ok {
			continue // a table the same migration created
		}
		cols := m.columns[k]
		if cols == nil {
			cols = map[string]string{}
			m.columns[k] = cols
		}
		found := false
		for oc, nc := range cols {
			if nc == rn.OldColumn {
				cols[oc] = rn.Column
				found = true
			}
		}
		if !found {
			if _, taken := cols[rn.OldColumn]; !taken {
				cols[rn.OldColumn] = rn.Column
			}
		}
	}
	// A relation renamed to the name of one that was dropped ("drop a,
	// rename b to a") takes the name over.
	m.origin = make(map[Name]Name, len(m.rel))
	for k, v := range m.rel {
		if _, taken := m.origin[v]; !taken || k != v {
			m.origin[v] = k
		}
	}
	return m
}

// relation returns what the relation old called n is called now.
func (m renameMap) relation(n Name) Name {
	if v, ok := m.rel[n]; ok {
		return v
	}
	return n
}

// relations maps names of old to names now.
func (m renameMap) relations(ns []Name) []Name {
	out := make([]Name, len(ns))
	for i, n := range ns {
		out[i] = m.relation(n)
	}
	return out
}

// column returns what the column col of the relation old called rel is
// called now.
func (m renameMap) column(rel Name, col string) string {
	if n, ok := m.columns[rel][col]; ok {
		return n
	}
	return col
}

// diffRelation compares a relation of old with what it became. Names in
// or go through the renames first, so that a rename alone does not show as
// a change of every object that names the renamed one.
func diffRelation(or, nr *Relation, m renameMap) []Change {
	cols := m.columns[or.Name]
	renameAll := func(rel Name, cs []string) []string {
		out := make([]string, len(cs))
		for i, c := range cs {
			out[i] = m.column(rel, c)
		}
		return out
	}
	rel := nr.Name
	var out []Change
	if or.Name != nr.Name {
		out = append(out, Change{Op: OpRename, Object: ObjRelation, Relation: rel, OldName: or.Name.String()})
	}
	var facts []string
	if or.Kind != nr.Kind {
		facts = append(facts, or.Kind.String()+" → "+nr.Kind.String())
	}
	if or.Comment != nr.Comment {
		facts = append(facts, "comment")
	}
	if !slices.Equal(displayNames(m.relations(or.DependsOn)), displayNames(nr.DependsOn)) {
		facts = append(facts, "reads "+orNone(strings.Join(displayNames(nr.DependsOn), ", ")))
	}
	var parent *Name
	if or.PartitionOf != nil {
		p := m.relation(*or.PartitionOf)
		parent = &p
	}
	if ptr(parent) != ptr(nr.PartitionOf) {
		facts = append(facts, "partition of "+orNone(ptr(nr.PartitionOf)))
	}
	if !slices.Equal(displayNames(m.relations(or.Inherits)), displayNames(nr.Inherits)) {
		facts = append(facts, "inherits "+orNone(strings.Join(displayNames(nr.Inherits), ", ")))
	}
	if len(facts) > 0 {
		out = append(out, Change{Op: OpAlter, Object: ObjRelation, Relation: rel, Detail: strings.Join(facts, ", ")})
	}

	// Columns: in new's order, then the dropped ones in old's.
	seen := map[string]bool{}
	for _, nc := range nr.Columns {
		oc, ok := findColumn(or, nc.Name, cols)
		if !ok {
			out = append(out, Change{Op: OpAdd, Object: ObjColumn, Relation: rel, Name: nc.Name, Detail: columnFacts(nc)})
			continue
		}
		seen[oc.Name] = true
		if oc.Name != nc.Name {
			out = append(out, Change{Op: OpRename, Object: ObjColumn, Relation: rel, Name: nc.Name, OldName: oc.Name})
		}
		if d := columnDiff(oc, nc); d != "" {
			out = append(out, Change{Op: OpAlter, Object: ObjColumn, Relation: rel, Name: nc.Name, Detail: d})
		}
	}
	for _, oc := range or.Columns {
		if !seen[oc.Name] {
			out = append(out, Change{Op: OpDrop, Object: ObjColumn, Relation: rel, Name: oc.Name})
		}
	}

	if pk, npk := renameAll(or.Name, or.PrimaryKey), nr.PrimaryKey; !slices.Equal(pk, npk) {
		switch {
		case len(pk) == 0:
			out = append(out, Change{Op: OpAdd, Object: ObjPrimaryKey, Relation: rel, Detail: cols2(npk)})
		case len(npk) == 0:
			out = append(out, Change{Op: OpDrop, Object: ObjPrimaryKey, Relation: rel, Detail: cols2(or.PrimaryKey)})
		default:
			out = append(out, Change{Op: OpAlter, Object: ObjPrimaryKey, Relation: rel, Detail: cols2(pk) + " → " + cols2(npk)})
		}
	}

	oldFKs := make([]named, len(or.ForeignKeys))
	for i, fk := range or.ForeignKeys {
		fk.Columns = renameAll(or.Name, fk.Columns)
		fk.RefColumns = renameAll(fk.RefTable, fk.RefColumns)
		fk.RefTable = m.relation(fk.RefTable)
		oldFKs[i] = named{fk.Name, fkDef(fk)}
	}
	newFKs := make([]named, len(nr.ForeignKeys))
	for i, fk := range nr.ForeignKeys {
		newFKs[i] = named{fk.Name, fkDef(fk)}
	}
	out = append(out, diffNamed(rel, ObjForeignKey, oldFKs, newFKs)...)

	oldUQ := make([]named, len(or.Uniques))
	for i, u := range or.Uniques {
		oldUQ[i] = named{u.Name, cols2(renameAll(or.Name, u.Columns))}
	}
	newUQ := make([]named, len(nr.Uniques))
	for i, u := range nr.Uniques {
		newUQ[i] = named{u.Name, cols2(u.Columns)}
	}
	out = append(out, diffNamed(rel, ObjUnique, oldUQ, newUQ)...)

	oldIX := make([]named, len(or.Indexes))
	for i, ix := range or.Indexes {
		ix.Columns = renameAll(or.Name, ix.Columns)
		ix.Include = renameAll(or.Name, ix.Include)
		oldIX[i] = named{ix.Name, ix.Definition()}
	}
	newIX := make([]named, len(nr.Indexes))
	for i, ix := range nr.Indexes {
		newIX[i] = named{ix.Name, ix.Definition()}
	}
	return append(out, diffNamed(rel, ObjIndex, oldIX, newIX)...)
}

// findColumn returns the column of or that is now called name.
func findColumn(or *Relation, name string, cols map[string]string) (Column, bool) {
	for oc, nc := range cols {
		if nc == name {
			if i := or.Column(oc); i >= 0 {
				return or.Columns[i], true
			}
		}
	}
	if _, renamed := cols[name]; renamed {
		return Column{}, false // that name moved to another column
	}
	if i := or.Column(name); i >= 0 {
		return or.Columns[i], true
	}
	return Column{}, false
}

// named is a constraint or an index reduced to its name and definition.
type named struct{ name, def string }

// diffNamed pairs objects by name, then pairs the rest by definition as
// renames: a constraint or index renamed in place keeps its definition.
func diffNamed(rel Name, obj ChangeObject, old, new []named) []Change {
	var out []Change
	oldLeft := map[int]bool{}
	for i := range old {
		oldLeft[i] = true
	}
	var added []named
	for _, n := range new {
		i := slices.IndexFunc(old, func(o named) bool { return o.name == n.name })
		if i < 0 {
			added = append(added, n)
			continue
		}
		delete(oldLeft, i)
		if old[i].def != n.def {
			out = append(out, Change{Op: OpAlter, Object: obj, Relation: rel, Name: n.name, Detail: n.def})
		}
	}
	for _, n := range added {
		i := slices.IndexFunc(old, func(o named) bool { return o.def == n.def })
		for i >= 0 && !oldLeft[i] {
			j := slices.IndexFunc(old[i+1:], func(o named) bool { return o.def == n.def })
			if j < 0 {
				i = -1
				break
			}
			i += 1 + j
		}
		if i >= 0 {
			delete(oldLeft, i)
			out = append(out, Change{Op: OpRename, Object: obj, Relation: rel, Name: n.name, OldName: old[i].name})
			continue
		}
		out = append(out, Change{Op: OpAdd, Object: obj, Relation: rel, Name: n.name, Detail: n.def})
	}
	for i, o := range old {
		if oldLeft[i] {
			out = append(out, Change{Op: OpDrop, Object: obj, Relation: rel, Name: o.name, Detail: o.def})
		}
	}
	return out
}

func fkDef(fk ForeignKey) string {
	s := cols2(fk.Columns) + " → " + fk.RefTable.Display() + cols2(fk.RefColumns)
	if fk.OnDelete != "" {
		s += " on delete " + strings.ToLower(fk.OnDelete)
	}
	if fk.OnUpdate != "" {
		s += " on update " + strings.ToLower(fk.OnUpdate)
	}
	return s
}

func columnFacts(c Column) string {
	s := c.Type
	if c.NotNull {
		s += " not null"
	}
	return s
}

// columnDiff describes how a column changed, or returns "".
func columnDiff(o, n Column) string {
	var facts []string
	if o.Type != n.Type {
		facts = append(facts, o.Type+" → "+n.Type)
	}
	if o.NotNull != n.NotNull {
		if n.NotNull {
			facts = append(facts, "not null")
		} else {
			facts = append(facts, "nullable")
		}
	}
	if o.Default != n.Default {
		facts = append(facts, "default "+orNone(n.Default))
	}
	if o.Generated != n.Generated {
		facts = append(facts, "generated "+orNone(n.Generated))
	}
	if o.Comment != n.Comment {
		facts = append(facts, "comment")
	}
	return strings.Join(facts, ", ")
}

func diffEnums(old, new map[string][]string) []Change {
	var out []Change
	keys := make([]string, 0, len(old)+len(new))
	for k := range new {
		keys = append(keys, k)
	}
	for k := range old {
		if _, ok := new[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		o, inOld := old[k]
		n, inNew := new[k]
		switch {
		case !inOld:
			out = append(out, Change{Op: OpAdd, Object: ObjType, Name: k, Detail: labels(n)})
		case !inNew:
			out = append(out, Change{Op: OpDrop, Object: ObjType, Name: k})
		case !slices.Equal(o, n):
			out = append(out, Change{Op: OpAlter, Object: ObjType, Name: k, Detail: labels(n)})
		}
	}
	return out
}

func labels(ls []string) string {
	q := make([]string, len(ls))
	for i, l := range ls {
		q[i] = "'" + l + "'"
	}
	return strings.Join(q, " | ")
}

func cols2(cs []string) string { return "(" + strings.Join(cs, ", ") + ")" }

func displayNames(ns []Name) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Display()
	}
	return out
}

func ptr(n *Name) string {
	if n == nil {
		return ""
	}
	return n.Display()
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// String returns a one-line description of the change, such as
// "add column orders.total" or "rename relation shop.users → shop.customers".
func (c Change) String() string {
	var b strings.Builder
	b.WriteString(string(c.Op) + " " + string(c.Object))
	switch {
	case c.Object == ObjType:
		b.WriteString(" " + c.Name)
	case c.Object == ObjRelation && c.Op == OpRename:
		fmt.Fprintf(&b, " %s → %s", c.OldName, c.Relation)
	case c.Object == ObjRelation:
		b.WriteString(" " + c.Relation.String())
	case c.Op == OpRename:
		fmt.Fprintf(&b, " %s.%s → %s", c.Relation, c.OldName, c.Name)
	case c.Name != "":
		b.WriteString(" " + c.Relation.String() + "." + c.Name)
	default:
		b.WriteString(" " + c.Relation.String())
	}
	if c.Detail != "" {
		b.WriteString(": " + c.Detail)
	}
	return b.String()
}
