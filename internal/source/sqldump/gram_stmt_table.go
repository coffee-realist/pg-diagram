package sqldump

import pg_query "pgdiagram/internal/pgast"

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

// columnDef parses columnDef: ColId Typename [STORAGE s] [COMPRESSION c]
// [OPTIONS (...)] ColQualList.
func (g *gram) columnDef() (*pg_query.Node, error) {
	start := g.peek()
	name, err := g.colID()
	if err != nil {
		return nil, err
	}
	cd := &pg_query.ColumnDef{Colname: name, IsLocal: true, Location: loc(start)}
	if cd.TypeName, err = g.typeName(); err != nil {
		return nil, err
	}
	if g.accept("storage") {
		if cd.StorageName, err = g.colIDOrDefault(); err != nil {
			return nil, err
		}
	}
	if g.accept("compression") {
		if cd.Compression, err = g.colIDOrDefault(); err != nil {
			return nil, err
		}
	}
	if cd.Fdwoptions, err = g.genericOptions(); err != nil {
		return nil, err
	}
	if err := g.colQualList(cd); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_ColumnDef{ColumnDef: cd}}, nil
}

// colIDOrDefault parses ColId | DEFAULT, as STORAGE and COMPRESSION take.
func (g *gram) colIDOrDefault() (string, error) {
	if g.accept("default") {
		return "default", nil
	}
	return g.colID()
}

// columnOptions parses columnOptions: ColId [WITH OPTIONS] ColQualList, a
// column of OF or PARTITION OF without a type.
func (g *gram) columnOptions() (*pg_query.Node, error) {
	start := g.peek()
	name, err := g.colID()
	if err != nil {
		return nil, err
	}
	cd := &pg_query.ColumnDef{Colname: name, IsLocal: true, Location: loc(start)}
	if g.accept("with") {
		if err := g.expect("options"); err != nil {
			return nil, err
		}
	}
	if err := g.colQualList(cd); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_ColumnDef{ColumnDef: cd}}, nil
}

// colQualList parses ColQualList into the constraints and the collation of
// a column, as SplitColQualList separates them.
func (g *gram) colQualList(cd *pg_query.ColumnDef) error {
	for !g.atEOF() && !g.isSelf(",") && !g.isSelf(")") {
		start := g.peek()
		if g.accept("collate") {
			names, err := g.anyName()
			if err != nil {
				return err
			}
			if cd.CollClause != nil {
				return g.errorAt(start, "multiple COLLATE clauses not allowed")
			}
			cd.CollClause = &pg_query.CollateClause{Collname: strNodes(names), Location: loc(start)}
			continue
		}
		c, err := g.colConstraint()
		if err != nil {
			return err
		}
		cd.Constraints = append(cd.Constraints, c)
	}
	return nil
}

func constraintNode(c *pg_query.Constraint) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_Constraint{Constraint: c}}
}

// colConstraint parses ColConstraint: [CONSTRAINT name] ColConstraintElem,
// or a constraint attribute such as DEFERRABLE, which stays in the list
// as its own node.
func (g *gram) colConstraint() (*pg_query.Node, error) {
	if _, err := g.phrase(colConstraintPhrases...); err != nil {
		return nil, err
	}
	start := g.peek()
	at := loc(start)
	attr := func(t pg_query.ConstrType) (*pg_query.Node, error) {
		return constraintNode(&pg_query.Constraint{Contype: t, Location: at}), nil
	}
	switch {
	case g.accept("deferrable"):
		return attr(pg_query.ConstrType_CONSTR_ATTR_DEFERRABLE)
	case g.acceptSeq("not", "deferrable"):
		return attr(pg_query.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE)
	case g.acceptSeq("initially", "deferred"):
		return attr(pg_query.ConstrType_CONSTR_ATTR_DEFERRED)
	case g.acceptSeq("initially", "immediate"):
		return attr(pg_query.ConstrType_CONSTR_ATTR_IMMEDIATE)
	}
	name := ""
	if g.accept("constraint") {
		var err error
		if name, err = g.colID(); err != nil {
			return nil, err
		}
	}
	c, err := g.colConstraintElem()
	if err != nil {
		return nil, err
	}
	c.Conname = name
	if name != "" {
		c.Location = at
	}
	return constraintNode(c), nil
}

// colConstraintPhrases start the alternatives of ColConstraint.
var colConstraintPhrases = words("deferrable", "not deferrable", "initially deferred", "initially immediate",
	"constraint", "not null", "null", "unique", "primary key", "check", "default", "generated", "references")

