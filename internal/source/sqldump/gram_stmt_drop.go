package sqldump

import pg_query "pgdiagram/internal/pgast"

// DROP of relations, indexes, types and schemas, ALTER INDEX ... RENAME
// and the enum forms of ALTER TYPE: the statements a migration history
// changes the schema with. The other DROP, ALTER INDEX and ALTER TYPE
// forms are skipped.

// dropKinds start the DROP statements: the first ones are parsed, the
// last only told apart (DROP FOREIGN DATA WRAPPER is skipped).
var dropKinds = words("table", "view", "materialized view", "foreign table", "index", "type", "schema",
	"foreign data wrapper")

// dropTypes are the ObjectType of the parsed dropKinds, in their order.
var dropTypes = []pg_query.ObjectType{pg_query.ObjectType_OBJECT_TABLE, pg_query.ObjectType_OBJECT_VIEW,
	pg_query.ObjectType_OBJECT_MATVIEW, pg_query.ObjectType_OBJECT_FOREIGN_TABLE, pg_query.ObjectType_OBJECT_INDEX,
	pg_query.ObjectType_OBJECT_TYPE, pg_query.ObjectType_OBJECT_SCHEMA}

// dropStmt parses DROP {TABLE | VIEW | MATERIALIZED VIEW | FOREIGN TABLE |
// INDEX [CONCURRENTLY] | TYPE | SCHEMA} [IF EXISTS] name [, ...] [CASCADE |
// RESTRICT] and skips the other DROP statements. Relations and indexes are
// any_name, types Typename and schemas ColId, as in gram.y.
func (g *gram) dropStmt() (*pg_query.Node, error) {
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
	ds := &pg_query.DropStmt{RemoveType: dropTypes[k], Behavior: pg_query.DropBehavior_DROP_RESTRICT}
	if ds.RemoveType == pg_query.ObjectType_OBJECT_INDEX {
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
		ds.Behavior = pg_query.DropBehavior_DROP_CASCADE
	} else {
		g.accept("restrict")
	}
	return &pg_query.Node{Node: &pg_query.Node_DropStmt{DropStmt: ds}}, nil
}

// dropObject parses one name of a DROP of objects of type typ.
func (g *gram) dropObject(typ pg_query.ObjectType) (*pg_query.Node, error) {
	switch typ {
	case pg_query.ObjectType_OBJECT_TYPE:
		tn, err := g.typeName()
		if err != nil {
			return nil, err
		}
		return &pg_query.Node{Node: &pg_query.Node_TypeName{TypeName: tn}}, nil
	case pg_query.ObjectType_OBJECT_SCHEMA:
		s, err := g.colID()
		if err != nil {
			return nil, err
		}
		return pg_query.MakeStrNode(s), nil
	}
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	return pg_query.MakeListNode(strNodes(names)), nil
}

// alterIndex parses ALTER INDEX [IF EXISTS] name RENAME TO name and skips
// the other ALTER INDEX statements; start is the index of ALTER.
func (g *gram) alterIndex(start int) (*pg_query.Node, error) {
	g.next() // INDEX
	if g.is("all") {
		g.i = start
		return g.skipStatement() // ALL IN TABLESPACE
	}
	at := &pg_query.AlterTableStmt{Objtype: pg_query.ObjectType_OBJECT_INDEX, MissingOk: g.ifExists()}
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
func (g *gram) alterType(start int) (*pg_query.Node, error) {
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
			rs := &pg_query.RenameStmt{
				RenameType: pg_query.ObjectType_OBJECT_TYPE, RelationType: pg_query.ObjectType_OBJECT_ACCESS_METHOD,
				Object: pg_query.MakeListNode(strNodes(names)), Behavior: pg_query.DropBehavior_DROP_RESTRICT,
			}
			if rs.Newname, err = g.colID(); err != nil {
				return nil, err
			}
			return &pg_query.Node{Node: &pg_query.Node_RenameStmt{RenameStmt: rs}}, nil
		case g.accept("value"):
			ae := &pg_query.AlterEnumStmt{TypeName: strNodes(names)}
			if ae.OldVal, err = g.sconst(); err != nil {
				return nil, err
			}
			if err := g.expect("to"); err != nil {
				return nil, err
			}
			if ae.NewVal, err = g.sconst(); err != nil {
				return nil, err
			}
			return &pg_query.Node{Node: &pg_query.Node_AlterEnumStmt{AlterEnumStmt: ae}}, nil
		default:
			return nil, g.syntaxError()
		}
	}
	g.i = start
	return g.skipStatement()
}

// addEnumValue parses the rest of ALTER TYPE name ADD VALUE. IF can only
// start IF NOT EXISTS here: a label is a string.
func (g *gram) addEnumValue(names []string) (*pg_query.Node, error) {
	ae := &pg_query.AlterEnumStmt{TypeName: strNodes(names), NewValIsAfter: true}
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
		return &pg_query.Node{Node: &pg_query.Node_AlterEnumStmt{AlterEnumStmt: ae}}, nil
	}
	if ae.NewValNeighbor, err = g.sconst(); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_AlterEnumStmt{AlterEnumStmt: ae}}, nil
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
