package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// deparseSelect prints a SELECT statement as libpg_query's deparser does.
func deparseSelect(sel *pg_query.SelectStmt) (string, error) {
	d := &deparser{parts: make([][]byte, 1), touched: []bool{false}}
	d.selectStmt(sel, ctxNone)
	if d.err != nil {
		return "", d.err
	}
	// The C code has no part before the first clause; ours starts with one.
	if len(d.parts) > 1 && len(d.parts[0]) == 0 {
		d.parts = d.parts[1:]
	}
	return d.emit(), nil
}

// commaAndPart is deparseAppendCommaAndPart.
func (d *deparser) commaAndPart() {
	d.writeByte(',')
	d.appendPart(true)
}

// selectStmt is deparseSelectStmt.
func (d *deparser) selectStmt(s *pg_query.SelectStmt, ctx deparseCtx) {
	if s == nil || !d.enter() {
		d.leave()
		d.fail()
		return
	}
	defer d.leave()
	parens := ctx == ctxSetOp && (len(s.GetSortClause()) > 0 || s.GetLimitOffset() != nil || s.GetLimitCount() != nil ||
		len(s.GetLockingClause()) > 0 || s.GetWithClause() != nil || s.GetOp() != pg_query.SetOperation_SETOP_NONE)
	if parens {
		d.appendPart(true)
		d.writeByte('(')
	}
	nested := parens || ctx != ctxSetOp
	if nested {
		d.increaseNesting()
	}
	if w := s.GetWithClause(); w != nil {
		d.withClause(w)
		d.writeByte(' ')
	}
	switch s.GetOp() {
	case pg_query.SetOperation_SETOP_NONE:
		d.simpleSelect(s)
	case pg_query.SetOperation_SETOP_UNION, pg_query.SetOperation_SETOP_INTERSECT, pg_query.SetOperation_SETOP_EXCEPT:
		d.selectStmt(s.GetLarg(), ctxSetOp)
		kw := map[pg_query.SetOperation]string{
			pg_query.SetOperation_SETOP_UNION: "UNION", pg_query.SetOperation_SETOP_INTERSECT: "INTERSECT",
			pg_query.SetOperation_SETOP_EXCEPT: "EXCEPT",
		}[s.GetOp()]
		if s.GetAll() {
			kw += " ALL"
		}
		d.appendPartGroup(kw)
		d.appendPart(true)
		d.selectStmt(s.GetRarg(), ctxSetOp)
		d.writeByte(' ')
	default:
		d.fail()
	}
	if sort := s.GetSortClause(); len(sort) > 0 {
		d.appendPartGroup("ORDER BY")
		for i, n := range sort {
			if i > 0 {
				d.commaAndPart()
			}
			d.sortBy(n.GetSortBy())
		}
		d.writeByte(' ')
	}
	d.limitClauses(s)
	for i, n := range s.GetLockingClause() {
		if i > 0 {
			d.write(" ")
		}
		d.lockingClause(n.GetLockingClause())
		if i == len(s.GetLockingClause())-1 {
			d.writeByte(' ')
		}
	}
	d.removeTrailingSpace()
	if nested {
		d.decreaseNesting()
	}
	if parens {
		d.writeByte(')')
	}
}

// simpleSelect prints the SELECT or VALUES of a select without a set
// operation.
func (d *deparser) simpleSelect(s *pg_query.SelectStmt) {
	if vl := s.GetValuesLists(); len(vl) > 0 {
		d.appendPartGroup("VALUES")
		for i, l := range vl {
			if i > 0 {
				d.commaAndPart()
			}
			d.writeByte('(')
			d.exprList(l.GetList().GetItems())
			d.writeByte(')')
		}
		d.writeByte(' ')
		return
	}
	if s.GetIntoClause() != nil {
		d.fail()
		return
	}
	d.appendPartGroup("SELECT")
	if tl := s.GetTargetList(); len(tl) > 0 {
		if dc := s.GetDistinctClause(); len(dc) > 0 {
			d.write("DISTINCT ")
			if dc[0].GetNode() != nil {
				d.write("ON (")
				d.exprList(dc)
				d.write(") ")
			}
			d.appendPart(true)
		}
		for i, n := range tl {
			rt := n.GetResTarget()
			switch {
			case rt == nil || rt.GetVal() == nil:
				d.fail()
				return
			case rt.GetVal().GetColumnRef() != nil:
				d.columnRef(rt.GetVal().GetColumnRef())
			default:
				d.expr(rt.GetVal(), ctxAExpr)
			}
			if rt.GetName() != "" {
				d.write(" AS ")
				d.write(quoteIdent(rt.GetName()))
			}
			if i < len(tl)-1 {
				d.commaAndPart()
			}
		}
		d.writeByte(' ')
	}
	if from := s.GetFromClause(); len(from) > 0 {
		d.appendPartGroup("FROM")
		for i, n := range from {
			if i > 0 {
				d.commaAndPart()
			}
			d.tableRef(n)
		}
		d.writeByte(' ')
	}
	if w := s.GetWhereClause(); w != nil {
		d.appendPartGroup("WHERE")
		d.expr(w, ctxAExpr)
		d.writeByte(' ')
	}
	if gc := s.GetGroupClause(); len(gc) > 0 {
		d.appendPartGroup("GROUP BY")
		if s.GetGroupDistinct() {
			d.write("DISTINCT ")
		}
		d.groupByList(gc, true)
		d.writeByte(' ')
	}
	if h := s.GetHavingClause(); h != nil {
		d.appendPartGroup("HAVING")
		d.expr(h, ctxAExpr)
		d.writeByte(' ')
	}
	if wc := s.GetWindowClause(); len(wc) > 0 {
		d.appendPartGroup("WINDOW")
		for i, n := range wc {
			w := n.GetWindowDef()
			if w == nil {
				d.fail()
				return
			}
			d.write(w.GetName())
			d.write(" AS ")
			d.windowDef(w)
			if i < len(wc)-1 {
				d.write(", ")
			}
		}
		d.writeByte(' ')
	}
}

