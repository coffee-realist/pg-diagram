package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// specialFunc parses the functions with SQL-standard syntax whose names are
// column-name keywords (func_expr_common_subexpr in gram.y). ok is false
// for a keyword that is not one of them.
func (g *gram) specialFunc() (n *pg_query.Node, ok bool, err error) {
	t := g.peek()
	switch t.str {
	case "coalesce", "greatest", "least", "xmlconcat":
		g.next()
		args, err := g.parenExprList()
		if err != nil {
			return nil, true, err
		}
		switch t.str {
		case "coalesce":
			return &pg_query.Node{Node: &pg_query.Node_CoalesceExpr{CoalesceExpr: &pg_query.CoalesceExpr{
				Args: args, Location: loc(t),
			}}}, true, nil
		case "xmlconcat":
			return &pg_query.Node{Node: &pg_query.Node_XmlExpr{XmlExpr: &pg_query.XmlExpr{
				Op: pg_query.XmlExprOp_IS_XMLCONCAT, Args: args, Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t),
			}}}, true, nil
		}
		op := pg_query.MinMaxOp_IS_GREATEST
		if t.str == "least" {
			op = pg_query.MinMaxOp_IS_LEAST
		}
		return &pg_query.Node{Node: &pg_query.Node_MinMaxExpr{MinMaxExpr: &pg_query.MinMaxExpr{
			Op: op, Args: args, Location: loc(t),
		}}}, true, nil
	case "nullif":
		// NULLIF '(' a_expr ',' a_expr ')': a missing or third argument
		// fails at the token where the list breaks off.
		g.next()
		if err := g.expectSelf("("); err != nil {
			return nil, true, err
		}
		a, err := g.aExpr()
		if err != nil {
			return nil, true, err
		}
		if err := g.expectSelf(","); err != nil {
			return nil, true, err
		}
		b, err := g.aExpr()
		if err != nil {
			return nil, true, err
		}
		if err := g.expectSelf(")"); err != nil {
			return nil, true, err
		}
		return makeSimpleAExpr(pg_query.A_Expr_Kind_AEXPR_NULLIF, "=", a, b, loc(t)), true, nil
	case "extract":
		n, err := g.extractExpr()
		return n, true, err
	case "position":
		n, err := g.positionExpr()
		return n, true, err
	case "substring", "overlay":
		n, err := g.substringExpr()
		return n, true, err
	case "trim":
		n, err := g.trimExpr()
		return n, true, err
	case "treat":
		g.i += 2
		arg, err := g.aExpr()
		if err != nil {
			return nil, true, err
		}
		if err := g.expect("as"); err != nil {
			return nil, true, err
		}
		tn, err := g.typeName()
		if err != nil {
			return nil, true, err
		}
		names := tn.GetNames()
		if len(names) == 0 {
			return nil, true, g.syntaxErrorAt(t)
		}
		fc := makeFuncCall(systemFuncName(names[len(names)-1].GetString_().GetSval()), []*pg_query.Node{arg},
			pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))
		return funcCallNode(fc), true, g.expectSelf(")")
	case "normalize":
		g.i += 2
		arg, err := g.aExpr()
		if err != nil {
			return nil, true, err
		}
		args := []*pg_query.Node{arg}
		if g.acceptSelf(",") {
			f := g.peek()
			if !isWord(f, "nfc") && !isWord(f, "nfd") && !isWord(f, "nfkc") && !isWord(f, "nfkd") {
				return nil, true, g.syntaxError()
			}
			g.next()
			args = append(args, pg_query.MakeAConstStrNode(upperASCII(f.str), loc(f)))
		}
		return sqlFuncCall("normalize", args, loc(t)), true, g.expectSelf(")")
	}
	if n, ok, err := g.xmlFunc(); ok || err != nil {
		return n, ok, err
	}
	return g.jsonFunc()
}

// extractExpr parses EXTRACT '(' field FROM a_expr ')'.
func (g *gram) extractExpr() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	f := g.peek()
	if f.kind != tIdent && f.kind != tString {
		return nil, g.syntaxError()
	}
	g.next()
	if err := g.expect("from"); err != nil {
		return nil, err
	}
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	args := []*pg_query.Node{pg_query.MakeAConstStrNode(f.str, loc(f)), e}
	return sqlFuncCall("extract", args, loc(t)), g.expectSelf(")")
}

