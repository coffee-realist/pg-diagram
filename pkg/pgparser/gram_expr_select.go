package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// selectStmt parses SelectStmt: a SELECT, VALUES, TABLE or set operation,
// with WITH, ORDER BY, LIMIT and the rest, possibly in parentheses.
func (g *gram) selectStmt() (*pg_query.Node, error) {
	sel, err := g.selectBody()
	if err != nil {
		return nil, err
	}
	return selectNode(sel), nil
}

// selectWithParens parses select_with_parens.
func (g *gram) selectWithParens() (*pg_query.SelectStmt, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	sel, err := g.selectBody()
	if err != nil {
		return nil, err
	}
	return sel, g.expectSelf(")")
}

// selectBody parses select_no_parens or select_with_parens: [WITH ...]
// select_clause [ORDER BY ...] [LIMIT ... | FOR UPDATE ...].
func (g *gram) selectBody() (*pg_query.SelectStmt, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	var with *pg_query.WithClause
	if g.is("with") {
		var err error
		if with, err = g.withClause(); err != nil {
			return nil, err
		}
	}
	first, err := g.selectPrimary()
	if err != nil {
		return nil, err
	}
	sel, err := g.selectSetOps(first, 1)
	if err != nil {
		return nil, err
	}
	return g.selectTail(sel, with)
}

// selectContinue goes on with a select_clause whose first operand, a
// select_with_parens, has been parsed already.
func (g *gram) selectContinue(first *pg_query.SelectStmt) (*pg_query.SelectStmt, error) {
	sel, err := g.selectSetOps(first, 1)
	if err != nil {
		return nil, err
	}
	return g.selectTail(sel, nil)
}

// isSelectTail reports whether a set operation, ORDER BY, LIMIT, OFFSET,
// FETCH or FOR follows: what can continue a select_with_parens into a
// larger select.
func (g *gram) isSelectTail() bool {
	t := g.peek()
	if t.kind != tKeyword {
		return false
	}
	switch t.str {
	case "union", "intersect", "except", "order", "limit", "offset", "fetch", "for":
		return true
	}
	return false
}

// selectPrimary parses a simple_select or a select_with_parens.
func (g *gram) selectPrimary() (*pg_query.SelectStmt, error) {
	if g.isSelf("(") {
		return g.selectWithParens()
	}
	switch {
	case g.is("select"):
		return g.simpleSelect()
	case g.is("values"):
		return g.valuesClause()
	case g.is("table"):
		g.next()
		rv, err := g.relationExpr()
		if err != nil {
			return nil, err
		}
		sel := newSelectStmt()
		star := makeColumnRefNode([]*pg_query.Node{{Node: &pg_query.Node_AStar{AStar: &pg_query.A_Star{}}}}, -1)
		sel.TargetList = []*pg_query.Node{{Node: &pg_query.Node_ResTarget{ResTarget: &pg_query.ResTarget{Val: star, Location: -1}}}}
		sel.FromClause = []*pg_query.Node{{Node: &pg_query.Node_RangeVar{RangeVar: rv}}}
		return sel, nil
	}
	return nil, g.syntaxError()
}

// selectSetOps applies the set operations that follow left and bind at
// least as tightly as minPrec: UNION and EXCEPT (1), INTERSECT (2).
func (g *gram) selectSetOps(left *pg_query.SelectStmt, minPrec int) (*pg_query.SelectStmt, error) {
	for {
		var op pg_query.SetOperation
		prec := 1
		switch {
		case g.is("union"):
			op = pg_query.SetOperation_SETOP_UNION
		case g.is("except"):
			op = pg_query.SetOperation_SETOP_EXCEPT
		case g.is("intersect"):
			op, prec = pg_query.SetOperation_SETOP_INTERSECT, 2
		default:
			return left, nil
		}
		if prec < minPrec {
			return left, nil
		}
		g.next()
		all := g.accept("all")
		if !all {
			g.accept("distinct")
		}
		if err := g.enter(); err != nil {
			return nil, err
		}
		right, err := g.selectPrimary()
		if err == nil {
			right, err = g.selectSetOps(right, prec+1)
		}
		g.leave()
		if err != nil {
			return nil, err
		}
		n := newSelectStmt()
		n.Op, n.All, n.Larg, n.Rarg = op, all, left, right
		left = n
	}
}

