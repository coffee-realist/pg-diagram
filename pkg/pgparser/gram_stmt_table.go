package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// CREATE TABLE, CREATE FOREIGN TABLE and CREATE TABLE AS.

// createTable parses CREATE [persistence] TABLE after OptTemp: a column
// list, OF type, PARTITION OF parent, or AS query.
func (g *gram) createTable(persistence string) (*pg_query.Node, error) {
	g.next() // TABLE
	cs := &pg_query.CreateStmt{Oncommit: pg_query.OnCommitAction_ONCOMMIT_NOOP}
	var err error
	if cs.IfNotExists, err = g.ifNotExists(); err != nil {
		return nil, err
	}
	rel, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	rel.Relpersistence = persistence
	cs.Relation = rel
	switch {
	case g.isCreateTableAs():
		return g.createTableAs(rel, cs.IfNotExists)
	case g.accept("of"):
		start := g.peek()
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		cs.OfTypename = &pg_query.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)}
		if cs.TableElts, err = g.optTypedTableElements(); err != nil {
			return nil, err
		}
	case g.accept("partition"):
		if err := g.partitionOf(cs); err != nil {
			return nil, err
		}
	default:
		if cs.TableElts, err = g.tableElements(); err != nil {
			return nil, err
		}
		if g.accept("inherits") {
			if err := g.expectSelf("("); err != nil {
				return nil, err
			}
			if cs.InhRelations, err = g.qualifiedNameList(); err != nil {
				return nil, err
			}
			if err := g.expectSelf(")"); err != nil {
				return nil, err
			}
		}
	}
	if err := g.createTableTail(cs); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_CreateStmt{CreateStmt: cs}}, nil
}

// partitionOf parses the rest of PARTITION OF parent [(elements)]
// PartitionBoundSpec.
func (g *gram) partitionOf(cs *pg_query.CreateStmt) error {
	if err := g.expect("of"); err != nil {
		return err
	}
	parent, err := g.qualifiedName()
	if err != nil {
		return err
	}
	cs.InhRelations = []*pg_query.Node{rangeVarNode(parent)}
	if cs.TableElts, err = g.optTypedTableElements(); err != nil {
		return err
	}
	cs.Partbound, err = g.partitionBoundSpec()
	return err
}

// createTableTail parses what follows the elements of CREATE TABLE:
// OptPartitionSpec, USING method, OptWith, OnCommitOption and
// OptTableSpace.
func (g *gram) createTableTail(cs *pg_query.CreateStmt) error {
	var err error
	if g.is("partition") {
		if cs.Partspec, err = g.partitionSpec(); err != nil {
			return err
		}
	}
	if g.accept("using") {
		if cs.AccessMethod, err = g.colID(); err != nil {
			return err
		}
	}
	if cs.Options, err = g.optWith(); err != nil {
		return err
	}
	if cs.Oncommit, err = g.onCommit(); err != nil {
		return err
	}
	cs.Tablespacename, err = g.optTableSpace()
	return err
}

// optWith parses OptWith: WITH reloptions, WITHOUT OIDS or nothing.
func (g *gram) optWith() ([]*pg_query.Node, error) {
	if g.accept("without") {
		return nil, g.expect("oids")
	}
	if !g.accept("with") {
		return nil, nil
	}
	return g.reloptions()
}

// onCommit parses OnCommitOption.
func (g *gram) onCommit() (pg_query.OnCommitAction, error) {
	if !g.accept("on") {
		return pg_query.OnCommitAction_ONCOMMIT_NOOP, nil
	}
	if err := g.expect("commit"); err != nil {
		return 0, err
	}
	switch {
	case g.accept("drop"):
		return pg_query.OnCommitAction_ONCOMMIT_DROP, nil
	case g.accept("delete"):
		return pg_query.OnCommitAction_ONCOMMIT_DELETE_ROWS, g.expect("rows")
	case g.accept("preserve"):
		return pg_query.OnCommitAction_ONCOMMIT_PRESERVE_ROWS, g.expect("rows")
	}
	return 0, g.syntaxError()
}

// isCreateTableAs tells CREATE TABLE name [(columns)] AS from a table
// definition: AS right after the name, or a first column without a type,
// which PostgreSQL's parser takes for the column list of CREATE TABLE AS
// (and so reports errors in it where CREATE TABLE AS has them).
func (g *gram) isCreateTableAs() bool {
	if g.is("as") {
		return true
	}
	next := g.peekAt(2)
	return g.isSelf("(") && isColID(g.peekAt(1)) && next.kind == tSelf && (next.str == "," || next.str == ")")
}

// createTableAs parses the rest of CREATE TABLE ... AS query [WITH [NO]
// DATA] after the table name: create_as_target and the query.
func (g *gram) createTableAs(rel *pg_query.RangeVar, ifNotExists bool) (*pg_query.Node, error) {
	into := &pg_query.IntoClause{Rel: rel}
	var err error
	if into.ColNames, err = g.optColumnList(); err != nil {
		return nil, err
	}
	if g.accept("using") {
		if into.AccessMethod, err = g.colID(); err != nil {
			return nil, err
		}
	}
	if into.Options, err = g.optWith(); err != nil {
		return nil, err
	}
	if into.OnCommit, err = g.onCommit(); err != nil {
		return nil, err
	}
	if into.TableSpaceName, err = g.optTableSpace(); err != nil {
		return nil, err
	}
	return g.createAsQuery(into, pg_query.ObjectType_OBJECT_TABLE, ifNotExists)
}