// positionExpr parses POSITION '(' b_expr IN b_expr ')'.
func (g *gram) positionExpr() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	sub, err := g.bExpr()
	if err != nil {
		return nil, err
	}
	if err := g.expect("in"); err != nil {
		return nil, err
	}
	str, err := g.bExpr()
	if err != nil {
		return nil, err
	}
	return sqlFuncCall("position", []*pg_query.Node{str, sub}, loc(t)), g.expectSelf(")")
}

// isNamedArg reports whether a named argument (name => or name :=) starts
// here.
func (g *gram) isNamedArg() bool {
	op := g.peekAt(1)
	return isTypeFuncName(g.peek()) && op.kind == tSelf && (op.str == ":=" || op.str == "=>")
}

// plainCall finishes a call of substring or overlay written with ordinary
// arguments, after the first one.
func (g *gram) plainCall(t token, args []*pg_query.Node) (*pg_query.Node, error) {
	if g.acceptSelf(",") {
		if g.isSelf(")") { // "substring(x, )"
			return nil, g.syntaxError()
		}
		rest, err := g.funcArgList()
		if err != nil {
			return nil, err
		}
		args = append(args, rest...)
	} else if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	return funcCallNode(makeFuncCall(strNodes([]string{t.str}), args, pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))), nil
}

// substringExpr parses SUBSTRING and OVERLAY: the SQL-standard forms with
// FROM, FOR, SIMILAR and PLACING, or an ordinary argument list.
func (g *gram) substringExpr() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	if g.acceptSelf(")") {
		return funcCallNode(makeFuncCall(strNodes([]string{t.str}), nil, pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))), nil
	}
	if g.isNamedArg() {
		return g.plainCall(t, nil)
	}
	str, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	if t.str == "overlay" {
		if !g.accept("placing") {
			return g.plainCall(t, []*pg_query.Node{str})
		}
		args := []*pg_query.Node{str}
		for _, kw := range []string{"", "from", "for"} {
			if kw != "" && !g.accept(kw) {
				if kw == "for" {
					break
				}
				return nil, g.syntaxError()
			}
			e, err := g.aExpr()
			if err != nil {
				return nil, err
			}
			args = append(args, e)
		}
		return sqlFuncCall("overlay", args, loc(t)), g.expectSelf(")")
	}
	var args []*pg_query.Node
	switch {
	case g.accept("from"):
		from, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		args = []*pg_query.Node{str, from}
		if g.accept("for") {
			n, err := g.aExpr()
			if err != nil {
				return nil, err
			}
			args = append(args, n)
		}
	case g.accept("for"):
		n, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		if g.accept("from") {
			from, err := g.aExpr()
			if err != nil {
				return nil, err
			}
			args = []*pg_query.Node{str, from, n}
		} else {
			args = []*pg_query.Node{str, makeAConst(int64(1), -1), makeTypeCast(n, &pg_query.TypeName{Names: strNodes([]string{"pg_catalog", "int4"}), Typemod: -1, Location: -1}, -1)}
		}
	case g.accept("similar"):
		pat, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		if err := g.expect("escape"); err != nil {
			return nil, err
		}
		esc, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		args = []*pg_query.Node{str, pat, esc}
	default:
		return g.plainCall(t, []*pg_query.Node{str})
	}
	return sqlFuncCall("substring", args, loc(t)), g.expectSelf(")")
}

// trimExpr parses TRIM '(' [BOTH | LEADING | TRAILING] trim_list ')'.
func (g *gram) trimExpr() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	fn := "btrim"
	switch {
	case g.accept("leading"):
		fn = "ltrim"
	case g.accept("trailing"):
		fn = "rtrim"
	default:
		g.accept("both")
	}
	var args []*pg_query.Node
	if g.accept("from") {
		list, err := g.exprList()
		if err != nil {
			return nil, err
		}
		args = list
	} else {
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		switch {
		case g.accept("from"):
			list, err := g.exprList()
			if err != nil {
				return nil, err
			}
			// trim_list: a_expr FROM expr_list puts the a_expr last.
			list = append(list, e)
			args = list
		case g.acceptSelf(","):
			list, err := g.exprList()
			if err != nil {
				return nil, err
			}
			args = append([]*pg_query.Node{e}, list...)
		default:
			args = []*pg_query.Node{e}
		}
	}
	return sqlFuncCall(fn, args, loc(t)), g.expectSelf(")")
}
