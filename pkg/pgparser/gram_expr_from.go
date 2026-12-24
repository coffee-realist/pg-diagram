package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// fromList parses from_list: table_ref {, table_ref}.
func (g *gram) fromList() ([]*pg_query.Node, error) {
	var list []*pg_query.Node
	for {
		t, err := g.tableRef()
		if err != nil {
			return nil, err
		}
		list = append(list, t)
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// tableRef parses a table_ref with the joins that follow it.
func (g *gram) tableRef() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	left, err := g.tablePrimary()
	if err != nil {
		return nil, err
	}
	return g.joins(left)
}

// joins applies the joins that follow left. Joins are left-associative,
// but a join that still needs its ON or USING takes the joins that follow
// its right side first, as in a JOIN b JOIN c ON x ON y.
func (g *gram) joins(left *pg_query.Node) (*pg_query.Node, error) {
	for g.isJoin() {
		var err error
		if left, err = g.join(left); err != nil {
			return nil, err
		}
	}
	return left, nil
}

// isJoin reports whether a join operator starts here.
func (g *gram) isJoin() bool {
	t := g.peek()
	if t.kind != tKeyword {
		return false
	}
	switch t.str {
	case "join", "cross", "natural", "inner", "left", "right", "full":
		return true
	}
	return false
}

// join parses one join operator and its right side after left.
func (g *gram) join(left *pg_query.Node) (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	j := &pg_query.JoinExpr{Jointype: pg_query.JoinType_JOIN_INNER, Larg: left}
	node := &pg_query.Node{Node: &pg_query.Node_JoinExpr{JoinExpr: j}}
	if g.accept("cross") {
		if err := g.expect("join"); err != nil {
			return nil, err
		}
		var err error
		j.Rarg, err = g.tablePrimary()
		return node, err
	}
	j.IsNatural = g.accept("natural")
	switch {
	case g.accept("inner"):
	case g.accept("left"):
		j.Jointype = pg_query.JoinType_JOIN_LEFT
		g.accept("outer")
	case g.accept("right"):
		j.Jointype = pg_query.JoinType_JOIN_RIGHT
		g.accept("outer")
	case g.accept("full"):
		j.Jointype = pg_query.JoinType_JOIN_FULL
		g.accept("outer")
	}
	if err := g.expect("join"); err != nil {
		return nil, err
	}
	right, err := g.tablePrimary()
	if err != nil {
		return nil, err
	}
	if j.IsNatural {
		j.Rarg = right
		return node, nil
	}
	for g.isJoin() {
		if right, err = g.join(right); err != nil {
			return nil, err
		}
	}
	j.Rarg = right
	switch {
	case g.accept("on"):
		j.Quals, err = g.aExpr()
		return node, err
	case g.accept("using"):
		if j.UsingClause, err = g.nameList(); err != nil {
			return nil, err
		}
		if g.accept("as") {
			name, err := g.colID()
			if err != nil {
				return nil, err
			}
			j.JoinUsingAlias = &pg_query.Alias{Aliasname: name}
		}
		return node, nil
	}
	return nil, g.syntaxError()
}

// tablePrimary parses a table_ref without joins: a relation, a function, a
// subquery or a parenthesised join, with its alias.
func (g *gram) tablePrimary() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	lateral := g.accept("lateral")
	switch {
	case g.isSelf("(") && lateral:
		// LATERAL takes a select_with_parens, never a joined table.
		sel, err := g.selectWithParens()
		if err != nil {
			return nil, err
		}
		return g.rangeSubselect(sel, true)
	case g.isSelf("("):
		return g.parenTable()
	case g.is("rows") && g.isAt(1, "from"):
		return g.rangeFunction(lateral)
	case g.is("xmltable") && (lateral || g.isSelfNext("(")):
		// After LATERAL these col_name_keywords can only start their table
		// functions; elsewhere, without "(", they name a relation.
		return g.xmlTable(lateral)
	case g.is("json_table") && (lateral || g.isSelfNext("(")):
		return g.jsonTable(lateral)
	case g.is("only"):
		rv, err := g.relationExpr()
		if err != nil {
			return nil, err
		}
		return g.relationAlias(rv)
	}
	t := g.peek()
	if t.kind == tKeyword && t.kw == kwReserved && !lateral {
		// Reserved words start functions such as current_date, nothing else.
		return g.rangeFunction(lateral)
	}
	if t.kind == tKeyword && t.kw == kwTypeFunc && !lateral && !g.isSelfNext("(") {
		// A type_func_name keyword, as JOIN or LEFT, can only start the
		// func_name of a function: bison fails at the token after it.
		return nil, g.syntaxErrorAt(g.peekAt(1))
	}
	k := 1
	for g.peekAt(k).kind == tSelf && g.peekAt(k).str == "." {
		k += 2
	}
	if g.peekAt(k).kind == tSelf && g.peekAt(k).str == "[" && isColID(t) && !lateral {
		// Only func_name (ColId indirection) goes on with a subscript, and
		// check_func_name rejects it at the "(" after it.
		g.next()
		if _, err := g.indirection(); err != nil {
			return nil, err
		}
		return nil, g.syntaxError()
	}
	if lateral || g.peekAt(k).kind == tSelf && g.peekAt(k).str == "(" && (t.kw != kwColName || funcTableKeywords[t.str]) {
		return g.rangeFunction(lateral)
	}
	rv, err := g.relationExpr()
	if err != nil {
		return nil, err
	}
	return g.relationAlias(rv)
}