// limitClauses prints LIMIT, FETCH FIRST ... WITH TIES and OFFSET.
func (d *deparser) limitClauses(s *pg_query.SelectStmt) {
	ties := s.GetLimitOption() == pg_query.LimitOption_LIMIT_OPTION_WITH_TIES
	if c := s.GetLimitCount(); c != nil {
		switch s.GetLimitOption() {
		case pg_query.LimitOption_LIMIT_OPTION_COUNT:
			d.appendPartGroup("LIMIT")
		case pg_query.LimitOption_LIMIT_OPTION_WITH_TIES:
			d.write("FETCH FIRST ")
		}
		switch {
		case c.GetAConst() != nil && c.GetAConst().GetIsnull():
			d.write("ALL")
		case ties:
			d.cExpr(c)
		default:
			d.expr(c, ctxNone)
		}
		d.writeByte(' ')
		if ties {
			d.write("ROWS WITH TIES ")
		}
	}
	if o := s.GetLimitOffset(); o != nil {
		d.appendPartGroup("OFFSET")
		d.expr(o, ctxAExpr)
		d.writeByte(' ')
	}
}

// groupByList is deparseGroupByList with deparseGroupingSet; parts says
// whether items are separated as parts (GROUP BY) or by ", ".
func (d *deparser) groupByList(list []*pg_query.Node, parts bool) {
	for i, n := range list {
		if i > 0 {
			if parts {
				d.commaAndPart()
			} else {
				d.write(", ")
			}
		}
		gs := n.GetGroupingSet()
		if gs == nil {
			d.expr(n, ctxAExpr)
			continue
		}
		switch gs.GetKind() {
		case pg_query.GroupingSetKind_GROUPING_SET_EMPTY:
			d.write("()")
		case pg_query.GroupingSetKind_GROUPING_SET_ROLLUP:
			d.write("ROLLUP (")
			d.exprList(gs.GetContent())
			d.writeByte(')')
		case pg_query.GroupingSetKind_GROUPING_SET_CUBE:
			d.write("CUBE (")
			d.exprList(gs.GetContent())
			d.writeByte(')')
		case pg_query.GroupingSetKind_GROUPING_SET_SETS:
			d.write("GROUPING SETS (")
			d.groupByList(gs.GetContent(), true)
			d.writeByte(')')
		default:
			d.fail()
		}
	}
}

// withClause is deparseWithClause with deparseCommonTableExpr.
func (d *deparser) withClause(w *pg_query.WithClause) {
	d.appendPartGroup("WITH")
	if w.GetRecursive() {
		d.write("RECURSIVE ")
	}
	for i, n := range w.GetCtes() {
		cte := n.GetCommonTableExpr()
		if cte == nil {
			d.fail()
			return
		}
		if i > 0 {
			d.write(", ")
		}
		d.write(quoteIdent(cte.GetCtename()))
		if cols := cte.GetAliascolnames(); len(cols) > 0 {
			d.writeByte('(')
			d.nameList(cols)
			d.writeByte(')')
		}
		d.write(" AS ")
		switch cte.GetCtematerialized() {
		case pg_query.CTEMaterialize_CTEMaterializeAlways:
			d.write("MATERIALIZED ")
		case pg_query.CTEMaterialize_CTEMaterializeNever:
			d.write("NOT MATERIALIZED ")
		}
		d.writeByte('(')
		d.selectStmt(cte.GetCtequery().GetSelectStmt(), ctxNone)
		d.writeByte(')')
		d.cteSearchCycle(cte)
	}
	d.removeTrailingSpace()
}

