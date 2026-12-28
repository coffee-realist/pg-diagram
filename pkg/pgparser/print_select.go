package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The printer of queries: SELECT, VALUES and the set operations, with their
// WITH, FROM, grouping, window, ordering, limit and locking clauses. The
// clauses come in libpg_query's order, whatever order the source used:
//
//	[WITH ...] SELECT [DISTINCT [ON (...)]] targets [INTO ...] [FROM ...]
//	[WHERE ...] [GROUP BY ...] [HAVING ...] [WINDOW ...] [ORDER BY ...]
//	[LIMIT ... | FETCH FIRST ... ROWS WITH TIES] [OFFSET ...] [FOR ...]
//
// libpg_query writes no parentheses of the source; it adds them around the
// operands of set operations and the right operand of joins, as below.

// posFetch: the count of FETCH FIRST ... WITH TIES, where libpg_query wraps
// operators, predicates, casts, COLLATE, AT TIME ZONE and DEFAULT, but not
// signed constants: "FETCH FIRST (a::int) ROWS", "FETCH FIRST -1 ROWS". The
// counts of LIMIT and OFFSET wrap nothing.
const posFetch = posOperand | clsCast | clsCollate | clsZone | clsDefault

// selectStmt prints a SELECT, VALUES or set operation. It is the hook of
// the subqueries of expressions (SubLink) and of printSelect.
func (p *printer) selectStmt(s *pgast.SelectStmt) {
	if p.err != nil {
		return
	}
	if s == nil {
		p.failNode(s)
		return
	}
	if !p.enter() {
		return
	}
	defer p.leave()
	if s.WithClause != nil {
		p.withClause(s.WithClause)
	}
	switch {
	case s.Op != pgast.SetOpNone:
		p.setOperation(s)
	case len(s.ValuesLists) > 0:
		p.valuesLists(s)
	default:
		p.simpleSelect(s)
	}
	if len(s.SortClause) > 0 {
		p.words("ORDER", "BY")
		p.sortList(s.SortClause)
	}
	p.limitClause(s)
	for _, n := range s.LockingClause {
		p.lockingClause(n)
	}
}

// setOperation prints larg UNION | INTERSECT | EXCEPT [ALL] rarg.
func (p *printer) setOperation(s *pgast.SelectStmt) {
	var op string
	switch s.Op {
	case pgast.SetOpUnion:
		op = "UNION"
	case pgast.SetOpIntersect:
		op = "INTERSECT"
	case pgast.SetOpExcept:
		op = "EXCEPT"
	default:
		p.failNode(s)
		return
	}
	if s.Larg == nil || s.Rarg == nil || len(s.TargetList) > 0 || len(s.FromClause) > 0 || len(s.ValuesLists) > 0 {
		p.failNode(s)
		return
	}
	p.setOperand(s.Larg)
	p.word(op)
	if s.All {
		p.word("ALL")
	}
	p.setOperand(s.Rarg)
}

// setOperand prints an operand of a set operation. libpg_query wraps it in
// parentheses when it is itself a set operation, whatever the precedence,
// and when it has clauses that would otherwise attach to the whole: WITH,
// ORDER BY, LIMIT, OFFSET and locking.
func (p *printer) setOperand(s *pgast.SelectStmt) {
	if s.Op != pgast.SetOpNone || s.WithClause != nil || len(s.SortClause) > 0 ||
		s.LimitCount != nil || s.LimitOffset != nil || len(s.LockingClause) > 0 {
		p.open()
		p.selectStmt(s)
		p.close()
		return
	}
	p.selectStmt(s)
}

// valuesLists prints VALUES (...), (...).
func (p *printer) valuesLists(s *pgast.SelectStmt) {
	if len(s.TargetList) > 0 || len(s.FromClause) > 0 || s.DistinctClause != nil || s.IntoClause != nil {
		p.failNode(s)
		return
	}
	p.word("VALUES")
	for i, n := range s.ValuesLists {
		if i > 0 {
			p.comma()
		}
		row, ok := n.(*pgast.List)
		if !ok || row == nil {
			p.failNode(n)
			return
		}
		p.open()
		p.exprList(row.Items)
		p.close()
	}
}

