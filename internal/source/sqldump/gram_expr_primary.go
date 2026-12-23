package sqldump

import pg_query "pgdiagram/internal/pgast"

// cExpr parses c_expr: constants, column references, parameters,
// parenthesised expressions, rows, subqueries, CASE, ARRAY and function
// calls, with their subscripts and field selections.
func (g *gram) cExpr() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	t := g.peek()
	switch t.kind {
	case tInt:
		g.next()
		return makeAConst(t.ival, loc(t)), nil
	case tFloat:
		g.next()
		return makeFloatConst(t.str, loc(t)), nil
	case tString:
		g.next()
		return pg_query.MakeAConstStrNode(t.str, loc(t)), nil
	case tBitStr:
		g.next()
		return makeBitStringConst(t.str, loc(t)), nil
	case tParam:
		g.next()
		p := &pg_query.Node{Node: &pg_query.Node_ParamRef{ParamRef: &pg_query.ParamRef{Number: int32(t.ival), Location: loc(t)}}} //nolint:gosec // the lexer limits $n to int32
		return g.optIndirection(p)
	case tSelf:
		if t.str == "(" {
			return g.parenExpr()
		}
	case tKeyword, tIdent, tQIdent:
		return g.wordExpr()
	}
	return nil, g.syntaxError()
}

// parenResult is what a parenthesis holds: a subquery, one expression or
// the expressions of an implicit row.
type parenResult struct {
	sel   *pg_query.SelectStmt
	expr  *pg_query.Node
	row   []*pg_query.Node
	open  token // the "("
	comma token // the first comma of a row
}

// startsSelect reports whether a SELECT, VALUES, TABLE or WITH starts here.
func (g *gram) startsSelect() bool {
	t := g.peek()
	return t.kind == tKeyword && (t.str == "select" || t.str == "values" || t.str == "table" || t.str == "with")
}

// parenOrSelect parses a parenthesis whose contents gram.y tells apart only
// after reading them: select_with_parens, '(' a_expr ')' or an implicit row
// '(' expr_list ')'. A nested parenthesis is parsed first and then decides,
// by what follows it, whether it starts a subquery or an expression, so
// nothing is parsed twice.
func (g *gram) parenOrSelect() (parenResult, error) {
	if err := g.enter(); err != nil {
		return parenResult{}, err
	}
	defer g.leave()
	r := parenResult{open: g.peek()}
	if err := g.expectSelf("("); err != nil {
		return r, err
	}
	var first *pg_query.Node
	switch {
	case g.startsSelect():
		sel, err := g.selectBody()
		if err != nil {
			return r, err
		}
		r.sel = sel
		return r, g.expectSelf(")")
	case g.isSelf("("):
		inner, err := g.parenOrSelect()
		if err != nil {
			return r, err
		}
		if inner.sel != nil {
			if g.acceptSelf(")") {
				r.sel = inner.sel
				return r, nil
			}
			if g.isSelectTail() {
				sel, err := g.selectContinue(inner.sel)
				if err != nil {
					return r, err
				}
				r.sel = sel
				return r, g.expectSelf(")")
			}
		}
		if first, err = g.parenAsCExpr(inner); err != nil {
			return r, err
		}
		if first, err = g.exprRest(first, precOr, false); err != nil {
			return r, err
		}
	default:
		var err error
		if first, err = g.aExpr(); err != nil {
			return r, err
		}
	}
	if g.isSelf(",") {
		r.comma = g.peek()
		r.row = []*pg_query.Node{first}
		for g.acceptSelf(",") {
			e, err := g.aExpr()
			if err != nil {
				return r, err
			}
			r.row = append(r.row, e)
		}
	} else {
		r.expr = first
	}
	return r, g.expectSelf(")")
}

// parenAsCExpr turns a parsed parenthesis into the c_expr it is: a scalar
// subquery or the expression with its indirection, or an implicit row.
func (g *gram) parenAsCExpr(r parenResult) (*pg_query.Node, error) {
	switch {
	case r.sel != nil:
		return g.optIndirection(makeSubLink(pg_query.SubLinkType_EXPR_SUBLINK, nil, nil, r.sel, loc(r.open)))
	case r.row != nil:
		return g.optOverlaps(makeRowExpr(r.row, pg_query.CoercionForm_COERCE_IMPLICIT_CAST, loc(r.open)))
	}
	return g.optIndirection(r.expr)
}

// parenExpr parses a c_expr that starts with a parenthesis.
func (g *gram) parenExpr() (*pg_query.Node, error) {
	r, err := g.parenOrSelect()
	if err != nil {
		return nil, err
	}
	return g.parenAsCExpr(r)
}

// optIndirection parses opt_indirection after arg and wraps arg in an
// A_Indirection if there is any.
func (g *gram) optIndirection(arg *pg_query.Node) (*pg_query.Node, error) {
	ind, err := g.indirection()
	if err != nil || len(ind) == 0 {
		return arg, err
	}
	if err := g.checkIndirection(ind); err != nil {
		return nil, err
	}
	return makeIndirection(arg, ind), nil
}

// indirection parses indirection elements: .name, .*, [i] and [a:b].
func (g *gram) indirection() ([]*pg_query.Node, error) {
	var ind []*pg_query.Node
	for {
		switch {
		case g.isSelf("."):
			g.next()
			if g.acceptSelf("*") {
				ind = append(ind, &pg_query.Node{Node: &pg_query.Node_AStar{AStar: &pg_query.A_Star{}}})
				continue
			}
			s, err := g.colLabel()
			if err != nil {
				return nil, err
			}
			ind = append(ind, pg_query.MakeStrNode(s))
		case g.isSelf("["):
			n, err := g.subscript()
			if err != nil {
				return nil, err
			}
			ind = append(ind, n)
		default:
			return ind, nil
		}
	}
}

