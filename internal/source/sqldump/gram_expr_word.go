package sqldump

import pg_query "pgdiagram/internal/pgast"

// sqlValueFunctions are the keywords that parse to an SQLValueFunction;
// the second op is the one with a precision, as in current_time(3).
var sqlValueFunctions = map[string][2]pg_query.SQLValueFunctionOp{
	"current_date":      {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_DATE},
	"current_time":      {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_TIME, pg_query.SQLValueFunctionOp_SVFOP_CURRENT_TIME_N},
	"current_timestamp": {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP, pg_query.SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP_N},
	"localtime":         {pg_query.SQLValueFunctionOp_SVFOP_LOCALTIME, pg_query.SQLValueFunctionOp_SVFOP_LOCALTIME_N},
	"localtimestamp":    {pg_query.SQLValueFunctionOp_SVFOP_LOCALTIMESTAMP, pg_query.SQLValueFunctionOp_SVFOP_LOCALTIMESTAMP_N},
	"current_role":      {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_ROLE},
	"current_user":      {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_USER},
	"user":              {pg_query.SQLValueFunctionOp_SVFOP_USER},
	"session_user":      {pg_query.SQLValueFunctionOp_SVFOP_SESSION_USER},
	"current_catalog":   {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_CATALOG},
	"current_schema":    {pg_query.SQLValueFunctionOp_SVFOP_CURRENT_SCHEMA},
}

// constTypeWords start the type names of typed literals that are keywords
// (ConstTypename in gram.y), as in timestamp '2020-01-01'.
var constTypeWords = map[string]bool{
	"bigint": true, "bit": true, "boolean": true, "char": true, "character": true, "dec": true,
	"decimal": true, "float": true, "int": true, "integer": true, "interval": true, "national": true,
	"nchar": true, "numeric": true, "real": true, "smallint": true, "time": true, "timestamp": true,
	"varchar": true, "json": true,
}

// wordExpr parses a c_expr that starts with a keyword or an identifier.
func (g *gram) wordExpr() (*pg_query.Node, error) {
	t := g.peek()
	paren := g.peekAt(1).kind == tSelf && g.peekAt(1).str == "("
	if t.kind == tKeyword {
		switch t.str {
		case "true", "false":
			g.next()
			return makeAConst(t.str == "true", loc(t)), nil
		case "null":
			g.next()
			return makeAConst(nil, loc(t)), nil
		case "case":
			return g.caseExpr()
		case "cast":
			return g.castExpr()
		case "array":
			g.next()
			if g.isSelf("[") {
				n, err := g.arrayExpr()
				if err != nil {
					return nil, err
				}
				n.GetAArrayExpr().Location = loc(t)
				return n, nil
			}
			sel, err := g.selectWithParens()
			if err != nil {
				return nil, err
			}
			return makeSubLink(pg_query.SubLinkType_ARRAY_SUBLINK, nil, nil, sel, loc(t)), nil
		case "exists":
			if paren {
				g.next()
				sel, err := g.selectWithParens()
				if err != nil {
					return nil, err
				}
				return makeSubLink(pg_query.SubLinkType_EXISTS_SUBLINK, nil, nil, sel, loc(t)), nil
			}
		case "row":
			if paren {
				r, err := g.explicitRow()
				if err != nil {
					return nil, err
				}
				return g.optOverlaps(r)
			}
		case "grouping":
			if paren {
				g.next()
				args, err := g.parenExprList()
				if err != nil {
					return nil, err
				}
				return &pg_query.Node{Node: &pg_query.Node_GroupingFunc{GroupingFunc: &pg_query.GroupingFunc{
					Args: args, Location: loc(t),
				}}}, nil
			}
		case "system_user":
			g.next()
			return sqlFuncCall("system_user", nil, loc(t)), nil
		case "collation":
			if g.isAt(1, "for") {
				g.i += 2
				arg, err := g.parenExpr()
				if err != nil {
					return nil, err
				}
				return sqlFuncCall("pg_collation_for", []*pg_query.Node{arg}, loc(t)), nil
			}
		}
		// current_schema() is an ordinary function call.
		if ops, ok := sqlValueFunctions[t.str]; ok && (t.str != "current_schema" || !paren) {
			return g.sqlValueFunction(ops)
		}
		if paren && t.kw == kwColName {
			if n, ok, err := g.specialFunc(); ok || err != nil {
				return n, err
			}
		}
	}
	if constTypeWords[t.str] && t.kind == tKeyword || g.is("double") && g.isAt(1, "precision") {
		if n, err := g.constTypeLiteral(); n != nil || err != nil {
			return n, err
		}
	}
	return g.nameExpr()
}