// simpleSelect prints the SELECT ... WINDOW part of a plain SELECT.
func (p *printer) simpleSelect(s *pgast.SelectStmt) {
	p.word("SELECT")
	switch {
	case len(s.DistinctClause) == 1 && s.DistinctClause[0] == nil:
		p.word("DISTINCT") // the parser's mark of a plain DISTINCT
	case len(s.DistinctClause) > 0:
		p.words("DISTINCT", "ON")
		p.open()
		p.exprList(s.DistinctClause)
		p.close()
	}
	for i, n := range s.TargetList {
		if i > 0 {
			p.comma()
		}
		p.resTarget(n)
	}
	if s.IntoClause != nil {
		p.intoClause(s.IntoClause)
	}
	if len(s.FromClause) > 0 {
		p.word("FROM")
		for i, n := range s.FromClause {
			if i > 0 {
				p.comma()
			}
			p.fromItem(n)
		}
	}
	if s.WhereClause != nil {
		p.word("WHERE")
		p.expr(s.WhereClause)
	}
	if len(s.GroupClause) > 0 {
		p.words("GROUP", "BY")
		if s.GroupDistinct {
			p.word("DISTINCT")
		}
		p.groupItems(s.GroupClause)
	}
	if s.HavingClause != nil {
		p.word("HAVING")
		p.expr(s.HavingClause)
	}
	if len(s.WindowClause) > 0 {
		p.word("WINDOW")
		for i, n := range s.WindowClause {
			if i > 0 {
				p.comma()
			}
			w, ok := n.(*pgast.WindowDef)
			if !ok || w == nil || w.Name == "" {
				p.failNode(n)
				return
			}
			p.word(w.Name) // libpg_query does not quote it: WINDOW x y AS ()
			p.word("AS")
			p.windowDef(w)
		}
	}
}

// resTarget prints an item of the select list: expr [AS name], always with
// AS.
func (p *printer) resTarget(n pgast.Node) {
	rt, ok := n.(*pgast.ResTarget)
	if !ok || rt == nil || rt.Val == nil || len(rt.Indirection) > 0 {
		p.failNode(n)
		return
	}
	p.expr(rt.Val)
	if rt.Name != "" {
		p.word("AS")
		p.ident(rt.Name)
	}
}

// intoClause prints INTO [TEMPORARY | UNLOGGED] table of SELECT INTO; the
// TABLE and LOCAL noise words are not kept.
func (p *printer) intoClause(ic *pgast.IntoClause) {
	if ic.Rel == nil || len(ic.ColNames) > 0 || len(ic.Options) > 0 || ic.AccessMethod != "" ||
		ic.TableSpaceName != "" || ic.ViewQuery != nil || ic.SkipData || ic.OnCommit != pgast.OnCommitNoop {
		p.failNode(ic)
		return
	}
	p.word("INTO")
	switch ic.Rel.Relpersistence {
	case "t":
		p.word("TEMPORARY")
	case "u":
		p.word("UNLOGGED")
	}
	p.word(rangeVarName(ic.Rel))
}

// rangeVarName joins the quoted parts of a relation name with dots.
func rangeVarName(rv *pgast.RangeVar) string {
	s := quoteIdent(rv.Relname)
	if rv.Schemaname != "" {
		s = quoteIdent(rv.Schemaname) + "." + s
		if rv.Catalogname != "" {
			s = quoteIdent(rv.Catalogname) + "." + s
		}
	}
	return s
}

// fromItem prints an item of FROM, or an operand of a join.
func (p *printer) fromItem(n pgast.Node) {
	if p.err != nil {
		return
	}
	if !p.enter() {
		return
	}
	defer p.leave()
	switch n := n.(type) {
	case *pgast.RangeVar:
		p.rangeVar(n)
	case *pgast.JoinExpr:
		p.joinExpr(n)
	case *pgast.RangeSubselect:
		p.rangeSubselect(n)
	case *pgast.RangeFunction:
		p.rangeFunction(n)
	case *pgast.RangeTableSample:
		p.rangeTableSample(n)
	case *pgast.JsonTable:
		p.jsonTable(n)
	case *pgast.RangeTableFunc:
		p.xmlTable(n)
	default:
		p.failNode(n)
	}
}

// rangeVar prints [ONLY] name [alias] of FROM.
func (p *printer) rangeVar(rv *pgast.RangeVar) {
	if rv == nil {
		p.failNode(rv)
		return
	}
	if !rv.Inh {
		p.word("ONLY")
	}
	p.word(rangeVarName(rv))
	p.alias(rv.Alias)
}

