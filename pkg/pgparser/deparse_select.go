package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// deparseSelect prints a SELECT statement as libpg_query's deparser does.
func deparseSelect(sel *pgast.SelectStmt) (string, error) {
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
func (d *deparser) selectStmt(s *pgast.SelectStmt, ctx deparseCtx) {
	if s == nil || !d.enter() {
		d.leave()
		d.fail()
		return
	}
	defer d.leave()
	parens := ctx == ctxSetOp && (len(s.GetSortClause()) > 0 || s.GetLimitOffset() != nil || s.GetLimitCount() != nil ||
		len(s.GetLockingClause()) > 0 || s.GetWithClause() != nil || s.GetOp() != pgast.SetOpNone)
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
	case pgast.SetOpNone:
		d.simpleSelect(s)
	case pgast.SetOpUnion, pgast.SetOpIntersect, pgast.SetOpExcept:
		d.selectStmt(s.GetLarg(), ctxSetOp)
		kw := map[pgast.SetOperation]string{
			pgast.SetOpUnion: "UNION", pgast.SetOpIntersect: "INTERSECT",
			pgast.SetOpExcept: "EXCEPT",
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
			d.sortBy(as[*pgast.SortBy](n))
		}
		d.writeByte(' ')
	}
	d.limitClauses(s)
	for i, n := range s.GetLockingClause() {
		if i > 0 {
			d.write(" ")
		}
		d.lockingClause(as[*pgast.LockingClause](n))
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
func (d *deparser) simpleSelect(s *pgast.SelectStmt) {
	if vl := s.GetValuesLists(); len(vl) > 0 {
		d.appendPartGroup("VALUES")
		for i, l := range vl {
			if i > 0 {
				d.commaAndPart()
			}
			d.writeByte('(')
			d.exprList(as[*pgast.List](l).GetItems())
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
			if dc[0] != nil {
				d.write("ON (")
				d.exprList(dc)
				d.write(") ")
			}
			d.appendPart(true)
		}
		for i, n := range tl {
			rt := as[*pgast.ResTarget](n)
			switch {
			case rt == nil || rt.GetVal() == nil:
				d.fail()
				return
			case as[*pgast.ColumnRef](rt.GetVal()) != nil:
				d.columnRef(as[*pgast.ColumnRef](rt.GetVal()))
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
			w := as[*pgast.WindowDef](n)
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
func (d *deparser) limitClauses(s *pgast.SelectStmt) {
	ties := s.GetLimitOption() == pgast.LimitOptionWithTies
	if c := s.GetLimitCount(); c != nil {
		switch s.GetLimitOption() {
		case pgast.LimitOptionCount:
			d.appendPartGroup("LIMIT")
		case pgast.LimitOptionWithTies:
			d.write("FETCH FIRST ")
		}
		switch {
		case as[*pgast.A_Const](c) != nil && as[*pgast.A_Const](c).GetIsnull():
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
func (d *deparser) groupByList(list []pgast.Node, parts bool) {
	for i, n := range list {
		if i > 0 {
			if parts {
				d.commaAndPart()
			} else {
				d.write(", ")
			}
		}
		gs := as[*pgast.GroupingSet](n)
		if gs == nil {
			d.expr(n, ctxAExpr)
			continue
		}
		switch gs.GetKind() {
		case pgast.GroupingSetEmpty:
			d.write("()")
		case pgast.GroupingSetRollup:
			d.write("ROLLUP (")
			d.exprList(gs.GetContent())
			d.writeByte(')')
		case pgast.GroupingSetCube:
			d.write("CUBE (")
			d.exprList(gs.GetContent())
			d.writeByte(')')
		case pgast.GroupingSetSets:
			d.write("GROUPING SETS (")
			d.groupByList(gs.GetContent(), true)
			d.writeByte(')')
		default:
			d.fail()
		}
	}
}

// withClause is deparseWithClause with deparseCommonTableExpr.
func (d *deparser) withClause(w *pgast.WithClause) {
	d.appendPartGroup("WITH")
	if w.GetRecursive() {
		d.write("RECURSIVE ")
	}
	for i, n := range w.GetCtes() {
		cte := as[*pgast.CommonTableExpr](n)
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
		case pgast.CTEMaterializeAlways:
			d.write("MATERIALIZED ")
		case pgast.CTEMaterializeNever:
			d.write("NOT MATERIALIZED ")
		}
		d.writeByte('(')
		d.selectStmt(as[*pgast.SelectStmt](cte.GetCtequery()), ctxNone)
		d.writeByte(')')
		d.cteSearchCycle(cte)
	}
	d.removeTrailingSpace()
}

// nameList is deparseNameList.
func (d *deparser) nameList(names []pgast.Node) {
	for i, n := range names {
		if i > 0 {
			d.write(", ")
		}
		d.write(quoteIdent(as[*pgast.String](n).GetSval()))
	}
}

// lockingClause is deparseLockingClause.
func (d *deparser) lockingClause(l *pgast.LockingClause) {
	kw, ok := map[pgast.LockClauseStrength]string{
		pgast.LCSForKeyShare: "FOR KEY SHARE", pgast.LCSForShare: "FOR SHARE",
		pgast.LCSForNoKeyUpdate: "FOR NO KEY UPDATE", pgast.LCSForUpdate: "FOR UPDATE",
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
			d.rangeVar(as[*pgast.RangeVar](r))
		}
		d.writeByte(' ')
	}
	switch l.GetWaitPolicy() {
	case pgast.LockWaitError:
		d.write("NOWAIT")
	case pgast.LockWaitSkip:
		d.write("SKIP LOCKED")
	}
	d.removeTrailingSpace()
}

// tableRef is deparseTableRef.
func (d *deparser) tableRef(n pgast.Node) {
	if !d.enter() {
		d.leave()
		return
	}
	defer d.leave()
	switch v := n.(type) {
	case *pgast.RangeVar:
		d.rangeVar(v)
	case *pgast.RangeTableSample:
		rts := v
		d.rangeVar(as[*pgast.RangeVar](rts.GetRelation()))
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
	case *pgast.RangeFunction:
		d.rangeFunction(v)
	case *pgast.RangeSubselect:
		rs := v
		if rs.GetLateral() {
			d.write("LATERAL ")
		}
		d.writeByte('(')
		d.selectStmt(as[*pgast.SelectStmt](rs.GetSubquery()), ctxNone)
		d.writeByte(')')
		if rs.GetAlias() != nil {
			d.writeByte(' ')
			d.alias(rs.GetAlias())
		}
	case *pgast.JoinExpr:
		d.joinExpr(v)
	case *pgast.RangeTableFunc:
		d.rangeTableFunc(v)
	case *pgast.JsonTable:
		d.jsonTable(v)
	default:
		d.fail()
	}
}

// rangeVar is deparseRangeVar.
func (d *deparser) rangeVar(rv *pgast.RangeVar) {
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
func (d *deparser) alias(a *pgast.Alias) {
	d.write(quoteIdent(a.GetAliasname()))
	if cols := a.GetColnames(); len(cols) > 0 {
		d.writeByte('(')
		d.nameList(cols)
		d.writeByte(')')
	}
}

// joinExpr is deparseJoinExpr.
func (d *deparser) joinExpr(j *pgast.JoinExpr) {
	if j.GetLarg() == nil || j.GetRarg() == nil {
		d.fail()
		return
	}
	aliasParens := j.GetAlias() != nil
	rargParens := as[*pgast.JoinExpr](j.GetRarg()) != nil && as[*pgast.JoinExpr](j.GetRarg()).GetAlias() == nil
	if aliasParens {
		d.writeByte('(')
	}
	d.tableRef(j.GetLarg())
	d.appendPart(true)
	if j.GetIsNatural() {
		d.write("NATURAL ")
	}
	switch j.GetJointype() {
	case pgast.JoinInner:
		if !j.GetIsNatural() && j.GetQuals() == nil && len(j.GetUsingClause()) == 0 {
			d.write("CROSS ")
		}
	case pgast.JoinLeft:
		d.write("LEFT ")
	case pgast.JoinFull:
		d.write("FULL ")
	case pgast.JoinRight:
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
func (d *deparser) rangeFunction(rf *pgast.RangeFunction) {
	if rf.GetLateral() {
		d.write("LATERAL ")
	}
	fn := func(pair pgast.Node) {
		items := as[*pgast.List](pair).GetItems()
		if len(items) != 2 {
			d.fail()
			return
		}
		d.funcExprWindowless(items[0])
		if !rf.GetIsRowsfrom() {
			return
		}
		d.writeByte(' ')
		if defs := as[*pgast.List](items[1]).GetItems(); len(defs) > 0 {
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
func (d *deparser) columnDefs(defs []pgast.Node) {
	for i, n := range defs {
		cd := as[*pgast.ColumnDef](n)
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
func (d *deparser) funcExprWindowless(n pgast.Node) {
	switch v := n.(type) {
	case *pgast.FuncCall:
		d.funcCall(v, ctxNone)
	case *pgast.TypeCast:
		d.typeCast(v, ctxFuncExpr)
	case *pgast.SQLValueFunction, *pgast.CoalesceExpr, *pgast.MinMaxExpr, *pgast.XmlExpr,
		*pgast.XmlSerialize:
		d.funcExpr(n, ctxNone)
	default:
		// The SQL/JSON functions hit an Assert in deparseFuncExprWindowless,
		// which release builds skip: libpg_query prints nothing for them.
	}
}
