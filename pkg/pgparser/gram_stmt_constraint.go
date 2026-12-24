package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// Table constraints and partitioning clauses.

// Bits of ConstraintAttributeSpec (CAS_* in gram.y).
const (
	casNotDeferrable = 1 << iota
	casDeferrable
	casInitiallyImmediate
	casInitiallyDeferred
	casNotValid
	casNoInherit
)

// tableConstraint parses TableConstraint: [CONSTRAINT name]
// ConstraintElem.
func (g *gram) tableConstraint() (*pg_query.Node, error) {
	start := g.peek()
	name := ""
	if g.accept("constraint") {
		var err error
		if name, err = g.colID(); err != nil {
			return nil, err
		}
	}
	c, err := g.constraintElem()
	if err != nil {
		return nil, err
	}
	c.Conname = name
	if name != "" {
		c.Location = loc(start)
	}
	return constraintNode(c), nil
}

// constraintElem parses ConstraintElem: CHECK, UNIQUE, PRIMARY KEY,
// EXCLUDE or FOREIGN KEY with their attributes.
func (g *gram) constraintElem() (*pg_query.Constraint, error) {
	if _, err := g.phrase(words("check", "unique", "primary key", "exclude", "foreign key")...); err != nil {
		return nil, err
	}
	start := g.peek()
	c := &pg_query.Constraint{Location: loc(start)}
	var err error
	switch {
	case g.accept("check"):
		c.Contype = pg_query.ConstrType_CONSTR_CHECK
		if c.RawExpr, err = g.parenExpr(); err != nil {
			return nil, err
		}
		err = g.constraintAttributes(c, "CHECK", &c.SkipValidation, &c.IsNoInherit)
		c.InitiallyValid = !c.SkipValidation
	case g.accept("unique"):
		c.Contype = pg_query.ConstrType_CONSTR_UNIQUE
		err = g.keyConstraint(c, "UNIQUE")
	case g.acceptSeq("primary", "key"):
		c.Contype = pg_query.ConstrType_CONSTR_PRIMARY
		err = g.keyConstraint(c, "PRIMARY KEY")
	case g.accept("exclude"):
		c.Contype = pg_query.ConstrType_CONSTR_EXCLUSION
		err = g.exclusionConstraint(c)
	case g.acceptSeq("foreign", "key"):
		c.Contype = pg_query.ConstrType_CONSTR_FOREIGN
		if c.FkAttrs, err = g.columnList(); err != nil {
			return nil, err
		}
		if err := g.expect("references"); err != nil {
			return nil, err
		}
		if err := g.references(c); err != nil {
			return nil, err
		}
		err = g.constraintAttributes(c, "FOREIGN KEY", &c.SkipValidation, nil)
		c.InitiallyValid = !c.SkipValidation
	default:
		return nil, g.syntaxError()
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// keyConstraint parses the rest of a table UNIQUE or PRIMARY KEY: USING
// INDEX name, or the columns with INCLUDE, WITH and USING INDEX
// TABLESPACE; then the attributes.
func (g *gram) keyConstraint(c *pg_query.Constraint, what string) error {
	ok, err := g.optPhrase("using index")
	if err != nil {
		return err
	}
	if ok {
		if c.Indexname, err = g.colID(); err != nil {
			return err
		}
		return g.constraintAttributes(c, what, nil, nil)
	}
	if c.Contype == pg_query.ConstrType_CONSTR_UNIQUE {
		if c.NullsNotDistinct, err = g.optNullsNotDistinct(); err != nil {
			return err
		}
	}
	if c.Keys, err = g.columnList(); err != nil {
		return err
	}
	if err := g.optInclude(c); err != nil {
		return err
	}
	if err := g.indexParameters(c); err != nil {
		return err
	}
	return g.constraintAttributes(c, what, nil, nil)
}

// optInclude parses opt_c_include: [INCLUDE (columns)].
func (g *gram) optInclude(c *pg_query.Constraint) error {
	if !g.accept("include") {
		return nil
	}
	var err error
	c.Including, err = g.columnList()
	return err
}

// exclusionConstraint parses the rest of EXCLUDE [USING method] ( elem
// WITH operator, ... ) [INCLUDE] [WITH] [USING INDEX TABLESPACE]
// [WHERE (pred)] attributes.
func (g *gram) exclusionConstraint(c *pg_query.Constraint) error {
	c.AccessMethod = defaultIndexType
	var err error
	if g.accept("using") {
		if c.AccessMethod, err = g.colID(); err != nil {
			return err
		}
	}
	if err := g.expectSelf("("); err != nil {
		return err
	}
	for {
		el, err := g.indexElem()
		if err != nil {
			return err
		}
		if err := g.expect("with"); err != nil {
			return err
		}
		var op []*pg_query.Node
		// OPERATOR is also a name: operator.= is an operator in schema
		// "operator".
		if g.is("operator") && !g.isSelfNext(".") {
			g.next()
			if err := g.expectSelf("("); err != nil {
				return err
			}
			if op, err = g.anyOperator(); err != nil {
				return err
			}
			if err := g.expectSelf(")"); err != nil {
				return err
			}
		} else if op, err = g.anyOperator(); err != nil {
			return err
		}
		c.Exclusions = append(c.Exclusions, listNode([]*pg_query.Node{el, listNode(op)}))
		if !g.acceptSelf(",") {
			break
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return err
	}
	if err := g.optInclude(c); err != nil {
		return err
	}
	if err := g.indexParameters(c); err != nil {
		return err
	}
	if g.accept("where") {
		if c.WhereClause, err = g.parenExpr(); err != nil {
			return err
		}
	}
	return g.constraintAttributes(c, "EXCLUDE", nil, nil)
}

// casPhrases are the phrases of ConstraintAttributeElem.
var casPhrases = words("not deferrable", "deferrable", "initially immediate", "initially deferred", "not valid", "no inherit")

// constraintAttributes parses ConstraintAttributeSpec and applies it as
// processCASbits does: notValid and noInherit are nil where the
// constraint type does not allow those attributes; deferral is allowed
// for all but CHECK.
func (g *gram) constraintAttributes(c *pg_query.Constraint, what string, notValid, noInherit *bool) error {
	start := g.peek()
	bits := 0
	for {
		if i, err := g.phrase(casPhrases...); i < 0 || err != nil {
			if err != nil {
				return err
			}
			break
		}
		t := g.peek()
		var b int
		switch {
		case g.acceptSeq("not", "deferrable"):
			b = casNotDeferrable
		case g.accept("deferrable"):
			b = casDeferrable
		case g.acceptSeq("initially", "immediate"):
			b = casInitiallyImmediate
		case g.acceptSeq("initially", "deferred"):
			b = casInitiallyDeferred
		case g.acceptSeq("not", "valid"):
			b = casNotValid
		case g.acceptSeq("no", "inherit"):
			b = casNoInherit
		}
		if b == 0 {
			break
		}
		bits |= b
		switch {
		case bits&(casNotDeferrable|casInitiallyDeferred) == casNotDeferrable|casInitiallyDeferred:
			return g.errorAt(t, "constraint declared INITIALLY DEFERRED must be DEFERRABLE")
		case bits&(casNotDeferrable|casDeferrable) == casNotDeferrable|casDeferrable,
			bits&(casInitiallyImmediate|casInitiallyDeferred) == casInitiallyImmediate|casInitiallyDeferred:
			return g.errorAt(t, "conflicting constraint properties")
		}
	}
	deferrable := c.Contype != pg_query.ConstrType_CONSTR_CHECK
	if bits&(casDeferrable|casInitiallyDeferred) != 0 {
		if !deferrable {
			return g.errorAt(start, what+" constraints cannot be marked DEFERRABLE")
		}
		c.Deferrable = true
	}
	if bits&casInitiallyDeferred != 0 {
		c.Initdeferred = true
	}
	if bits&casNotValid != 0 {
		if notValid == nil {
			return g.errorAt(start, what+" constraints cannot be marked NOT VALID")
		}
		*notValid = true
	}
	if bits&casNoInherit != 0 {
		if noInherit == nil {
			return g.errorAt(start, what+" constraints cannot be marked NO INHERIT")
		}
		*noInherit = true
	}
	return nil
}

// partitionStrategies maps the strategy names of PARTITION BY.
var partitionStrategies = map[string]pg_query.PartitionStrategy{
	"list":  pg_query.PartitionStrategy_PARTITION_STRATEGY_LIST,
	"range": pg_query.PartitionStrategy_PARTITION_STRATEGY_RANGE,
	"hash":  pg_query.PartitionStrategy_PARTITION_STRATEGY_HASH,
}

// partitionSpec parses PARTITION BY strategy ( part_elem, ... ).
func (g *gram) partitionSpec() (*pg_query.PartitionSpec, error) {
	start := g.peek()
	g.next() // PARTITION
	if err := g.expect("by"); err != nil {
		return nil, err
	}
	st := g.peek()
	name, err := g.colID()
	if err != nil {
		return nil, err
	}
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	ps := &pg_query.PartitionSpec{Location: loc(start)}
	for {
		pe, err := g.partElem()
		if err != nil {
			return nil, err
		}
		ps.PartParams = append(ps.PartParams, pe)
		if !g.acceptSelf(",") {
			break
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	strategy, ok := partitionStrategies[name]
	if !ok {
		return nil, g.errorAt(st, `unrecognized partitioning strategy "`+name+`"`)
	}
	ps.Strategy = strategy
	return ps, nil
}

// partElem parses part_elem: a column, a function call or a parenthesized
// expression, with an optional collation and operator class.
func (g *gram) partElem() (*pg_query.Node, error) {
	start := g.peek()
	pe := &pg_query.PartitionElem{Location: loc(start)}
	expr, name, err := g.elemKey()
	if err != nil {
		return nil, err
	}
	pe.Expr, pe.Name = expr, name
	if pe.Collation = unwrapCollate(&pe.Expr, start); pe.Collation == nil {
		if pe.Collation, err = g.optCollate(); err != nil {
			return nil, err
		}
	}
	if isColID(g.peek()) {
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		pe.Opclass = strNodes(names)
	}
	return &pg_query.Node{Node: &pg_query.Node_PartitionElem{PartitionElem: pe}}, nil
}

// elemKey parses the key of an index or partition element: a column name,
// a parenthesized expression or a function call.
func (g *gram) elemKey() (*pg_query.Node, string, error) {
	if g.isSelf("(") {
		e, err := g.parenExpr()
		return e, "", err
	}
	if isColID(g.peek()) && !g.isSelfNext("(") && !g.isSelfNext(".") && !g.isLookahead() {
		return nil, g.next().str, nil
	}
	e, err := g.aExpr()
	return e, "", err
}

// unwrapCollate undoes what the expression parser makes of a function call
// followed by COLLATE: in an element the collation belongs to the element.
// It returns the collation names, or nil.
func unwrapCollate(expr **pg_query.Node, start token) []*pg_query.Node {
	if *expr == nil || (start.kind == tSelf && start.str == "(") {
		return nil
	}
	cc := (*expr).GetCollateClause()
	if cc == nil {
		return nil
	}
	*expr = cc.GetArg()
	return cc.GetCollname()
}

// optCollate parses opt_collate: [COLLATE any_name].
func (g *gram) optCollate() ([]*pg_query.Node, error) {
	if !g.accept("collate") {
		return nil, nil
	}
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	return strNodes(names), nil
}

// partitionBoundSpec parses PartitionBoundSpec: FOR VALUES WITH, IN or
// FROM ... TO, or DEFAULT.
func (g *gram) partitionBoundSpec() (*pg_query.PartitionBoundSpec, error) {
	start := g.peek()
	if g.accept("default") {
		return &pg_query.PartitionBoundSpec{IsDefault: true, Location: loc(start)}, nil
	}
	if err := g.expect("for", "values"); err != nil {
		return nil, err
	}
	at := g.peek()
	pb := &pg_query.PartitionBoundSpec{Location: loc(at)}
	var err error
	switch {
	case g.accept("with"):
		pb.Strategy = "h"
		err = g.hashBound(pb)
	case g.accept("in"):
		pb.Strategy = "l"
		pb.Listdatums, err = g.parenExprList()
	case g.accept("from"):
		pb.Strategy = "r"
		if pb.Lowerdatums, err = g.parenExprList(); err != nil {
			return nil, err
		}
		if err := g.expect("to"); err != nil {
			return nil, err
		}
		pb.Upperdatums, err = g.parenExprList()
	default:
		return nil, g.syntaxError()
	}
	if err != nil {
		return nil, err
	}
	return pb, nil
}

// hashBound parses '(' name Iconst, ... ')' of FOR VALUES WITH and checks
// it has one modulus and one remainder.
func (g *gram) hashBound(pb *pg_query.PartitionBoundSpec) error {
	if err := g.expectSelf("("); err != nil {
		return err
	}
	// The whole list is parsed before it is checked, as in gram.y.
	var names, values []token
	for {
		name := g.peek()
		if !isNonReservedWord(name) {
			return g.syntaxError()
		}
		g.next()
		v := g.peek()
		if v.kind != tInt {
			return g.syntaxError()
		}
		g.next()
		names, values = append(names, name), append(values, v)
		if !g.acceptSelf(",") {
			break
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return err
	}
	modulus, remainder := int64(-1), int64(-1)
	for k, name := range names {
		v := values[k]
		switch {
		case name.str == "modulus" && modulus != -1:
			return g.errorAt(name, "modulus for hash partition provided more than once")
		case name.str == "modulus":
			modulus = v.ival
		case name.str == "remainder" && remainder != -1:
			return g.errorAt(name, "remainder for hash partition provided more than once")
		case name.str == "remainder":
			remainder = v.ival
		default:
			return g.errorAt(name, `unrecognized hash partition bound specification "`+name.str+`"`)
		}
	}
	// PostgreSQL reports these two without a position.
	switch {
	case modulus == -1:
		return &SyntaxError{Pos: -1, Msg: "modulus for hash partition must be specified"}
	case remainder == -1:
		return &SyntaxError{Pos: -1, Msg: "remainder for hash partition must be specified"}
	}
	pb.Modulus, pb.Remainder = int32(modulus), int32(remainder)
	return nil
}

// parenExprList parses '(' a_expr, ... ')'.
func (g *gram) parenExprList() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var out []*pg_query.Node
	for {
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		out = append(out, e)
		if !g.acceptSelf(",") {
			break
		}
	}
	return out, g.expectSelf(")")
}