// alias prints a table alias of FROM without AS, its column names sticking
// to it: "t x(a, b)".
func (p *printer) alias(a *pgast.Alias) {
	if a == nil {
		return
	}
	p.ident(a.Aliasname)
	if len(a.Colnames) > 0 {
		p.call()
		p.nameList(a.Colnames)
		p.close()
	}
}

// nameList prints identifiers of String nodes separated by commas.
func (p *printer) nameList(names []pgast.Node) {
	for i, n := range names {
		if i > 0 {
			p.comma()
		}
		s, ok := n.(*pgast.String)
		if !ok || s == nil {
			p.failNode(n)
			return
		}
		p.ident(s.Sval)
	}
}

// joinExpr prints a join. The left operand is never wrapped, the right one
// when it is a join without an alias. A join with an alias is wrapped in
// parentheses before the alias, and libpg_query leaves a blank before the
// closing one unless the join ends in USING (...) AS name: "(a JOIN b ON x )
// j".
func (p *printer) joinExpr(j *pgast.JoinExpr) {
	if j == nil || j.Larg == nil || j.Rarg == nil {
		p.failNode(j)
		return
	}
	if j.Alias != nil {
		p.open()
	}
	p.fromItem(j.Larg)
	if j.IsNatural {
		p.word("NATURAL")
	}
	switch j.Jointype {
	case pgast.JoinInner:
		if !j.IsNatural && j.Quals == nil && len(j.UsingClause) == 0 {
			p.word("CROSS")
		}
	case pgast.JoinLeft:
		p.word("LEFT")
	case pgast.JoinFull:
		p.word("FULL")
	case pgast.JoinRight:
		p.word("RIGHT")
	default:
		p.failNode(j)
		return
	}
	p.word("JOIN")
	if r, ok := j.Rarg.(*pgast.JoinExpr); ok && r != nil && r.Alias == nil {
		p.open()
		p.fromItem(r)
		p.close()
	} else {
		p.fromItem(j.Rarg)
	}
	if len(j.UsingClause) > 0 {
		p.word("USING")
		p.open()
		p.nameList(j.UsingClause)
		p.close()
		if j.JoinUsingAlias != nil {
			p.word("AS")
			p.word(j.JoinUsingAlias.Aliasname) // not quoted by libpg_query
		}
	}
	if j.Quals != nil {
		p.word("ON")
		p.expr(j.Quals)
	}
	if j.Alias != nil {
		if j.JoinUsingAlias == nil {
			p.blank()
		}
		p.close()
		p.alias(j.Alias)
	}
}

// rangeSubselect prints [LATERAL] (query) [alias].
func (p *printer) rangeSubselect(rs *pgast.RangeSubselect) {
	if rs == nil {
		p.failNode(rs)
		return
	}
	sel, ok := rs.Subquery.(*pgast.SelectStmt)
	if !ok || sel == nil {
		p.failNode(rs)
		return
	}
	if rs.Lateral {
		p.word("LATERAL")
	}
	p.open()
	p.selectStmt(sel)
	p.close()
	p.alias(rs.Alias)
}

// rangeFunction prints a function in FROM: [LATERAL] f(...) or ROWS FROM
// (...), [WITH ORDINALITY], the alias and the column definition list, which
// follows the alias after a blank or stands alone after AS: "f() x (a
// int)", "f() AS (a int)". In ROWS FROM each function is followed by its
// own definition list after AS or by a blank: "ROWS FROM (f() , g() )".
func (p *printer) rangeFunction(rf *pgast.RangeFunction) {
	if rf == nil || len(rf.Functions) == 0 || (!rf.IsRowsfrom && len(rf.Functions) != 1) {
		p.failNode(rf)
		return
	}
	if rf.Lateral {
		p.word("LATERAL")
	}
	if rf.IsRowsfrom {
		p.words("ROWS", "FROM")
		p.open()
	}
	for i, n := range rf.Functions {
		if i > 0 {
			p.comma()
		}
		fn, defs, ok := funcPair(n)
		if !ok || (!rf.IsRowsfrom && len(defs) > 0) {
			p.failNode(n)
			return
		}
		if fromFunction(fn) {
			p.expr(fn)
		} else {
			p.blank()
		}
		if !rf.IsRowsfrom {
			continue
		}
		if len(defs) > 0 {
			p.word("AS")
			p.colDefList(defs)
		} else {
			p.blank()
		}
	}
	if rf.IsRowsfrom {
		p.close()
	}
	if rf.Ordinality {
		p.words("WITH", "ORDINALITY")
	}
	p.alias(rf.Alias)
	if len(rf.Coldeflist) > 0 {
		if rf.Alias == nil {
			p.word("AS")
		}
		p.colDefList(rf.Coldeflist)
	}
}