// selectTail parses the ORDER BY, LIMIT/OFFSET/FETCH and locking clauses
// after a select_clause and puts them, and the WITH clause, into sel as
// insertSelectOptions does.
func (g *gram) selectTail(sel *pg_query.SelectStmt, with *pg_query.WithClause) (*pg_query.SelectStmt, error) {
	start := g.peek()
	var err error
	var sort, locking []*pg_query.Node
	if g.is("order") {
		if sort, err = g.sortClause(); err != nil {
			return nil, err
		}
	}
	var lim selectLimit
	for {
		switch {
		case g.is("for"):
			lc, err := g.lockingClause()
			if err != nil {
				return nil, err
			}
			locking = append(locking, lc...)
			continue
		case (g.is("limit") || g.is("fetch")) && !lim.hasCount, g.is("offset") && !lim.hasOffset:
			if err := g.limitClause(&lim); err != nil {
				return nil, err
			}
			continue
		}
		break
	}
	if sort != nil {
		if sel.SortClause != nil {
			return nil, g.errorAt(start, "multiple ORDER BY clauses not allowed")
		}
		sel.SortClause = sort
	}
	sel.LockingClause = append(sel.LockingClause, locking...)
	if lim.hasCount || lim.hasOffset {
		if lim.hasOffset {
			if sel.LimitOffset != nil {
				return nil, g.errorAt(start, "multiple OFFSET clauses not allowed")
			}
			sel.LimitOffset = lim.offset
		}
		if lim.hasCount {
			if sel.LimitCount != nil {
				return nil, g.errorAt(start, "multiple LIMIT clauses not allowed")
			}
			sel.LimitCount = lim.count
		}
		if lim.option == pg_query.LimitOption_LIMIT_OPTION_WITH_TIES {
			if sel.SortClause == nil {
				return nil, g.errorAt(start, "WITH TIES cannot be specified without ORDER BY clause")
			}
			for _, l := range sel.LockingClause {
				if l.GetLockingClause().GetWaitPolicy() == pg_query.LockWaitPolicy_LockWaitSkip {
					return nil, g.errorAt(start, "SKIP LOCKED and WITH TIES options cannot be used together")
				}
			}
		}
		if sel.LimitOption != pg_query.LimitOption_LIMIT_OPTION_DEFAULT {
			return nil, g.errorAt(start, "multiple limit options not allowed")
		}
		sel.LimitOption = lim.option
	}
	if with != nil {
		if sel.WithClause != nil {
			return nil, g.errorAt(start, "multiple WITH clauses not allowed")
		}
		sel.WithClause = with
	}
	return sel, nil
}

// selectLimit is SelectLimit of gram.y.
type selectLimit struct {
	offset, count       *pg_query.Node
	hasOffset, hasCount bool
	option              pg_query.LimitOption
}