// funcTableKeywords are the col_name_keywords that start a function of
// func_expr_windowless; any other one in FROM is a relation name, which a
// "(" cannot follow.
var funcTableKeywords = map[string]bool{
	"coalesce": true, "extract": true, "greatest": true, "json": true, "json_array": true, "json_arrayagg": true,
	"json_exists": true, "json_object": true, "json_objectagg": true, "json_query": true, "json_scalar": true,
	"json_serialize": true, "json_value": true, "least": true, "merge_action": true, "normalize": true,
	"nullif": true, "overlay": true, "position": true, "substring": true, "treat": true, "trim": true,
	"xmlconcat": true, "xmlelement": true, "xmlexists": true, "xmlforest": true, "xmlparse": true,
	"xmlpi": true, "xmlroot": true, "xmlserialize": true,
}

// relationAlias parses the alias and TABLESAMPLE clause of a relation.
func (g *gram) relationAlias(rv *pg_query.RangeVar) (*pg_query.Node, error) {
	alias, _, err := g.aliasClause(false)
	if err != nil {
		return nil, err
	}
	rv.Alias = alias
	n := &pg_query.Node{Node: &pg_query.Node_RangeVar{RangeVar: rv}}
	if !g.is("tablesample") {
		return n, nil
	}
	g.next() // TABLESAMPLE
	method := g.peek()
	if !isTypeFuncName(method) && !isColID(method) {
		return nil, g.syntaxError()
	}
	names, err := g.anyNameFunc()
	if err != nil {
		return nil, err
	}
	args, err := g.parenExprList()
	if err != nil {
		return nil, err
	}
	rts := &pg_query.RangeTableSample{Relation: n, Method: strNodes(names), Args: args, Location: loc(method)}
	if g.accept("repeatable") {
		if rts.Repeatable, err = g.parenExpr(); err != nil {
			return nil, err
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_RangeTableSample{RangeTableSample: rts}}, nil
}

// anyNameFunc parses func_name: type_function_name, or ColId followed by
// attributes.
func (g *gram) anyNameFunc() ([]string, error) {
	at := g.i
	first := g.next()
	names, err := g.attrs(first.str)
	if err != nil {
		return nil, err
	}
	if len(names) == 1 && !isTypeFuncName(first) {
		return nil, g.syntaxErrorAt(first)
	}
	if len(names) > 1 && !isColID(first) {
		// A type_func_name keyword is a whole func_name: the "." fails.
		return nil, g.syntaxErrorAt(g.peekFrom(at + 1))
	}
	return names, nil
}

// aliasClause parses opt_alias_clause, and with funcs also the column
// definition lists of func_alias_clause, which it returns apart.
func (g *gram) aliasClause(funcs bool) (*pg_query.Alias, []*pg_query.Node, error) {
	as := g.accept("as")
	var alias *pg_query.Alias
	if isColID(g.peek()) && !g.isLookahead() || as && (!funcs || !g.isSelf("(")) {
		name, err := g.colID()
		if err != nil {
			return nil, nil, err
		}
		alias = &pg_query.Alias{Aliasname: name}
	} else if !as || !funcs {
		return nil, nil, nil
	}
	if !g.isSelf("(") {
		return alias, nil, nil
	}
	// A list of names, or with funcs of column definitions "name type".
	n := g.peekAt(2)
	if !funcs || alias != nil && n.kind == tSelf && (n.str == "," || n.str == ")") {
		cols, err := g.nameList()
		if err != nil {
			return nil, nil, err
		}
		alias.Colnames = cols
		return alias, nil, nil
	}
	defs, err := g.colDefList()
	return alias, defs, err
}

// colDefList parses '(' TableFuncElementList ')': the column definitions
// "name type [COLLATE c]" of a function returning record.
func (g *gram) colDefList() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var defs []*pg_query.Node
	for {
		name := g.peek()
		if _, err := g.colID(); err != nil {
			return nil, err
		}
		tn, err := g.typeName()
		if err != nil {
			return nil, err
		}
		cd := &pg_query.ColumnDef{Colname: name.str, TypeName: tn, IsLocal: true, Location: loc(name)}
		if c := g.peek(); isWord(c, "collate") {
			g.next()
			coll, err := g.anyName()
			if err != nil {
				return nil, err
			}
			cd.CollClause = &pg_query.CollateClause{Collname: strNodes(coll), Location: loc(c)}
		}
		defs = append(defs, &pg_query.Node{Node: &pg_query.Node_ColumnDef{ColumnDef: cd}})
		if !g.acceptSelf(",") {
			return defs, g.expectSelf(")")
		}
	}
}