// fromFunction reports whether libpg_query prints n where FROM holds a
// function: calls, the SQL-standard function syntax, casts, COALESCE,
// GREATEST, LEAST and the XML functions. It prints nothing for the others
// that the grammar allows there (NULLIF, MERGE_ACTION() and the SQL/JSON
// functions), and the blank they leave shows: "FROM  WITH ORDINALITY t".
func fromFunction(n pgast.Node) bool {
	switch n.(type) {
	case *pgast.FuncCall, *pgast.SQLValueFunction, *pgast.TypeCast, *pgast.CoalesceExpr,
		*pgast.MinMaxExpr, *pgast.XmlExpr, *pgast.XmlSerialize:
		return true
	}
	return false
}

// funcPair splits an item of RangeFunction.Functions, a list of the
// function and its column definitions (a List or nil).
func funcPair(n pgast.Node) (pgast.Node, []pgast.Node, bool) {
	l, ok := n.(*pgast.List)
	if !ok || l == nil || len(l.Items) != 2 || l.Items[0] == nil {
		return nil, nil, false
	}
	if l.Items[1] == nil {
		return l.Items[0], nil, true
	}
	defs, ok := l.Items[1].(*pgast.List)
	if !ok || defs == nil {
		return nil, nil, false
	}
	return l.Items[0], defs.Items, true
}

// colDefList prints (name type [COLLATE name], ...) of a function in FROM.
func (p *printer) colDefList(defs []pgast.Node) {
	p.open()
	for i, n := range defs {
		if i > 0 {
			p.comma()
		}
		cd, ok := n.(*pgast.ColumnDef)
		if !ok || cd == nil || cd.TypeName == nil || len(cd.Constraints) > 0 || cd.RawDefault != nil {
			p.failNode(n)
			return
		}
		p.ident(cd.Colname)
		p.typeName(cd.TypeName)
		if cd.CollClause != nil {
			p.word("COLLATE")
			p.name(cd.CollClause.Collname)
		}
	}
	p.close()
}

// rangeTableSample prints table TABLESAMPLE method(args) [REPEATABLE
// (seed)].
func (p *printer) rangeTableSample(ts *pgast.RangeTableSample) {
	if ts == nil || len(ts.Method) == 0 {
		p.failNode(ts)
		return
	}
	// Only a table can be sampled.
	if rv, ok := ts.Relation.(*pgast.RangeVar); !ok || rv == nil {
		p.failNode(ts)
		return
	}
	p.fromItem(ts.Relation)
	p.word("TABLESAMPLE")
	p.name(ts.Method)
	p.call()
	p.exprList(ts.Args)
	p.close()
	if ts.Repeatable != nil {
		p.word("REPEATABLE")
		p.open()
		p.expr(ts.Repeatable)
		p.close()
	}
}

// groupItems prints the items of GROUP BY: expressions and grouping sets.
func (p *printer) groupItems(items []pgast.Node) {
	for i, n := range items {
		if i > 0 {
			p.comma()
		}
		gs, ok := n.(*pgast.GroupingSet)
		if !ok {
			p.expr(n)
			continue
		}
		if gs == nil {
			p.failNode(n)
			return
		}
		switch gs.Kind {
		case pgast.GroupingSetEmpty:
			p.open()
			p.close()
			continue
		case pgast.GroupingSetRollup:
			p.word("ROLLUP")
		case pgast.GroupingSetCube:
			p.word("CUBE")
		case pgast.GroupingSetSets:
			p.words("GROUPING", "SETS")
		default:
			p.failNode(n)
			return
		}
		if !p.enter() {
			return
		}
		p.open()
		p.groupItems(gs.Content)
		p.close()
		p.leave()
	}
}

