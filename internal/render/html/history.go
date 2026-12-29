package html

import (
	"slices"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// historyData encodes the migrations of the scene and finds what each
// change is about in the drawing.
func historyData(sc *diagram.Scene) []jsonMig {
	if len(sc.Migrations) == 0 {
		return nil
	}
	boxes := make(map[string]int, len(sc.Boxes))
	for i := range sc.Boxes {
		boxes[sc.Boxes[i].ID] = i
	}
	out := make([]jsonMig, len(sc.Migrations))
	cur := newCurrent()
	// Newest first: a change names objects as they were right after its
	// migration, and the later migrations, seen already, tell what those
	// objects are called now.
	for k := len(sc.Migrations) - 1; k >= 0; k-- {
		m := sc.Migrations[k]
		jm := jsonMig{Version: m.Version, Name: m.Name, File: m.File}
		for _, c := range m.Changes {
			jm.Changes = append(jm.Changes, locate(sc, boxes, cur, c))
		}
		out[k] = jm
		cur.before(m.Changes)
	}
	return out
}

// current maps the names objects had at some point of the history to their
// names now; a nil value means the object no longer exists, a missing key
// that its name has not changed.
type current struct {
	rel map[schema.Name]*schema.Name
	// col is keyed by the relation's name now.
	col map[colKey]*string
}

type colKey struct {
	rel schema.Name
	col string
}

func newCurrent() *current {
	return &current{rel: map[schema.Name]*schema.Name{}, col: map[colKey]*string{}}
}

func (c *current) relation(n schema.Name) (schema.Name, bool) {
	if v, ok := c.rel[n]; ok {
		if v == nil {
			return schema.Name{}, false
		}
		return *v, true
	}
	return n, true
}

func (c *current) column(rel schema.Name, col string) (string, bool) {
	if v, ok := c.col[colKey{rel, col}]; ok {
		if v == nil {
			return "", false
		}
		return *v, true
	}
	return col, true
}

// before moves the map to the time before a migration with these changes.
// Its additions and drops end the life of a name, its renames give an
// object its old name; renames go last, as in "rename a to b, create a".
func (c *current) before(changes []schema.Change) {
	for _, ch := range changes {
		switch {
		case ch.Object == schema.ObjRelation && (ch.Op == schema.OpAdd || ch.Op == schema.OpDrop):
			c.rel[ch.Relation] = nil
		case ch.Object == schema.ObjColumn && (ch.Op == schema.OpAdd || ch.Op == schema.OpDrop):
			if rel, ok := c.relation(ch.Relation); ok {
				c.col[colKey{rel, ch.Name}] = nil
			}
		}
	}
	for _, ch := range changes {
		if ch.Op != schema.OpRename {
			continue
		}
		switch ch.Object {
		case schema.ObjRelation:
			old, ok := parseName(ch.OldName)
			if !ok {
				continue
			}
			if now, ok := c.relation(ch.Relation); ok {
				c.rel[old] = &now
			} else {
				c.rel[old] = nil
			}
		case schema.ObjColumn:
			rel, ok := c.relation(ch.Relation)
			if !ok {
				continue
			}
			if now, ok := c.column(rel, ch.Name); ok {
				c.col[colKey{rel, ch.OldName}] = &now
			} else {
				c.col[colKey{rel, ch.OldName}] = nil
			}
		}
	}
}

func parseName(s string) (schema.Name, bool) {
	sch, name, ok := strings.Cut(s, ".")
	return schema.Name{Schema: sch, Name: name}, ok
}

var objectKeys = map[schema.ChangeObject]string{
	schema.ObjRelation:   "rel",
	schema.ObjColumn:     "col",
	schema.ObjPrimaryKey: "pk",
	schema.ObjForeignKey: "fk",
	schema.ObjUnique:     "uq",
	schema.ObjIndex:      "ix",
	schema.ObjType:       "type",
}

// locate encodes a change with the scene elements it is about now.
func locate(sc *diagram.Scene, boxes map[string]int, cur *current, c schema.Change) jsonChange {
	jc := jsonChange{Op: string(c.Op), Object: objectKeys[c.Object], Name: c.Name, Detail: c.Detail}
	if c.Object != schema.ObjType {
		jc.Rel = c.Relation.Display()
	}
	if c.Object == schema.ObjRelation && c.OldName != "" {
		jc.Old = strings.TrimPrefix(c.OldName, "public.")
	} else {
		jc.Old = c.OldName
	}
	if c.Object == schema.ObjType {
		jc.Cells = enumCells(sc, c.Name)
		return jc
	}
	// A dropped relation is gone, whatever has its name now.
	if c.Object == schema.ObjRelation && c.Op == schema.OpDrop {
		return jc
	}
	rel, ok := cur.relation(c.Relation)
	if !ok {
		return jc
	}
	b, ok := boxes[rel.String()]
	if !ok {
		return jc
	}
	jc.Box = &b
	box := &sc.Boxes[b]
	switch c.Object {
	case schema.ObjColumn:
		if c.Op == schema.OpDrop {
			break
		}
		if col, ok := cur.column(rel, c.Name); ok {
			if k := slices.IndexFunc(box.Rows, func(r diagram.Row) bool { return r.Name == col }); k >= 0 {
				jc.Row = &k
			}
		}
	case schema.ObjForeignKey:
		if c.Op == schema.OpDrop {
			break
		}
		for j := range sc.Edges {
			if e := &sc.Edges[j]; e.Kind != diagram.EdgeDep && e.From == b && e.Name == c.Name {
				jc.Edge = &j
				break
			}
		}
	case schema.ObjIndex:
		if c.Op == schema.OpDrop {
			break
		}
		if k := slices.IndexFunc(box.Indexes, func(ix diagram.IndexRow) bool { return ix.Name == c.Name }); k >= 0 {
			jc.Index = &k
		}
	}
	return jc
}

// enumCells finds the rows whose type is the enum "schema.type", or an
// array of it.
func enumCells(sc *diagram.Scene, key string) [][2]int {
	n, ok := parseName(key)
	if !ok {
		return nil
	}
	typ := n.Display()
	var cells [][2]int
	for i := range sc.Boxes {
		for k, r := range sc.Boxes[i].Rows {
			if t := strings.TrimRight(r.Type, "[]"); t == typ {
				cells = append(cells, [2]int{i, k})
			}
		}
	}
	return cells
}