// limitClause parses one LIMIT, FETCH or OFFSET clause into lim.
func (g *gram) limitClause(lim *selectLimit) error {
	t := g.next()
	if lim.option == 0 {
		lim.option = pg_query.LimitOption_LIMIT_OPTION_COUNT
	}
	var err error
	switch t.str {
	case "limit":
		lim.hasCount = true
		if a := g.peek(); isWord(a, "all") {
			g.next()
			lim.count = makeAConst(nil, loc(a))
		} else if lim.count, err = g.aExpr(); err != nil {
			return err
		}
		if g.acceptSelf(",") {
			// gram.y parses LIMIT a, b and rejects it in the action.
			if _, err := g.aExpr(); err != nil {
				return err
			}
			return g.errorAt(t, "LIMIT #,# syntax is not supported")
		}
	case "offset":
		lim.hasOffset = true
		if lim.offset, err = g.aExpr(); err != nil {
			return err
		}
		g.accept("row")
		g.accept("rows")
	default: // FETCH {FIRST | NEXT} [n] {ROW | ROWS} {ONLY | WITH TIES}
		lim.hasCount = true
		if !g.accept("first") && !g.accept("next") {
			return g.syntaxError()
		}
		// "ROW ROWS ONLY": the first word is a column named row, the value.
		if (g.is("row") || g.is("rows")) && !g.isAt(1, "row") && !g.isAt(1, "rows") {
			lim.count = makeAConst(int64(1), -1)
		} else if lim.count, err = g.fetchFirstValue(); err != nil {
			return err
		}
		if !g.accept("row") && !g.accept("rows") {
			return g.syntaxError()
		}
		if !g.accept("only") {
			if err := g.expect("with", "ties"); err != nil {
				return err
			}
			lim.option = pg_query.LimitOption_LIMIT_OPTION_WITH_TIES
		}
	}
	return nil
}

// fetchFirstValue parses select_fetch_first_value: c_expr, or a signed
// numeric constant.
func (g *gram) fetchFirstValue() (*pg_query.Node, error) {
	if t := g.peek(); t.kind == tSelf && (t.str == "+" || t.str == "-") {
		g.next()
		c := g.peek()
		if c.kind != tInt && c.kind != tFloat {
			return nil, g.syntaxError()
		}
		n, err := g.cExpr()
		if err != nil || t.str == "+" {
			return n, err
		}
		return doNegate(n, loc(t)), nil
	}
	return g.cExpr()
}

// lockingClause parses FOR UPDATE / NO KEY UPDATE / SHARE / KEY SHARE [OF
// tables] [NOWAIT | SKIP LOCKED], or FOR READ ONLY.
func (g *gram) lockingClause() ([]*pg_query.Node, error) {
	g.next()
	if g.acceptSeq("read", "only") {
		return nil, nil
	}
	lc := &pg_query.LockingClause{WaitPolicy: pg_query.LockWaitPolicy_LockWaitBlock}
	// The first word of a strength decides it: the rest must follow.
	switch {
	case g.accept("update"):
		lc.Strength = pg_query.LockClauseStrength_LCS_FORUPDATE
	case g.accept("no"):
		if err := g.expect("key", "update"); err != nil {
			return nil, err
		}
		lc.Strength = pg_query.LockClauseStrength_LCS_FORNOKEYUPDATE
	case g.accept("share"):
		lc.Strength = pg_query.LockClauseStrength_LCS_FORSHARE
	case g.accept("key"):
		if err := g.expect("share"); err != nil {
			return nil, err
		}
		lc.Strength = pg_query.LockClauseStrength_LCS_FORKEYSHARE
	default:
		return nil, g.syntaxError()
	}
	if g.accept("of") {
		for {
			rv, err := g.qualifiedName()
			if err != nil {
				return nil, err
			}
			lc.LockedRels = append(lc.LockedRels, &pg_query.Node{Node: &pg_query.Node_RangeVar{RangeVar: rv}})
			if !g.acceptSelf(",") {
				break
			}
		}
	}
	switch {
	case g.accept("nowait"):
		lc.WaitPolicy = pg_query.LockWaitPolicy_LockWaitError
	case g.accept("skip"):
		if err := g.expect("locked"); err != nil {
			return nil, err
		}
		lc.WaitPolicy = pg_query.LockWaitPolicy_LockWaitSkip
	}
	return []*pg_query.Node{{Node: &pg_query.Node_LockingClause{LockingClause: lc}}}, nil
}