// limitClause prints LIMIT count | FETCH FIRST count ROWS WITH TIES, then
// OFFSET. FETCH FIRST ... ONLY comes out as LIMIT, and a NULL count as ALL.
func (p *printer) limitClause(s *pgast.SelectStmt) {
	if s.LimitOption == pgast.LimitOptionWithTies {
		if s.LimitCount == nil {
			p.failNode(s)
			return
		}
		p.words("FETCH", "FIRST")
		p.limitCount(posFetch, s.LimitCount)
		p.words("ROWS", "WITH", "TIES")
	} else if s.LimitCount != nil {
		p.word("LIMIT")
		p.limitCount(posAny, s.LimitCount)
	}
	if s.LimitOffset != nil {
		p.word("OFFSET")
		p.expr(s.LimitOffset)
	}
}

func (p *printer) limitCount(pos operandPos, n pgast.Node) {
	if c, ok := n.(*pgast.A_Const); ok && c != nil && c.Isnull {
		p.word("ALL")
		return
	}
	p.exprAt(pos, n)
}

// lockingClause prints FOR UPDATE | NO KEY UPDATE | SHARE | KEY SHARE [OF
// tables] [NOWAIT | SKIP LOCKED].
func (p *printer) lockingClause(n pgast.Node) {
	lc, ok := n.(*pgast.LockingClause)
	if !ok || lc == nil {
		p.failNode(n)
		return
	}
	p.word("FOR")
	switch lc.Strength {
	case pgast.LCSForUpdate:
		p.word("UPDATE")
	case pgast.LCSForNoKeyUpdate:
		p.words("NO", "KEY", "UPDATE")
	case pgast.LCSForShare:
		p.word("SHARE")
	case pgast.LCSForKeyShare:
		p.words("KEY", "SHARE")
	default:
		p.failNode(n)
		return
	}
	if len(lc.LockedRels) > 0 {
		p.word("OF")
		for i, r := range lc.LockedRels {
			if i > 0 {
				p.comma()
			}
			rv, ok := r.(*pgast.RangeVar)
			if !ok || rv == nil {
				p.failNode(r)
				return
			}
			p.word(rangeVarName(rv))
		}
	}
	switch lc.WaitPolicy {
	case pgast.LockWaitError:
		p.word("NOWAIT")
	case pgast.LockWaitSkip:
		p.words("SKIP", "LOCKED")
	}
}

// withClause prints WITH [RECURSIVE] name[(columns)] AS [[NOT]
// MATERIALIZED] (query) [SEARCH ...] [CYCLE ...], ...
func (p *printer) withClause(wc *pgast.WithClause) {
	p.word("WITH")
	if wc.Recursive {
		p.word("RECURSIVE")
	}
	for i, n := range wc.Ctes {
		if i > 0 {
			p.comma()
		}
		cte, ok := n.(*pgast.CommonTableExpr)
		if !ok || cte == nil {
			p.failNode(n)
			return
		}
		sel, ok := cte.Ctequery.(*pgast.SelectStmt)
		if !ok || sel == nil {
			p.failNode(n)
			return
		}
		p.ident(cte.Ctename)
		if len(cte.Aliascolnames) > 0 {
			p.call()
			p.nameList(cte.Aliascolnames)
			p.close()
		}
		p.word("AS")
		switch cte.Ctematerialized {
		case pgast.CTEMaterializeAlways:
			p.word("MATERIALIZED")
		case pgast.CTEMaterializeNever:
			p.words("NOT", "MATERIALIZED")
		}
		p.open()
		p.selectStmt(sel)
		p.close()
		if sc := cte.SearchClause; sc != nil {
			p.word("SEARCH")
			if sc.SearchBreadthFirst {
				p.word("BREADTH")
			} else {
				p.word("DEPTH")
			}
			p.words("FIRST", "BY")
			p.nameList(sc.SearchColList)
			p.word("SET")
			p.ident(sc.SearchSeqColumn)
		}
		if cc := cte.CycleClause; cc != nil {
			if cc.CycleMarkValue == nil || cc.CycleMarkDefault == nil {
				p.failNode(cc)
				return
			}
			// The parser fills in TO true DEFAULT false when they are
			// left out, and libpg_query prints them.
			p.word("CYCLE")
			p.nameList(cc.CycleColList)
			p.word("SET")
			p.ident(cc.CycleMarkColumn)
			p.word("TO")
			p.expr(cc.CycleMarkValue)
			p.word("DEFAULT")
			p.expr(cc.CycleMarkDefault)
			p.word("USING")
			p.ident(cc.CyclePathColumn)
		}
	}
}