// colConstraintElem parses ColConstraintElem.
func (g *gram) colConstraintElem() (*pg_query.Constraint, error) {
	if _, err := g.phrase(colConstraintPhrases[5:]...); err != nil {
		return nil, err
	}
	start := g.peek()
	c := &pg_query.Constraint{Location: loc(start)}
	var err error
	switch {
	case g.acceptSeq("not", "null"):
		c.Contype = pg_query.ConstrType_CONSTR_NOTNULL
		c.IsNoInherit, err = g.optPhrase("no inherit")
	case g.accept("null"):
		c.Contype = pg_query.ConstrType_CONSTR_NULL
	case g.accept("unique"):
		c.Contype = pg_query.ConstrType_CONSTR_UNIQUE
		if c.NullsNotDistinct, err = g.optNullsNotDistinct(); err != nil {
			return nil, err
		}
		err = g.indexParameters(c)
	case g.acceptSeq("primary", "key"):
		c.Contype = pg_query.ConstrType_CONSTR_PRIMARY
		err = g.indexParameters(c)
	case g.accept("check"):
		c.Contype = pg_query.ConstrType_CONSTR_CHECK
		if c.RawExpr, err = g.parenExpr(); err != nil {
			return nil, err
		}
		c.IsNoInherit, err = g.optPhrase("no inherit")
		c.InitiallyValid = true
	case g.accept("default"):
		c.Contype = pg_query.ConstrType_CONSTR_DEFAULT
		c.RawExpr, err = g.bExpr()
	case g.accept("generated"):
		err = g.generatedColumn(c)
	case g.accept("references"):
		c.Contype = pg_query.ConstrType_CONSTR_FOREIGN
		err = g.references(c)
		c.InitiallyValid = true
	default:
		return nil, g.syntaxError()
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// parenExpr parses '(' a_expr ')'.
func (g *gram) parenExpr() (*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	return e, g.expectSelf(")")
}

// optNullsNotDistinct parses opt_unique_null_treatment: [NULLS [NOT]
// DISTINCT]; the result is true for NOT DISTINCT.
func (g *gram) optNullsNotDistinct() (bool, error) {
	if !g.accept("nulls") {
		return false, nil
	}
	not := g.accept("not")
	return not, g.expect("distinct")
}

// indexParameters parses opt_definition OptConsTableSpace of a column
// PRIMARY KEY or UNIQUE.
func (g *gram) indexParameters(c *pg_query.Constraint) error {
	var err error
	if c.Options, err = g.optWithDefinition(); err != nil {
		return err
	}
	ok, err := g.optPhrase("using index tablespace")
	if ok {
		c.Indexspace, err = g.colID()
	}
	return err
}

// generatedColumn parses the rest of GENERATED {ALWAYS | BY DEFAULT} AS
// IDENTITY [(options)] or GENERATED ALWAYS AS (expr) STORED.
func (g *gram) generatedColumn(c *pg_query.Constraint) error {
	when := g.peek()
	var err error
	if c.GeneratedWhen, err = g.generatedWhen(); err != nil {
		return err
	}
	if err := g.expect("as"); err != nil {
		return err
	}
	if g.accept("identity") {
		c.Contype = pg_query.ConstrType_CONSTR_IDENTITY
		c.Options, err = g.seqOptList()
		return err
	}
	c.Contype = pg_query.ConstrType_CONSTR_GENERATED
	if c.RawExpr, err = g.parenExpr(); err != nil {
		return err
	}
	if err := g.expect("stored"); err != nil {
		return err
	}
	if c.GeneratedWhen != "a" {
		return g.errorAt(when, "for a generated column, GENERATED ALWAYS must be specified")
	}
	return nil
}

// generatedWhen parses generated_when: ALWAYS ("a") or BY DEFAULT ("d").
func (g *gram) generatedWhen() (string, error) {
	if _, err := g.phrase(words("always", "by default")...); err != nil {
		return "", err
	}
	switch {
	case g.accept("always"):
		return "a", nil
	case g.acceptSeq("by", "default"):
		return "d", nil
	}
	return "", g.syntaxError()
}

// references parses the rest of REFERENCES qualified_name
// [(columns)] key_match key_actions.
func (g *gram) references(c *pg_query.Constraint) error {
	var err error
	if c.Pktable, err = g.qualifiedName(); err != nil {
		return err
	}
	if c.PkAttrs, err = g.optColumnList(); err != nil {
		return err
	}
	c.FkMatchtype = "s"
	if start := g.peek(); g.accept("match") {
		switch {
		case g.accept("full"):
			c.FkMatchtype = "f"
		case g.accept("simple"):
		case g.accept("partial"):
			return g.errorAt(start, "MATCH PARTIAL not yet implemented")
		default:
			return g.syntaxError()
		}
	}
	c.FkUpdAction, c.FkDelAction = "a", "a"
	for seen := map[string]bool{}; g.is("on"); {
		on, event := g.peek(), g.peekAt(1)
		if seen[event.str] || (!isWord(event, "update") && !isWord(event, "delete")) {
			return g.syntaxErrorAt(event)
		}
		seen[event.str] = true
		g.i += 2
		action, cols, err := g.keyAction()
		if err != nil {
			return err
		}
		if event.str == "update" {
			if cols != nil {
				return g.errorAt(on, "a column list with "+fkActionName(action)+" is only supported for ON DELETE actions")
			}
			c.FkUpdAction = action
		} else {
			c.FkDelAction, c.FkDelSetCols = action, cols
		}
	}
	return nil
}

// keyAction parses key_action: NO ACTION, RESTRICT, CASCADE, SET NULL
// [(columns)] or SET DEFAULT [(columns)], as the one-letter code of the
// parse tree.
func (g *gram) keyAction() (string, []*pg_query.Node, error) {
	if _, err := g.phrase(words("no action", "restrict", "cascade", "set null", "set default")...); err != nil {
		return "", nil, err
	}
	switch {
	case g.acceptSeq("no", "action"):
		return "a", nil, nil
	case g.accept("restrict"):
		return "r", nil, nil
	case g.accept("cascade"):
		return "c", nil, nil
	case g.acceptSeq("set", "null"):
		cols, err := g.optColumnList()
		return "n", cols, err
	case g.acceptSeq("set", "default"):
		cols, err := g.optColumnList()
		return "d", cols, err
	}
	return "", nil, g.syntaxError()
}

func fkActionName(a string) string {
	if a == "n" {
		return "SET NULL"
	}
	return "SET DEFAULT"
}