// withClause parses WITH [RECURSIVE] cte {, cte}.
func (g *gram) withClause() (*pg_query.WithClause, error) {
	t := g.next()
	// RECURSIVE is unreserved: before AS or a column list it names the CTE.
	recursive := g.is("recursive") && !g.isAt(1, "as") && !g.isSelfNext("(")
	if recursive {
		g.next()
	}
	wc := &pg_query.WithClause{Recursive: recursive, Location: loc(t)}
	for {
		name := g.peek()
		if _, err := g.colID(); err != nil {
			return nil, err
		}
		cte := &pg_query.CommonTableExpr{Ctename: name.str, Ctematerialized: pg_query.CTEMaterialize_CTEMaterializeDefault, Location: loc(name)}
		if g.isSelf("(") {
			cols, err := g.nameList()
			if err != nil {
				return nil, err
			}
			cte.Aliascolnames = cols
		}
		if err := g.expect("as"); err != nil {
			return nil, err
		}
		switch {
		case g.accept("materialized"):
			cte.Ctematerialized = pg_query.CTEMaterialize_CTEMaterializeAlways
		case g.accept("not"):
			if err := g.expect("materialized"); err != nil {
				return nil, err
			}
			cte.Ctematerialized = pg_query.CTEMaterialize_CTEMaterializeNever
		}
		sel, err := g.selectWithParens()
		if err != nil {
			return nil, err
		}
		cte.Ctequery = selectNode(sel)
		if err := g.cteSearchCycle(cte); err != nil {
			return nil, err
		}
		wc.Ctes = append(wc.Ctes, &pg_query.Node{Node: &pg_query.Node_CommonTableExpr{CommonTableExpr: cte}})
		if !g.acceptSelf(",") {
			return wc, nil
		}
	}
}

// cteSearchCycle parses opt_search_clause and opt_cycle_clause after a
// CTE: SEARCH {DEPTH | BREADTH} FIRST BY columns SET column, and CYCLE
// columns SET column [TO AexprConst DEFAULT AexprConst] USING column.
func (g *gram) cteSearchCycle(cte *pg_query.CommonTableExpr) error {
	if t := g.peek(); g.accept("search") {
		sc := &pg_query.CTESearchClause{Location: loc(t)}
		switch {
		case g.accept("breadth"):
			sc.SearchBreadthFirst = true
		case g.accept("depth"):
		default:
			return g.syntaxError()
		}
		if err := g.expect("first", "by"); err != nil {
			return err
		}
		var err error
		if sc.SearchColList, err = g.bareColumnList(); err != nil {
			return err
		}
		if err := g.expect("set"); err != nil {
			return err
		}
		if sc.SearchSeqColumn, err = g.colID(); err != nil {
			return err
		}
		cte.SearchClause = sc
	}
	if t := g.peek(); g.accept("cycle") {
		cc := &pg_query.CTECycleClause{Location: loc(t)}
		var err error
		if cc.CycleColList, err = g.bareColumnList(); err != nil {
			return err
		}
		if err := g.expect("set"); err != nil {
			return err
		}
		if cc.CycleMarkColumn, err = g.colID(); err != nil {
			return err
		}
		if g.accept("to") {
			if cc.CycleMarkValue, err = g.aexprConst(); err != nil {
				return err
			}
			if err := g.expect("default"); err != nil {
				return err
			}
			if cc.CycleMarkDefault, err = g.aexprConst(); err != nil {
				return err
			}
		} else {
			cc.CycleMarkValue, cc.CycleMarkDefault = makeAConst(true, -1), makeAConst(false, -1)
		}
		if err := g.expect("using"); err != nil {
			return err
		}
		if cc.CyclePathColumn, err = g.colID(); err != nil {
			return err
		}
		cte.CycleClause = cc
	}
	return nil
}

// bareColumnList parses columnList without parentheses: ColId, ...
func (g *gram) bareColumnList() ([]*pg_query.Node, error) {
	var cols []*pg_query.Node
	for {
		c, err := g.colID()
		if err != nil {
			return nil, err
		}
		cols = append(cols, pg_query.MakeStrNode(c))
		if !g.acceptSelf(",") {
			return cols, nil
		}
	}
}