// createAsQuery parses AS SelectStmt opt_with_data, the end of CREATE
// TABLE AS and CREATE MATERIALIZED VIEW. AS EXECUTE is not a schema
// statement and is skipped.
func (g *gram) createAsQuery(into *pg_query.IntoClause, objtype pg_query.ObjectType, ifNotExists bool) (*pg_query.Node, error) {
	if err := g.expect("as"); err != nil {
		return nil, err
	}
	if g.is("execute") {
		return g.skipStatement()
	}
	query, err := g.selectStmt()
	if err != nil {
		return nil, err
	}
	if g.accept("with") {
		into.SkipData = g.accept("no")
		if err := g.expect("data"); err != nil {
			return nil, err
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_CreateTableAsStmt{CreateTableAsStmt: &pg_query.CreateTableAsStmt{
		Query: query, Into: into, Objtype: objtype, IfNotExists: ifNotExists,
	}}}, nil
}

// createForeignTable parses CREATE FOREIGN TABLE: columns or PARTITION OF,
// SERVER name and OPTIONS.
func (g *gram) createForeignTable() (*pg_query.Node, error) {
	g.i += 2 // FOREIGN TABLE
	cs := &pg_query.CreateStmt{Oncommit: pg_query.OnCommitAction_ONCOMMIT_NOOP}
	var err error
	if cs.IfNotExists, err = g.ifNotExists(); err != nil {
		return nil, err
	}
	if cs.Relation, err = g.qualifiedName(); err != nil {
		return nil, err
	}
	if g.accept("partition") {
		if err := g.partitionOf(cs); err != nil {
			return nil, err
		}
	} else {
		if cs.TableElts, err = g.tableElements(); err != nil {
			return nil, err
		}
		if g.accept("inherits") {
			if err := g.expectSelf("("); err != nil {
				return nil, err
			}
			if cs.InhRelations, err = g.qualifiedNameList(); err != nil {
				return nil, err
			}
			if err := g.expectSelf(")"); err != nil {
				return nil, err
			}
		}
	}
	if err := g.expect("server"); err != nil {
		return nil, err
	}
	fs := &pg_query.CreateForeignTableStmt{BaseStmt: cs}
	if fs.Servername, err = g.colID(); err != nil {
		return nil, err
	}
	if fs.Options, err = g.genericOptions(); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_CreateForeignTableStmt{CreateForeignTableStmt: fs}}, nil
}

// tableElements parses '(' OptTableElementList ')'.
func (g *gram) tableElements() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var elts []*pg_query.Node
	for !g.isSelf(")") || len(elts) > 0 {
		e, err := g.tableElement()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
		if !g.acceptSelf(",") {
			break
		}
	}
	return elts, g.expectSelf(")")
}

// tableElement parses TableElement: a column, LIKE or a table constraint.
func (g *gram) tableElement() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	switch {
	case g.is("like"):
		return g.tableLike()
	case g.isTableConstraint():
		return g.tableConstraint()
	}
	return g.columnDef()
}

// isTableConstraint reports whether a table constraint starts here.
// EXCLUDE is unreserved: it starts a constraint only before USING or a
// parenthesis.
func (g *gram) isTableConstraint() bool {
	switch {
	case g.is("constraint"), g.is("check"), g.is("unique"), g.is("primary"), g.is("foreign"):
		return true
	case g.is("exclude"):
		return g.isAt(1, "using") || g.isSelfNext("(")
	}
	return false
}

// optTypedTableElements parses OptTypedTableElementList of OF and
// PARTITION OF: columns without types, and table constraints.
func (g *gram) optTypedTableElements() ([]*pg_query.Node, error) {
	if !g.acceptSelf("(") {
		return nil, nil
	}
	var elts []*pg_query.Node
	for {
		var e *pg_query.Node
		var err error
		if g.isTableConstraint() {
			e, err = g.tableConstraint()
		} else {
			e, err = g.columnOptions()
		}
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
		if !g.acceptSelf(",") {
			break
		}
	}
	return elts, g.expectSelf(")")
}

// likeOptions are the bits of TableLikeOption (CREATE_TABLE_LIKE_*).
var likeOptions = map[string]uint32{
	"comments":    1 << 0,
	"compression": 1 << 1,
	"constraints": 1 << 2,
	"defaults":    1 << 3,
	"generated":   1 << 4,
	"identity":    1 << 5,
	"indexes":     1 << 6,
	"statistics":  1 << 7,
	"storage":     1 << 8,
	"all":         1<<31 - 1,
}

// tableLike parses LIKE qualified_name {INCLUDING | EXCLUDING option}.
func (g *gram) tableLike() (*pg_query.Node, error) {
	g.next() // LIKE
	rel, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	tl := &pg_query.TableLikeClause{Relation: rel}
	for g.is("including") || g.is("excluding") {
		including := g.next().str == "including"
		t := g.peek()
		bits, ok := likeOptions[t.str]
		if !ok || (t.kind != tIdent && t.kind != tKeyword) {
			return nil, g.syntaxError()
		}
		g.next()
		if including {
			tl.Options |= bits
		} else {
			tl.Options &^= bits
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_TableLikeClause{TableLikeClause: tl}}, nil
}
