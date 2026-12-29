package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// DROP of relations, indexes, types and schemas, ALTER INDEX ... RENAME
// and the enum forms of ALTER TYPE: the statements a migration history
// changes the schema with. The other DROP, ALTER INDEX and ALTER TYPE
// forms are skipped.

// dropKinds start the DROP statements: the first ones are parsed, the
// last only told apart (DROP FOREIGN DATA WRAPPER is skipped).
var dropKinds = words("table", "view", "materialized view", "foreign table", "index", "type", "schema",
	"foreign data wrapper")

// dropTypes are the ObjectType of the parsed dropKinds, in their order.
var dropTypes = []pgast.ObjectType{pgast.ObjectTable, pgast.ObjectView, pgast.ObjectMatView,
	pgast.ObjectForeignTable, pgast.ObjectIndex, pgast.ObjectDataType, pgast.ObjectSchema}

// dropStmt parses DROP {TABLE | VIEW | MATERIALIZED VIEW | FOREIGN TABLE |
// INDEX [CONCURRENTLY] | TYPE | SCHEMA} [IF EXISTS] name [, ...] [CASCADE |
// RESTRICT] and skips the other DROP statements. Relations and indexes are
// any_name, types Typename and schemas ColId, as in gram.y.
func (g *gram) dropStmt() (pgast.Node, error) {
	start := g.i
	g.next() // DROP
	k, err := g.phrase(dropKinds...)
	if err != nil {
		return nil, err
	}
	if k < 0 || k >= len(dropTypes) {
		g.i = start
		return g.skipStatement()
	}
	g.i += len(dropKinds[k])
	ds := &pgast.DropStmt{RemoveType: dropTypes[k]}
	if ds.RemoveType == pgast.ObjectIndex {
		ds.Concurrent = g.accept("concurrently")
	}
	ds.MissingOk = g.ifExists()
	for {
		obj, err := g.dropObject(ds.RemoveType)
		if err != nil {
			return nil, err
		}
		ds.Objects = append(ds.Objects, obj)
		if !g.acceptSelf(",") {
			break
		}
	}
	if g.accept("cascade") {
		ds.Behavior = pgast.DropCascade
	} else {
		g.accept("restrict")
	}
	return ds, nil
}

// dropObject parses one name of a DROP of objects of type typ.
func (g *gram) dropObject(typ pgast.ObjectType) (pgast.Node, error) {
	switch typ {
	case pgast.ObjectDataType:
		tn, err := g.typeName()
		if err != nil {
			return nil, err
		}
		return tn, nil
	case pgast.ObjectSchema:
		s, err := g.colID()
		if err != nil {
			return nil, err
		}
		return makeString(s), nil
	}
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	return &pgast.List{Items: strNodes(names)}, nil
}

// alterIndex parses ALTER INDEX [IF EXISTS] name RENAME TO name and skips
// the other ALTER INDEX statements; start is the index of ALTER.
func (g *gram) alterIndex(start int) (pgast.Node, error) {
	g.next() // INDEX
	if g.is("all") {
		g.i = start
		return g.skipStatement() // ALL IN TABLESPACE
	}
	at := &pgast.AlterTableStmt{Objtype: pgast.ObjectIndex, MissingOk: g.ifExists()}
	var err error
	if at.Relation, err = g.qualifiedName(); err != nil {
		return nil, err
	}
	if i, err := g.phrase(alterIndexPhrases...); i < 0 || err != nil {
		if err == nil {
			err = g.syntaxError()
		}
		return nil, err
	}
	if !g.accept("rename") {
		g.i = start
		return g.skipStatement()
	}
	return g.renameRest(at)
}

// alterIndexPhrases start what can follow ALTER INDEX name: the
// subcommands of ALTER TABLE, which the grammar allows there too, and the
// forms of ALTER INDEX alone.
var alterIndexPhrases = append(words("attach partition", "rename", "depends on", "no depends"), alterCmdPhrases...)

// alterTypePhrases start what can follow ALTER TYPE name.
var alterTypePhrases = words("add", "drop attribute", "alter attribute", "rename", "set schema", "set (", "owner to")

// alterType parses ALTER TYPE name ADD VALUE [IF NOT EXISTS] 'v' [BEFORE |
// AFTER 'w'], ALTER TYPE name RENAME VALUE 'a' TO 'b' and ALTER TYPE name
// RENAME TO name, and skips the other ALTER TYPE statements (attributes,
// owner, schema, options); start is the index of ALTER.
func (g *gram) alterType(start int) (pgast.Node, error) {
	g.next() // TYPE
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	if i, err := g.phrase(alterTypePhrases...); i < 0 || err != nil {
		if err == nil {
			err = g.syntaxError()
		}
		return nil, err
	}
	switch {
	case g.accept("add"):
		if g.is("attribute") {
			break
		}
		if err := g.expect("value"); err != nil {
			return nil, err
		}
		return g.addEnumValue(names)
	case g.accept("rename"):
		switch {
		case g.is("attribute"):
		case g.accept("to"):
			rs := &pgast.RenameStmt{RenameType: pgast.ObjectDataType, Object: &pgast.List{Items: strNodes(names)}}
			if rs.Newname, err = g.colID(); err != nil {
				return nil, err
			}
			return rs, nil
		case g.accept("value"):
			ae := &pgast.AlterEnumStmt{TypeName: strNodes(names)}
			if ae.OldVal, err = g.sconst(); err != nil {
				return nil, err
			}
			if err := g.expect("to"); err != nil {
				return nil, err
			}
			if ae.NewVal, err = g.sconst(); err != nil {
				return nil, err
			}
			return ae, nil
		default:
			return nil, g.syntaxError()
		}
	}
	g.i = start
	return g.skipStatement()
}

// addEnumValue parses the rest of ALTER TYPE name ADD VALUE. IF can only
// start IF NOT EXISTS here: a label is a string.
func (g *gram) addEnumValue(names []string) (pgast.Node, error) {
	ae := &pgast.AlterEnumStmt{TypeName: strNodes(names), NewValIsAfter: true}
	if g.accept("if") {
		if err := g.expect("not", "exists"); err != nil {
			return nil, err
		}
		ae.SkipIfNewValExists = true
	}
	var err error
	if ae.NewVal, err = g.sconst(); err != nil {
		return nil, err
	}
	switch {
	case g.accept("before"):
		ae.NewValIsAfter = false
	case g.accept("after"):
	default:
		return ae, nil
	}
	if ae.NewValNeighbor, err = g.sconst(); err != nil {
		return nil, err
	}
	return ae, nil
}

// sconst consumes a string constant (Sconst) and returns its value.
func (g *gram) sconst() (string, error) {
	t := g.peek()
	if t.kind != tString {
		return "", g.syntaxError()
	}
	g.next()
	return t.str, nil
}