// aexprConst parses AexprConst: a constant, a typed string literal, TRUE,
// FALSE or NULL. The c_expr parser reads it; anything else fails at the
// token after the name that started it, where the string was due.
func (g *gram) aexprConst() (*pg_query.Node, error) {
	t := g.peek()
	if t.kind == tSelf || t.kind == tKeyword && t.kw == kwReserved && !isWord(t, "true") && !isWord(t, "false") && !isWord(t, "null") {
		return nil, g.syntaxError()
	}
	n, err := g.cExpr()
	if err != nil {
		return nil, err
	}
	switch n.GetNode().(type) {
	case *pg_query.Node_AConst, *pg_query.Node_TypeCast:
		return n, nil
	}
	return nil, g.syntaxError()
}

// nameList parses '(' name {, name} ')' into String nodes.
func (g *gram) nameList() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var names []string
	for {
		s, err := g.colID()
		if err != nil {
			return nil, err
		}
		names = append(names, s)
		if !g.acceptSelf(",") {
			break
		}
	}
	return strNodes(names), g.expectSelf(")")
}

// valuesClause parses VALUES (exprs) {, (exprs)}.
func (g *gram) valuesClause() (*pg_query.SelectStmt, error) {
	g.next()
	sel := newSelectStmt()
	for {
		list, err := g.parenExprList()
		if err != nil {
			return nil, err
		}
		sel.ValuesLists = append(sel.ValuesLists, pg_query.MakeListNode(list))
		if !g.acceptSelf(",") {
			return sel, nil
		}
	}
}

