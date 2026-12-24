package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// Column definitions and column constraints.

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