// nameList is deparseNameList.
func (d *deparser) nameList(names []*pg_query.Node) {
	for i, n := range names {
		if i > 0 {
			d.write(", ")
		}
		d.write(quoteIdent(n.GetString_().GetSval()))
	}
}

// lockingClause is deparseLockingClause.
func (d *deparser) lockingClause(l *pg_query.LockingClause) {
	kw, ok := map[pg_query.LockClauseStrength]string{
		pg_query.LockClauseStrength_LCS_FORKEYSHARE: "FOR KEY SHARE", pg_query.LockClauseStrength_LCS_FORSHARE: "FOR SHARE",
		pg_query.LockClauseStrength_LCS_FORNOKEYUPDATE: "FOR NO KEY UPDATE", pg_query.LockClauseStrength_LCS_FORUPDATE: "FOR UPDATE",
	}[l.GetStrength()]
	if !ok {
		d.fail()
		return
	}
	d.appendPartGroup(kw)
	if rels := l.GetLockedRels(); len(rels) > 0 {
		d.write("OF ")
		for i, r := range rels {
			if i > 0 {
				d.write(", ")
			}
			d.rangeVar(r.GetRangeVar())
		}
		d.writeByte(' ')
	}
	switch l.GetWaitPolicy() {
	case pg_query.LockWaitPolicy_LockWaitError:
		d.write("NOWAIT")
	case pg_query.LockWaitPolicy_LockWaitSkip:
		d.write("SKIP LOCKED")
	}
	d.removeTrailingSpace()
}

// tableRef is deparseTableRef.
func (d *deparser) tableRef(n *pg_query.Node) {
	if !d.enter() {
		d.leave()
		return
	}
	defer d.leave()
	switch v := n.GetNode().(type) {
	case *pg_query.Node_RangeVar:
		d.rangeVar(v.RangeVar)
	case *pg_query.Node_RangeTableSample:
		rts := v.RangeTableSample
		d.rangeVar(rts.GetRelation().GetRangeVar())
		d.write(" TABLESAMPLE ")
		d.anyName(rts.GetMethod())
		d.writeByte('(')
		d.exprList(rts.GetArgs())
		d.write(") ")
		if rts.GetRepeatable() != nil {
			d.write("REPEATABLE (")
			d.expr(rts.GetRepeatable(), ctxAExpr)
			d.write(") ")
		}
		d.removeTrailingSpace()
	case *pg_query.Node_RangeFunction:
		d.rangeFunction(v.RangeFunction)
	case *pg_query.Node_RangeSubselect:
		rs := v.RangeSubselect
		if rs.GetLateral() {
			d.write("LATERAL ")
		}
		d.writeByte('(')
		d.selectStmt(rs.GetSubquery().GetSelectStmt(), ctxNone)
		d.writeByte(')')
		if rs.GetAlias() != nil {
			d.writeByte(' ')
			d.alias(rs.GetAlias())
		}
	case *pg_query.Node_JoinExpr:
		d.joinExpr(v.JoinExpr)
	case *pg_query.Node_RangeTableFunc:
		d.rangeTableFunc(v.RangeTableFunc)
	case *pg_query.Node_JsonTable:
		d.jsonTable(v.JsonTable)
	default:
		d.fail()
	}
}

// rangeVar is deparseRangeVar.
func (d *deparser) rangeVar(rv *pg_query.RangeVar) {
	if rv == nil {
		d.fail()
		return
	}
	if !rv.GetInh() {
		d.write("ONLY ")
	}
	for _, s := range []string{rv.GetCatalogname(), rv.GetSchemaname()} {
		if s != "" {
			d.write(quoteIdent(s))
			d.writeByte('.')
		}
	}
	d.write(quoteIdent(rv.GetRelname()))
	d.writeByte(' ')
	if rv.GetAlias() != nil {
		d.alias(rv.GetAlias())
		d.writeByte(' ')
	}
	d.removeTrailingSpace()
}

// alias is deparseAlias.
func (d *deparser) alias(a *pg_query.Alias) {
	d.write(quoteIdent(a.GetAliasname()))
	if cols := a.GetColnames(); len(cols) > 0 {
		d.writeByte('(')
		d.nameList(cols)
		d.writeByte(')')
	}
}