// simpleSelect parses SELECT [ALL | DISTINCT [ON (...)]] targets [FROM ...]
// [WHERE ...] [GROUP BY ...] [HAVING ...] [WINDOW ...].
func (g *gram) simpleSelect() (*pg_query.SelectStmt, error) {
	g.next()
	sel := newSelectStmt()
	var err error
	distinct := false
	switch {
	case g.accept("distinct"):
		distinct = true
		if g.accept("on") {
			if sel.DistinctClause, err = g.parenExprList(); err != nil {
				return nil, err
			}
		} else {
			sel.DistinctClause = []*pg_query.Node{emptyNode()}
		}
	default:
		g.accept("all")
	}
	if distinct || !g.endsTargetList() {
		if sel.TargetList, err = g.targetList(); err != nil {
			return nil, err
		}
	}
	if g.accept("into") {
		rel, err := g.optTempTableName()
		if err != nil {
			return nil, err
		}
		sel.IntoClause = &pg_query.IntoClause{Rel: rel, OnCommit: pg_query.OnCommitAction_ONCOMMIT_NOOP}
	}
	if g.accept("from") {
		if sel.FromClause, err = g.fromList(); err != nil {
			return nil, err
		}
	}
	if g.accept("where") {
		if sel.WhereClause, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	if g.is("group") {
		g.next()
		if err := g.expect("by"); err != nil {
			return nil, err
		}
		if g.accept("distinct") {
			sel.GroupDistinct = true
		} else {
			g.accept("all")
		}
		if sel.GroupClause, err = g.groupByList(); err != nil {
			return nil, err
		}
	}
	if g.accept("having") {
		if sel.HavingClause, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	if g.accept("window") {
		for {
			name := g.peek()
			if _, err := g.colID(); err != nil {
				return nil, err
			}
			if err := g.expect("as"); err != nil {
				return nil, err
			}
			if !g.isSelf("(") {
				return nil, g.syntaxError()
			}
			wd, err := g.windowSpec()
			if err != nil {
				return nil, err
			}
			wd.Name = name.str
			sel.WindowClause = append(sel.WindowClause, &pg_query.Node{Node: &pg_query.Node_WindowDef{WindowDef: wd}})
			if !g.acceptSelf(",") {
				break
			}
		}
	}
	return sel, nil
}

// endsTargetList reports whether the select list is empty: the next token
// ends the SELECT or starts one of its later clauses.
// optTempTableName parses OptTempTableName, the table of SELECT INTO. Its
// prefix words are unreserved: one that no name or TABLE follows is the
// table name itself, as in SELECT INTO temp.
func (g *gram) optTempTableName() (*pg_query.RangeVar, error) {
	persistence, k := "p", 0
	if g.is("local") || g.is("global") {
		k = 1
	}
	if w, n := g.peekAt(k), g.peekAt(k+1); (isWord(w, "temp") || isWord(w, "temporary") || k == 0 && isWord(w, "unlogged")) &&
		(isColID(n) || isWord(n, "table")) {
		persistence = "t"
		if isWord(w, "unlogged") {
			persistence = "u"
		}
		g.i += k + 1
	}
	g.accept("table")
	rel, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	rel.Relpersistence = persistence
	return rel, nil
}

func (g *gram) endsTargetList() bool {
	t := g.peek()
	switch t.kind {
	case tEOF:
		return true
	case tSelf:
		return t.str == ")" || t.str == ";"
	case tKeyword:
		switch t.str {
		case "from", "where", "group", "having", "window", "into", "union", "intersect", "except",
			"order", "limit", "offset", "fetch", "for":
			return true
		}
	}
	return false
}

// targetList parses target_list: target_el {, target_el}.
func (g *gram) targetList() ([]*pg_query.Node, error) {
	var list []*pg_query.Node
	for {
		t := g.peek()
		rt := &pg_query.ResTarget{Location: loc(t)}
		if t.kind == tSelf && t.str == "*" {
			g.next()
			rt.Val = makeColumnRefNode([]*pg_query.Node{{Node: &pg_query.Node_AStar{AStar: &pg_query.A_Star{}}}}, loc(t))
		} else {
			var err error
			if rt.Val, err = g.aExpr(); err != nil {
				return nil, err
			}
			a := g.peek()
			switch {
			case g.accept("as"):
				if rt.Name, err = g.colLabel(); err != nil {
					return nil, err
				}
			case (a.kind == tIdent || a.kind == tQIdent || a.kind == tKeyword) && !asLabelKeywords[a.str] && !g.isLookahead() || a.kind == tQIdent:
				rt.Name = g.next().str
			}
		}
		list = append(list, &pg_query.Node{Node: &pg_query.Node_ResTarget{ResTarget: rt}})
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// groupByList parses group_by_list, with ROLLUP, CUBE, GROUPING SETS and
// the empty grouping set ().
func (g *gram) groupByList() ([]*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	var list []*pg_query.Node
	for {
		t := g.peek()
		paren := g.peekAt(1).kind == tSelf && g.peekAt(1).str == "("
		var item *pg_query.Node
		var err error
		gs := func(kind pg_query.GroupingSetKind, content []*pg_query.Node) *pg_query.Node {
			return &pg_query.Node{Node: &pg_query.Node_GroupingSet{GroupingSet: &pg_query.GroupingSet{
				Kind: kind, Content: content, Location: loc(t),
			}}}
		}
		switch {
		case t.kind == tSelf && t.str == "(" && g.peekAt(1).kind == tSelf && g.peekAt(1).str == ")":
			g.i += 2
			item = gs(pg_query.GroupingSetKind_GROUPING_SET_EMPTY, nil)
		case (g.is("rollup") || g.is("cube")) && paren:
			g.next()
			content, err := g.parenExprList()
			if err != nil {
				return nil, err
			}
			kind := pg_query.GroupingSetKind_GROUPING_SET_ROLLUP
			if t.str == "cube" {
				kind = pg_query.GroupingSetKind_GROUPING_SET_CUBE
			}
			item = gs(kind, content)
		case g.is("grouping") && g.isAt(1, "sets"):
			g.i += 2
			if err := g.expectSelf("("); err != nil {
				return nil, err
			}
			content, err := g.groupByList()
			if err != nil {
				return nil, err
			}
			if err := g.expectSelf(")"); err != nil {
				return nil, err
			}
			item = gs(pg_query.GroupingSetKind_GROUPING_SET_SETS, content)
		default:
			if item, err = g.aExpr(); err != nil {
				return nil, err
			}
		}
		list = append(list, item)
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}