// rangeFunction parses func_table [WITH ORDINALITY] with its alias: a
// function call or ROWS FROM (...).
func (g *gram) rangeFunction(lateral bool) (*pg_query.Node, error) {
	rf := &pg_query.RangeFunction{Lateral: lateral}
	pair := func(f *pg_query.Node, defs []*pg_query.Node) *pg_query.Node {
		second := emptyNode()
		if defs != nil {
			second = pg_query.MakeListNode(defs)
		}
		return pg_query.MakeListNode([]*pg_query.Node{f, second})
	}
	if g.is("rows") && g.isAt(1, "from") {
		g.i += 2
		rf.IsRowsfrom = true
		if err := g.expectSelf("("); err != nil {
			return nil, err
		}
		for {
			f, err := g.funcExprWindowless()
			if err != nil {
				return nil, err
			}
			var defs []*pg_query.Node
			if g.accept("as") {
				if defs, err = g.colDefList(); err != nil {
					return nil, err
				}
			}
			rf.Functions = append(rf.Functions, pair(f, defs))
			if !g.acceptSelf(",") {
				break
			}
		}
		if err := g.expectSelf(")"); err != nil {
			return nil, err
		}
	} else {
		f, err := g.funcExprWindowless()
		if err != nil {
			return nil, err
		}
		rf.Functions = []*pg_query.Node{pair(f, nil)}
	}
	if g.is("with") && g.isAt(1, "ordinality") {
		g.i += 2
		rf.Ordinality = true
	}
	var err error
	if rf.Alias, rf.Coldeflist, err = g.aliasClause(true); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_RangeFunction{RangeFunction: rf}}, nil
}

