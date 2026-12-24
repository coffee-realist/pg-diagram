package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// specialFunc parses the functions with SQL-standard syntax whose names are
// column-name keywords (func_expr_common_subexpr in gram.y). ok is false
// for a keyword that is not one of them.
func (g *gram) specialFunc() (n *pgast.Node, ok bool, err error) {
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
			return &pgast.Node{Node: &pgast.Node_CoalesceExpr{CoalesceExpr: &pgast.CoalesceExpr{
				Args: args, Location: loc(t),
			}}}, true, nil
		case "xmlconcat":
			return &pgast.Node{Node: &pgast.Node_XmlExpr{XmlExpr: &pgast.XmlExpr{
				Op: pgast.XmlExprOp_IS_XMLCONCAT, Args: args, Xmloption: pgast.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t),
			}}}, true, nil
		}
		op := pgast.MinMaxOp_IS_GREATEST
		if t.str == "least" {
			op = pgast.MinMaxOp_IS_LEAST
		}
		return &pgast.Node{Node: &pgast.Node_MinMaxExpr{MinMaxExpr: &pgast.MinMaxExpr{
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
		return makeSimpleAExpr(pgast.A_Expr_Kind_AEXPR_NULLIF, "=", a, b, loc(t)), true, nil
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
		fc := makeFuncCall(systemFuncName(names[len(names)-1].GetString_().GetSval()), []*pgast.Node{arg},
			pgast.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))
		return funcCallNode(fc), true, g.expectSelf(")")
	case "normalize":
		g.i += 2
		arg, err := g.aExpr()
		if err != nil {
			return nil, true, err
		}
		args := []*pgast.Node{arg}
		if g.acceptSelf(",") {
			f := g.peek()
			if !isWord(f, "nfc") && !isWord(f, "nfd") && !isWord(f, "nfkc") && !isWord(f, "nfkd") {
				return nil, true, g.syntaxError()
			}
			g.next()
			args = append(args, pgast.MakeAConstStrNode(upperASCII(f.str), loc(f)))
		}
		return sqlFuncCall("normalize", args, loc(t)), true, g.expectSelf(")")
	}
	if n, ok, err := g.xmlFunc(); ok || err != nil {
		return n, ok, err
	}
	return g.jsonFunc()
}

// extractExpr parses EXTRACT '(' field FROM a_expr ')'.
func (g *gram) extractExpr() (*pgast.Node, error) {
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
	args := []*pgast.Node{pgast.MakeAConstStrNode(f.str, loc(f)), e}
	return sqlFuncCall("extract", args, loc(t)), g.expectSelf(")")
}

// positionExpr parses POSITION '(' b_expr IN b_expr ')'.
func (g *gram) positionExpr() (*pgast.Node, error) {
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
	return sqlFuncCall("position", []*pgast.Node{str, sub}, loc(t)), g.expectSelf(")")
}

// isNamedArg reports whether a named argument (name => or name :=) starts
// here.
func (g *gram) isNamedArg() bool {
	op := g.peekAt(1)
	return isTypeFuncName(g.peek()) && op.kind == tSelf && (op.str == ":=" || op.str == "=>")
}

// plainCall finishes a call of substring or overlay written with ordinary
// arguments, after the first one.
func (g *gram) plainCall(t token, args []*pgast.Node) (*pgast.Node, error) {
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
	return funcCallNode(makeFuncCall(strNodes([]string{t.str}), args, pgast.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))), nil
}

// substringExpr parses SUBSTRING and OVERLAY: the SQL-standard forms with
// FROM, FOR, SIMILAR and PLACING, or an ordinary argument list.
func (g *gram) substringExpr() (*pgast.Node, error) {
	t := g.next()
	g.next() // (
	if g.acceptSelf(")") {
		return funcCallNode(makeFuncCall(strNodes([]string{t.str}), nil, pgast.CoercionForm_COERCE_EXPLICIT_CALL, loc(t))), nil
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
			return g.plainCall(t, []*pgast.Node{str})
		}
		args := []*pgast.Node{str}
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
	var args []*pgast.Node
	switch {
	case g.accept("from"):
		from, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		args = []*pgast.Node{str, from}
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
			args = []*pgast.Node{str, from, n}
		} else {
			args = []*pgast.Node{str, makeAConst(int64(1), -1), makeTypeCast(n, &pgast.TypeName{Names: strNodes([]string{"pg_catalog", "int4"}), Typemod: -1, Location: -1}, -1)}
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
		args = []*pgast.Node{str, pat, esc}
	default:
		return g.plainCall(t, []*pgast.Node{str})
	}
	return sqlFuncCall("substring", args, loc(t)), g.expectSelf(")")
}

// trimExpr parses TRIM '(' [BOTH | LEADING | TRAILING] trim_list ')'.
func (g *gram) trimExpr() (*pgast.Node, error) {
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
	var args []*pgast.Node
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
			args = append([]*pgast.Node{e}, list...)
		default:
			args = []*pgast.Node{e}
		}
	}
	return sqlFuncCall(fn, args, loc(t)), g.expectSelf(")")
}