// sqlValueFunction parses CURRENT_DATE and its kin, with the optional
// precision of the time ones.
func (g *gram) sqlValueFunction(ops [2]pg_query.SQLValueFunctionOp) (*pg_query.Node, error) {
	t := g.next()
	if ops[1] != 0 && g.acceptSelf("(") {
		p := g.peek()
		if p.kind != tInt {
			return nil, g.syntaxError()
		}
		g.next()
		if err := g.expectSelf(")"); err != nil {
			return nil, err
		}
		return makeSQLValueFunction(ops[1], int32(p.ival), loc(t)), nil //nolint:gosec // tInt fits int32
	}
	return makeSQLValueFunction(ops[0], -1, loc(t)), nil
}

// castExpr parses CAST '(' a_expr AS Typename ')'.
func (g *gram) castExpr() (*pg_query.Node, error) {
	t := g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	arg, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	if err := g.expect("as"); err != nil {
		return nil, err
	}
	tn, err := g.typeName()
	if err != nil {
		return nil, err
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	return makeTypeCast(arg, tn, loc(t)), nil
}

// constTypeLiteral parses a typed literal whose type name is a keyword
// (ConstTypename Sconst, ConstInterval), such as interval '1' day or
// numeric(10,2) '1.5'. It returns nil and consumes nothing if the keyword
// alone is not followed by a string: the keyword is then a column name.
// Once a token past the keyword belongs to the type name, as the "(" of
// time(2) or the VARYING of bit varying, no column reference can continue
// and bison has committed to the literal: errors are reported from inside
// it.
func (g *gram) constTypeLiteral() (*pg_query.Node, error) {
	save, depth := g.i, g.depth
	start := g.peek()
	var tn *pg_query.TypeName
	var err error
	if isWord(start, "interval") {
		// ConstInterval takes no opt_interval before its string.
		g.next()
		tn = systemTypeName("interval", start)
		if g.isSelf("(") {
			var p token
			if p, err = g.parenIconst(); err == nil {
				tn.Typmods = []*pg_query.Node{intConst(intervalFull, -1), intConst(p.ival, loc(p))}
			}
		}
	} else {
		tn, err = g.simpleTypeName()
	}
	if g.i == save+1 && (err != nil || g.peek().kind != tString) {
		g.i, g.depth = save, depth
		return nil, nil //nolint:nilerr // not a typed literal: the caller reads a column name instead
	}
	if err != nil {
		return nil, err
	}
	if g.peek().kind != tString {
		return nil, g.syntaxError()
	}
	str := g.next()
	explicitMods := false
	for _, t := range g.toks[save:g.i] {
		explicitMods = explicitMods || t.kind == tSelf && t.str == "("
	}
	if names := tn.GetNames(); !explicitMods && len(names) == 2 {
		// ConstCharacter and ConstBit drop the default length of one that
		// char and bit have in column definitions.
		switch names[1].GetString_().GetSval() {
		case "bpchar", "bit", "varbit", "varchar":
			tn.Typmods = nil
		}
	}
	if isWord(start, "interval") && !explicitMods {
		mods, err := g.optInterval()
		if err != nil {
			return nil, err
		}
		tn.Typmods = mods
	}
	return makeStringConstCast(str.str, loc(str), tn), nil
}

// nameExpr parses what starts with a name: a column reference, a function
// call or a typed literal of a named type (func_name Sconst).
func (g *gram) nameExpr() (*pg_query.Node, error) {
	first := g.peek()
	if !isColLabel(first) || g.isLookahead() {
		return nil, g.syntaxError()
	}
	after := g.peekAt(1)
	g.next()
	ind, err := g.indirection()
	if err != nil {
		return nil, err
	}
	names, plain := []string{first.str}, true
	for _, n := range ind {
		if s := n.GetString_(); s != nil {
			names = append(names, s.GetSval())
		} else {
			plain = false
		}
	}
	// func_name is type_function_name, or ColId followed by attributes.
	funcName := plain && (len(ind) == 0 && isTypeFuncName(first) || len(ind) > 0 && isColID(first))
	switch {
	case funcName && g.isSelf("("):
		return g.funcExpr(names, first)
	case funcName && g.peek().kind == tString:
		s := g.next()
		tn := &pg_query.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(first)}
		return makeStringConstCast(s.str, loc(s), tn), nil
	case isTypeFuncName(first) && first.kind == tKeyword:
		// Bison shifted the keyword as the start of a func_name, so
		// PostgreSQL reports the token after it: "( IS NULL)" fails at NULL.
		return nil, g.syntaxErrorAt(after)
	case !isColID(first):
		return nil, g.syntaxErrorAt(first)
	}
	return g.columnRef(first.str, ind, loc(first))
}