// funcExprWindowless parses func_expr_windowless: a function call without
// WITHIN GROUP, FILTER or OVER, or a special function such as
// current_date or coalesce(...).
func (g *gram) funcExprWindowless() (*pg_query.Node, error) {
	t := g.peek()
	if t.kind == tKeyword && (t.kw == kwReserved || t.kw == kwColName) {
		outer := g.windowless
		g.windowless = true
		n, err := g.wordExpr()
		g.windowless = outer
		if err != nil {
			return nil, err
		}
		switch n.GetNode().(type) {
		case *pg_query.Node_FuncCall, *pg_query.Node_SqlvalueFunction, *pg_query.Node_CoalesceExpr,
			*pg_query.Node_MinMaxExpr, *pg_query.Node_AExpr, *pg_query.Node_TypeCast, *pg_query.Node_XmlExpr,
			*pg_query.Node_XmlSerialize, *pg_query.Node_JsonObjectConstructor, *pg_query.Node_JsonArrayConstructor,
			*pg_query.Node_JsonArrayQueryConstructor, *pg_query.Node_JsonParseExpr, *pg_query.Node_JsonScalarExpr,
			*pg_query.Node_JsonSerializeExpr, *pg_query.Node_JsonFuncExpr, *pg_query.Node_JsonObjectAgg,
			*pg_query.Node_JsonArrayAgg, *pg_query.Node_MergeSupportFunc:
			return n, nil
		}
		return nil, g.syntaxErrorAt(t)
	}
	names, err := g.anyNameFunc()
	if err != nil {
		return nil, err
	}
	fc, err := g.funcApplication(names, t)
	if err != nil {
		return nil, err
	}
	return funcCallNode(fc), nil
}

// parenTable parses a table_ref in parentheses: a subquery with an
// optional alias, or a join with one.
func (g *gram) parenTable() (*pg_query.Node, error) {
	sel, join, err := g.parenTableBody()
	if err != nil {
		return nil, err
	}
	if sel != nil {
		return g.rangeSubselect(sel, false)
	}
	if g.is("as") || isColID(g.peek()) {
		alias, _, err := g.aliasClause(false)
		if err != nil {
			return nil, err
		}
		join.GetJoinExpr().Alias = alias
	}
	return join, nil
}

// rangeSubselect parses the alias of a subquery in FROM.
func (g *gram) rangeSubselect(sel *pg_query.SelectStmt, lateral bool) (*pg_query.Node, error) {
	alias, _, err := g.aliasClause(false)
	if err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_RangeSubselect{RangeSubselect: &pg_query.RangeSubselect{
		Lateral: lateral, Subquery: selectNode(sel), Alias: alias,
	}}}, nil
}

// parenTableBody parses '(' ... ')' in FROM: a select_with_parens, or a
// joined table. Like parenOrSelect it decides on a nested parenthesis by
// what follows it.
func (g *gram) parenTableBody() (*pg_query.SelectStmt, *pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, nil, err
	}
	defer g.leave()
	g.next() // (
	var left *pg_query.Node
	switch {
	case g.startsSelect():
		sel, err := g.selectBody()
		if err != nil {
			return nil, nil, err
		}
		return sel, nil, g.expectSelf(")")
	case g.isSelf("("):
		sel, join, err := g.parenTableBody()
		if err != nil {
			return nil, nil, err
		}
		if sel != nil {
			if g.acceptSelf(")") {
				return sel, nil, nil
			}
			if g.isSelectTail() {
				if sel, err = g.selectContinue(sel); err != nil {
					return nil, nil, err
				}
				return sel, nil, g.expectSelf(")")
			}
			alias, _, err := g.aliasClause(false)
			if err != nil {
				return nil, nil, err
			}
			left = &pg_query.Node{Node: &pg_query.Node_RangeSubselect{RangeSubselect: &pg_query.RangeSubselect{
				Subquery: selectNode(sel), Alias: alias,
			}}}
		} else {
			left = join
			if g.is("as") || isColID(g.peek()) {
				alias, _, err := g.aliasClause(false)
				if err != nil {
					return nil, nil, err
				}
				join.GetJoinExpr().Alias = alias
			}
		}
	default:
		var err error
		if left, err = g.tablePrimary(); err != nil {
			return nil, nil, err
		}
	}
	join, err := g.joins(left)
	if err != nil {
		return nil, nil, err
	}
	if join.GetJoinExpr() == nil {
		return nil, nil, g.syntaxError()
	}
	return nil, join, g.expectSelf(")")
}