// subscript parses '[' a_expr ']' or '[' [a_expr] ':' [a_expr] ']'.
func (g *gram) subscript() (*pg_query.Node, error) {
	g.next()
	ai := &pg_query.A_Indices{}
	var err error
	if !g.isSelf(":") {
		if ai.Uidx, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	if g.acceptSelf(":") {
		ai.IsSlice, ai.Lidx, ai.Uidx = true, ai.Uidx, nil
		if !g.isSelf("]") {
			if ai.Uidx, err = g.aExpr(); err != nil {
				return nil, err
			}
		}
	}
	if err := g.expectSelf("]"); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_AIndices{AIndices: ai}}, nil
}

// checkIndirection is check_indirection: "*" only at the end.
func (g *gram) checkIndirection(ind []*pg_query.Node) error {
	for i, n := range ind {
		if n.GetAStar() != nil && i < len(ind)-1 {
			return g.errorAt(g.peek(), `improper use of "*"`)
		}
	}
	return nil
}

// columnRef is makeColumnRef: the leading names and "*" become the fields
// of a ColumnRef; from the first subscript on, the rest wraps it in an
// A_Indirection.
func (g *gram) columnRef(first string, ind []*pg_query.Node, location int32) (*pg_query.Node, error) {
	if err := g.checkIndirection(ind); err != nil {
		return nil, err
	}
	fields := []*pg_query.Node{pg_query.MakeStrNode(first)}
	for i, n := range ind {
		if n.GetAIndices() != nil {
			cr := makeColumnRefNode(append(fields, ind[:i]...), location)
			return makeIndirection(cr, ind[i:]), nil
		}
	}
	return makeColumnRefNode(append(fields, ind...), location), nil
}

// optOverlaps parses "row OVERLAPS row" after a row constructor.
func (g *gram) optOverlaps(left *pg_query.Node) (*pg_query.Node, error) {
	t := g.peek()
	if t.kind != tKeyword || t.str != "overlaps" {
		return left, nil
	}
	g.next()
	var right *pg_query.Node
	var err error
	if g.is("row") {
		right, err = g.explicitRow()
	} else {
		var r parenResult
		r, err = g.parenOrSelect()
		if err == nil && r.row == nil {
			err = g.syntaxErrorAt(t)
		}
		right = makeRowExpr(r.row, pg_query.CoercionForm_COERCE_IMPLICIT_CAST, loc(r.open))
	}
	if err != nil {
		return nil, err
	}
	l, r := left.GetRowExpr().GetArgs(), right.GetRowExpr().GetArgs()
	if len(l) != 2 {
		return nil, g.errorAt(t, "wrong number of parameters on left side of OVERLAPS expression")
	}
	if len(r) != 2 {
		return nil, g.errorAt(t, "wrong number of parameters on right side of OVERLAPS expression")
	}
	return sqlFuncCall("overlaps", append(append([]*pg_query.Node{}, l...), r...), loc(t)), nil
}

// explicitRow parses ROW '(' [expr_list] ')'.
func (g *gram) explicitRow() (*pg_query.Node, error) {
	t := g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var args []*pg_query.Node
	if !g.isSelf(")") {
		var err error
		if args, err = g.exprList(); err != nil {
			return nil, err
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	return makeRowExpr(args, pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t)), nil
}

// exprList parses expr_list: a_expr {',' a_expr}.
func (g *gram) exprList() ([]*pg_query.Node, error) {
	var list []*pg_query.Node
	for {
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		list = append(list, e)
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// parenExprList parses '(' expr_list ')'.
func (g *gram) parenExprList() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	list, err := g.exprList()
	if err != nil {
		return nil, err
	}
	return list, g.expectSelf(")")
}

// arrayExpr parses array_expr after ARRAY: '[' ']' , '[' expr_list ']' or
// '[' array_expr_list ']'.
func (g *gram) arrayExpr() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	open := g.peek()
	if err := g.expectSelf("["); err != nil {
		return nil, err
	}
	var elems []*pg_query.Node
	switch {
	case g.isSelf("]"):
	case g.isSelf("["):
		for {
			e, err := g.arrayExpr()
			if err != nil {
				return nil, err
			}
			elems = append(elems, e)
			if !g.acceptSelf(",") {
				break
			}
		}
	default:
		var err error
		if elems, err = g.exprList(); err != nil {
			return nil, err
		}
	}
	if err := g.expectSelf("]"); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_AArrayExpr{AArrayExpr: &pg_query.A_ArrayExpr{
		Elements: elems, Location: loc(open),
	}}}, nil
}

// caseExpr parses CASE [arg] WHEN ... THEN ... [ELSE ...] END.
func (g *gram) caseExpr() (*pg_query.Node, error) {
	t := g.next()
	ce := &pg_query.CaseExpr{Location: loc(t)}
	var err error
	if !g.is("when") {
		if ce.Arg, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	for g.is("when") {
		w := g.next()
		cw := &pg_query.CaseWhen{Location: loc(w)}
		if cw.Expr, err = g.aExpr(); err != nil {
			return nil, err
		}
		if err := g.expect("then"); err != nil {
			return nil, err
		}
		if cw.Result, err = g.aExpr(); err != nil {
			return nil, err
		}
		ce.Args = append(ce.Args, &pg_query.Node{Node: &pg_query.Node_CaseWhen{CaseWhen: cw}})
	}
	if len(ce.Args) == 0 {
		return nil, g.syntaxError()
	}
	if g.accept("else") {
		if ce.Defresult, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	if err := g.expect("end"); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_CaseExpr{CaseExpr: ce}}, nil
}