// joinExpr is deparseJoinExpr.
func (d *deparser) joinExpr(j *pg_query.JoinExpr) {
	if j.GetLarg() == nil || j.GetRarg() == nil {
		d.fail()
		return
	}
	aliasParens := j.GetAlias() != nil
	rargParens := j.GetRarg().GetJoinExpr() != nil && j.GetRarg().GetJoinExpr().GetAlias() == nil
	if aliasParens {
		d.writeByte('(')
	}
	d.tableRef(j.GetLarg())
	d.appendPart(true)
	if j.GetIsNatural() {
		d.write("NATURAL ")
	}
	switch j.GetJointype() {
	case pg_query.JoinType_JOIN_INNER:
		if !j.GetIsNatural() && j.GetQuals() == nil && len(j.GetUsingClause()) == 0 {
			d.write("CROSS ")
		}
	case pg_query.JoinType_JOIN_LEFT:
		d.write("LEFT ")
	case pg_query.JoinType_JOIN_FULL:
		d.write("FULL ")
	case pg_query.JoinType_JOIN_RIGHT:
		d.write("RIGHT ")
	default:
		d.fail()
	}
	d.write("JOIN ")
	if rargParens {
		d.writeByte('(')
	}
	d.tableRef(j.GetRarg())
	if rargParens {
		d.writeByte(')')
	}
	d.writeByte(' ')
	if j.GetQuals() != nil {
		d.write("ON ")
		d.expr(j.GetQuals(), ctxAExpr)
		d.writeByte(' ')
	}
	if u := j.GetUsingClause(); len(u) > 0 {
		d.write("USING (")
		d.nameList(u)
		d.write(") ")
		if a := j.GetJoinUsingAlias(); a != nil {
			d.write("AS ")
			d.write(a.GetAliasname())
		}
	}
	if aliasParens {
		d.write(") ")
		d.alias(j.GetAlias())
	}
	d.removeTrailingSpace()
}

// rangeFunction is deparseRangeFunction.
func (d *deparser) rangeFunction(rf *pg_query.RangeFunction) {
	if rf.GetLateral() {
		d.write("LATERAL ")
	}
	fn := func(pair *pg_query.Node) {
		items := pair.GetList().GetItems()
		if len(items) != 2 {
			d.fail()
			return
		}
		d.funcExprWindowless(items[0])
		if !rf.GetIsRowsfrom() {
			return
		}
		d.writeByte(' ')
		if defs := items[1].GetList().GetItems(); len(defs) > 0 {
			d.write("AS (")
			d.columnDefs(defs)
			d.writeByte(')')
		}
	}
	if rf.GetIsRowsfrom() {
		d.write("ROWS FROM (")
		for i, f := range rf.GetFunctions() {
			fn(f)
			if i < len(rf.GetFunctions())-1 {
				d.write(", ")
			}
		}
		d.writeByte(')')
	} else if fs := rf.GetFunctions(); len(fs) == 1 {
		fn(fs[0])
	} else {
		d.fail()
	}
	d.writeByte(' ')
	if rf.GetOrdinality() {
		d.write("WITH ORDINALITY ")
	}
	if rf.GetAlias() != nil {
		d.alias(rf.GetAlias())
		d.writeByte(' ')
	}
	if defs := rf.GetColdeflist(); len(defs) > 0 {
		if rf.GetAlias() == nil {
			d.write("AS ")
		}
		d.writeByte('(')
		d.columnDefs(defs)
		d.writeByte(')')
	}
	d.removeTrailingSpace()
}

// columnDefs prints the column definitions of a function returning record
// as deparseColumnDef does: name, type and collation.
func (d *deparser) columnDefs(defs []*pg_query.Node) {
	for i, n := range defs {
		cd := n.GetColumnDef()
		if cd == nil || cd.GetRawDefault() != nil || len(cd.GetConstraints()) > 0 || len(cd.GetFdwoptions()) > 0 ||
			cd.GetStorageName() != "" || cd.GetCompression() != "" {
			d.fail()
			return
		}
		if i > 0 {
			d.write(", ")
		}
		if cd.GetColname() != "" {
			d.write(quoteIdent(cd.GetColname()))
			d.writeByte(' ')
		}
		if cd.GetTypeName() != nil {
			d.typeName(cd.GetTypeName())
			d.writeByte(' ')
		}
		if cd.GetCollClause() != nil {
			d.collateClause(cd.GetCollClause())
		}
		d.removeTrailingSpace()
	}
}

// funcExprWindowless is deparseFuncExprWindowless.
func (d *deparser) funcExprWindowless(n *pg_query.Node) {
	switch v := n.GetNode().(type) {
	case *pg_query.Node_FuncCall:
		d.funcCall(v.FuncCall, ctxNone)
	case *pg_query.Node_TypeCast:
		d.typeCast(v.TypeCast, ctxFuncExpr)
	case *pg_query.Node_SqlvalueFunction, *pg_query.Node_CoalesceExpr, *pg_query.Node_MinMaxExpr, *pg_query.Node_XmlExpr,
		*pg_query.Node_XmlSerialize:
		d.funcExpr(n, ctxNone)
	default:
		// The SQL/JSON functions hit an Assert in deparseFuncExprWindowless,
		// which release builds skip: libpg_query prints nothing for them.
	}
}
