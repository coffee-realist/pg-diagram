package pgparser

import (
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// expr is deparseExpr, the a_expr rule.
func (d *deparser) expr(n pgast.Node, ctx deparseCtx) {
	if n == nil || !d.enter() {
		d.leave()
		return
	}
	defer d.leave()
	switch v := n.(type) {
	case *pgast.ColumnRef, *pgast.A_Const, *pgast.ParamRef, *pgast.A_Indirection,
		*pgast.CaseExpr, *pgast.SubLink, *pgast.A_ArrayExpr, *pgast.RowExpr,
		*pgast.GroupingFunc:
		d.cExpr(n)
	case *pgast.TypeCast:
		d.typeCast(v, ctxNone)
	case *pgast.CollateClause:
		d.collateClause(v)
	case *pgast.A_Expr:
		d.aExpr(v, ctxAExpr)
	case *pgast.BoolExpr:
		d.boolExpr(v)
	case *pgast.NullTest:
		d.expr(v.GetArg(), ctxAExpr)
		if v.GetNulltesttype() == pgast.IsNotNull {
			d.write(" IS NOT NULL")
		} else {
			d.write(" IS NULL")
		}
	case *pgast.BooleanTest:
		d.booleanTest(v)
	case *pgast.JsonIsPredicate:
		d.jsonIsPredicate(v)
	case *pgast.SetToDefault:
		d.write("DEFAULT")
	case *pgast.MergeSupportFunc:
		d.write("merge_action() ")
	case *pgast.JsonParseExpr, *pgast.JsonScalarExpr, *pgast.JsonSerializeExpr,
		*pgast.JsonFuncExpr:
		d.jsonExprNode(n)
	case *pgast.FuncCall, *pgast.SQLValueFunction, *pgast.MinMaxExpr,
		*pgast.CoalesceExpr, *pgast.XmlExpr, *pgast.XmlSerialize,
		*pgast.JsonObjectAgg, *pgast.JsonArrayAgg, *pgast.JsonObjectConstructor,
		*pgast.JsonArrayConstructor, *pgast.JsonArrayQueryConstructor:
		d.funcExpr(n, ctx)
	default:
		d.fail()
	}
}

// bExpr is deparseBExpr: the nodes b_expr has print as they are, all others
// go through c_expr, which puts them in parentheses.
func (d *deparser) bExpr(n pgast.Node) {
	if a := as[*pgast.A_Expr](n); a != nil {
		switch a.GetKind() {
		case pgast.AExprOp, pgast.AExprDistinct, pgast.AExprNotDistinct:
			d.aExpr(a, ctxNone)
			return
		}
	}
	if b := as[*pgast.BoolExpr](n); b != nil && b.GetBoolop() == pgast.NotExpr {
		d.boolExpr(b)
		return
	}
	if x := as[*pgast.XmlExpr](n); x != nil {
		d.funcExpr(n, ctxNone)
		return
	}
	d.cExpr(n)
}

// cExpr is deparseCExpr: nodes outside c_expr go into parentheses.
func (d *deparser) cExpr(n pgast.Node) {
	if n == nil || !d.enter() {
		d.leave()
		d.fail()
		return
	}
	defer d.leave()
	switch v := n.(type) {
	case *pgast.ColumnRef:
		d.columnRef(v)
	case *pgast.A_Const:
		d.aConst(v)
	case *pgast.ParamRef:
		d.paramRef(v)
	case *pgast.A_Indirection:
		d.aIndirection(v)
	case *pgast.CaseExpr:
		d.caseExpr(v)
	case *pgast.SubLink:
		d.subLink(v)
	case *pgast.A_ArrayExpr:
		d.write("ARRAY[")
		d.exprList(v.GetElements())
		d.writeByte(']')
	case *pgast.RowExpr:
		switch v.GetRowFormat() {
		case pgast.CoerceExplicitCall:
			d.write("ROW")
		case pgast.CoerceImplicitCast:
		default:
			d.fail()
		}
		d.write("(")
		d.exprList(v.GetArgs())
		d.writeByte(')')
	case *pgast.GroupingFunc:
		d.write("GROUPING(")
		d.exprList(v.GetArgs())
		d.writeByte(')')
	case *pgast.FuncCall, *pgast.SQLValueFunction, *pgast.MinMaxExpr,
		*pgast.CoalesceExpr, *pgast.XmlExpr, *pgast.XmlSerialize,
		*pgast.JsonObjectAgg, *pgast.JsonArrayAgg, *pgast.JsonObjectConstructor,
		*pgast.JsonArrayConstructor, *pgast.JsonArrayQueryConstructor:
		d.funcExpr(n, ctxNone)
	default:
		d.writeByte('(')
		d.expr(n, ctxAExpr)
		d.writeByte(')')
	}
}

// funcExpr is deparseFuncExpr, the func_expr rule.
func (d *deparser) funcExpr(n pgast.Node, ctx deparseCtx) {
	switch v := n.(type) {
	case *pgast.FuncCall:
		d.funcCall(v, ctx)
	case *pgast.SQLValueFunction:
		d.sqlValueFunction(v)
	case *pgast.MinMaxExpr:
		if v.GetOp() == pgast.IsLeast {
			d.write("LEAST(")
		} else {
			d.write("GREATEST(")
		}
		d.exprList(v.GetArgs())
		d.writeByte(')')
	case *pgast.CoalesceExpr:
		d.write("COALESCE(")
		d.exprList(v.GetArgs())
		d.writeByte(')')
	case *pgast.XmlExpr:
		d.xmlExpr(v)
	case *pgast.XmlSerialize:
		d.xmlSerialize(v)
	case *pgast.JsonObjectAgg, *pgast.JsonArrayAgg, *pgast.JsonObjectConstructor,
		*pgast.JsonArrayConstructor, *pgast.JsonArrayQueryConstructor:
		d.jsonFuncNode(n)
	default:
		d.fail()
	}
}

// exprList is deparseExprList.
func (d *deparser) exprList(list []pgast.Node) {
	for i, n := range list {
		if i > 0 {
			d.write(", ")
		}
		d.expr(n, ctxAExpr)
	}
}

// columnRef is deparseColumnRef.
func (d *deparser) columnRef(cr *pgast.ColumnRef) {
	fields := cr.GetFields()
	if len(fields) == 0 {
		d.fail()
		return
	}
	switch f := fields[0].(type) {
	case *pgast.A_Star:
		d.writeByte('*')
	case *pgast.String:
		d.write(quoteIdent(f.GetSval()))
	}
	d.optIndirection(fields[1:])
}

// optIndirection is deparseOptIndirection.
func (d *deparser) optIndirection(ind []pgast.Node) {
	for _, n := range ind {
		switch n := n.(type) {
		case *pgast.String:
			d.writeByte('.')
			d.write(quoteIdent(n.GetSval()))
		case *pgast.A_Star:
			d.write(".*")
		case *pgast.A_Indices:
			d.writeByte('[')
			if n.GetLidx() != nil {
				d.expr(n.GetLidx(), ctxAExpr)
			}
			if n.GetIsSlice() {
				d.writeByte(':')
			}
			if n.GetUidx() != nil {
				d.expr(n.GetUidx(), ctxAExpr)
			}
			d.writeByte(']')
		default:
			d.fail()
		}
	}
}

// aIndirection is deparseAIndirection.
func (d *deparser) aIndirection(ai *pgast.A_Indirection) {
	arg, ind := ai.GetArg(), ai.GetIndirection()
	if arg == nil || len(ind) == 0 {
		d.fail()
		return
	}
	var parens bool
	switch arg.(type) {
	case *pgast.A_Indirection, *pgast.FuncCall, *pgast.A_Expr, *pgast.TypeCast,
		*pgast.RowExpr, *pgast.A_ArrayExpr, *pgast.JsonFuncExpr:
		parens = true
	case *pgast.ColumnRef:
		parens = as[*pgast.A_Indices](ind[0]) == nil
	}
	if parens {
		d.writeByte('(')
		d.expr(arg, ctxAExpr)
		d.writeByte(')')
	} else {
		d.expr(arg, ctxNone)
	}
	d.optIndirection(ind)
}

// paramRef is deparseParamRef.
func (d *deparser) paramRef(p *pgast.ParamRef) {
	if p.GetNumber() == 0 {
		d.writeByte('?')
		return
	}
	d.write("$" + strconv.Itoa(int(p.GetNumber())))
}

// aConst is deparseAConst.
func (d *deparser) aConst(c *pgast.A_Const) {
	if c.GetIsnull() {
		d.write("NULL")
		return
	}
	d.value(c, ctxConstant)
}

// value is deparseValue for the value of a constant.
func (d *deparser) value(c *pgast.A_Const, ctx deparseCtx) {
	switch v := c.GetVal().(type) {
	case *pgast.Integer:
		d.write(strconv.Itoa(int(v.GetIval())))
	case *pgast.Float:
		d.write(v.GetFval())
	case *pgast.Boolean:
		if v.GetBoolval() {
			d.write("true")
		} else {
			d.write("false")
		}
	case *pgast.String:
		if ctx == ctxConstant {
			d.stringLiteral(v.GetSval())
		} else {
			d.write(v.GetSval())
		}
	case *pgast.BitString:
		s := v.GetBsval()
		if s == "" || (s[0] != 'x' && s[0] != 'b') {
			d.fail()
			return
		}
		d.writeByte(s[0])
		d.stringLiteral(s[1:])
	default:
		d.fail()
	}
}

// stringLiteral is deparseStringLiteral: quotes and backslashes doubled,
// and E” syntax when there is a backslash.
func (d *deparser) stringLiteral(s string) {
	if strings.Contains(s, `\`) {
		d.writeByte('E')
	}
	d.writeByte('\'')
	for i := 0; i < len(s); i++ {
		// The C code stops at a NUL byte, which a string constant cannot hold.
		if s[i] == 0 {
			break
		}
		if s[i] == '\'' || s[i] == '\\' {
			d.writeByte(s[i])
		}
		d.writeByte(s[i])
	}
	d.writeByte('\'')
}

// sqlValueFunction is deparseSQLValueFunction.
func (d *deparser) sqlValueFunction(f *pgast.SQLValueFunction) {
	// The zero op is SVFOP_CURRENT_DATE: a nil node and an op without a
	// name have no keyword.
	if f == nil || !strings.HasPrefix(f.GetOp().String(), "SVFOP_") {
		d.fail()
		return
	}
	d.write(sqlValueFunctionName(f.GetOp()))
	if f.GetTypmod() != -1 {
		d.write("(" + strconv.Itoa(int(f.GetTypmod())) + ")")
	}
}

// caseExpr is deparseCaseExpr with deparseCaseWhen.
func (d *deparser) caseExpr(c *pgast.CaseExpr) {
	d.write("CASE ")
	if c.GetArg() != nil {
		d.expr(c.GetArg(), ctxAExpr)
		d.writeByte(' ')
	}
	d.increaseNesting()
	for _, w := range c.GetArgs() {
		cw := as[*pgast.CaseWhen](w)
		if cw == nil {
			d.fail()
			return
		}
		d.appendPartGroup("WHEN")
		d.expr(cw.GetExpr(), ctxAExpr)
		d.write(" THEN ")
		d.expr(cw.GetResult(), ctxAExpr)
	}
	if c.GetDefresult() != nil {
		d.appendPartGroup("ELSE")
		d.expr(c.GetDefresult(), ctxAExpr)
	}
	d.writeByte(' ')
	d.decreaseNesting()
	d.write("END")
}

// booleanTest is deparseBooleanTest.
func (d *deparser) booleanTest(b *pgast.BooleanTest) {
	if b.GetArg() == nil {
		d.fail()
		return
	}
	parens := as[*pgast.BoolExpr](b.GetArg()) != nil
	if parens {
		d.writeByte('(')
	}
	d.expr(b.GetArg(), ctxAExpr)
	if parens {
		d.writeByte(')')
	}
	s, ok := map[pgast.BoolTestType]string{
		pgast.IsTrue:       " IS TRUE",
		pgast.IsNotTrue:    " IS NOT TRUE",
		pgast.IsFalse:      " IS FALSE",
		pgast.IsNotFalse:   " IS NOT FALSE",
		pgast.IsUnknown:    " IS UNKNOWN",
		pgast.IsNotUnknown: " IS NOT UNKNOWN",
	}[b.GetBooltesttype()]
	if !ok {
		d.fail()
	}
	d.write(s)
}

// jsonIsPredicate is deparseJsonIsPredicate; the parser makes only the
// default format, which prints nothing.
func (d *deparser) jsonIsPredicate(j *pgast.JsonIsPredicate) {
	if f := j.GetFormat(); f == nil || f.GetFormatType() != pgast.JSFormatDefault {
		d.fail()
		return
	}
	d.expr(j.GetExpr(), ctxAExpr)
	d.write(" IS ")
	s, ok := map[pgast.JsonValueType]string{
		pgast.JSTypeAny: "JSON ", pgast.JSTypeArray: "JSON ARRAY ",
		pgast.JSTypeObject: "JSON OBJECT ", pgast.JSTypeScalar: "JSON SCALAR ",
	}[j.GetItemType()]
	if !ok {
		d.fail()
	}
	d.write(s)
	if j.GetUniqueKeys() {
		d.write("WITH UNIQUE ")
	}
	d.removeTrailingSpace()
}

// collateClause is deparseCollateClause.
func (d *deparser) collateClause(c *pgast.CollateClause) {
	if arg := c.GetArg(); arg != nil {
		parens := as[*pgast.A_Expr](arg) != nil
		if parens {
			d.writeByte('(')
		}
		d.expr(arg, ctxAExpr)
		if parens {
			d.writeByte(')')
		}
		d.writeByte(' ')
	}
	d.write("COLLATE ")
	d.anyName(c.GetCollname())
}

// anyName is deparseAnyName: quoted names joined by dots.
func (d *deparser) anyName(names []pgast.Node) {
	for i, n := range names {
		if as[*pgast.String](n) == nil {
			d.fail()
			return
		}
		if i > 0 {
			d.writeByte('.')
		}
		d.write(quoteIdent(as[*pgast.String](n).GetSval()))
	}
}

// boolExpr is deparseBoolExpr.
func (d *deparser) boolExpr(b *pgast.BoolExpr) {
	isAndOr := func(n pgast.Node) bool {
		x := as[*pgast.BoolExpr](n)
		return x != nil && (x.GetBoolop() == pgast.AndExpr || x.GetBoolop() == pgast.OrExpr)
	}
	args := b.GetArgs()
	switch b.GetBoolop() {
	case pgast.AndExpr, pgast.OrExpr:
		for i, a := range args {
			if i > 0 {
				if b.GetBoolop() == pgast.AndExpr {
					d.appendPart(true)
					d.write("AND ")
				} else {
					d.write(" OR ")
				}
			}
			if isAndOr(a) {
				d.writeByte('(')
				d.expr(a, ctxAExpr)
				d.writeByte(')')
			} else {
				d.expr(a, ctxAExpr)
			}
		}
	case pgast.NotExpr:
		if len(args) != 1 {
			d.fail()
			return
		}
		d.write("NOT ")
		if isAndOr(args[0]) {
			d.writeByte('(')
			d.expr(args[0], ctxAExpr)
			d.writeByte(')')
		} else {
			d.expr(args[0], ctxAExpr)
		}
	default:
		d.fail()
	}
}

// needsParensAsBExpr reports whether n needs parentheses where gram.y wants
// a b_expr.
func needsParensAsBExpr(n pgast.Node) bool {
	switch n.(type) {
	case *pgast.BoolExpr, *pgast.BooleanTest, *pgast.NullTest, *pgast.A_Expr:
		return true
	}
	return false
}

// parenExpr prints n, in parentheses if parens.
func (d *deparser) parenExpr(n pgast.Node, ctx deparseCtx, parens bool) {
	if parens {
		d.writeByte('(')
	}
	d.expr(n, ctx)
	if parens {
		d.writeByte(')')
	}
}

// aExpr is deparseAExpr.
func (d *deparser) aExpr(a *pgast.A_Expr, ctx deparseCtx) {
	if a.GetRexpr() == nil {
		d.fail()
		return
	}
	l, r := a.GetLexpr(), a.GetRexpr()
	name := ""
	if names := a.GetName(); len(names) == 1 {
		name = as[*pgast.String](names[0]).GetSval()
	}
	switch a.GetKind() {
	case pgast.AExprOp:
		if l != nil {
			d.parenExpr(l, ctx, needsParensAsBExpr(l))
			d.writeByte(' ')
		}
		d.qualOp(a.GetName())
		d.writeByte(' ')
		d.parenExpr(r, ctx, needsParensAsBExpr(r))
	case pgast.AExprOpAny, pgast.AExprOpAll:
		d.expr(l, ctx)
		d.writeByte(' ')
		d.subqueryOp(a.GetName())
		if a.GetKind() == pgast.AExprOpAny {
			d.write(" ANY(")
		} else {
			d.write(" ALL(")
		}
		d.expr(r, ctx)
		d.writeByte(')')
	case pgast.AExprDistinct:
		d.parenExpr(l, ctx, needsParensAsBExpr(l))
		d.write(" IS DISTINCT FROM ")
		d.parenExpr(r, ctx, needsParensAsBExpr(r))
	case pgast.AExprNotDistinct:
		d.expr(l, ctx)
		d.write(" IS NOT DISTINCT FROM ")
		d.expr(r, ctx)
	case pgast.AExprNullIf:
		d.write("NULLIF(")
		d.expr(l, ctx)
		d.write(", ")
		d.expr(r, ctx)
		d.writeByte(')')
	case pgast.AExprIn:
		d.expr(l, ctx)
		d.writeByte(' ')
		switch name {
		case "=":
			d.write("IN ")
		case "<>":
			d.write("NOT IN ")
		default:
			d.fail()
		}
		d.writeByte('(')
		if as[*pgast.SubLink](r) != nil {
			d.subLink(as[*pgast.SubLink](r))
		} else {
			d.exprList(as[*pgast.List](r).GetItems())
		}
		d.writeByte(')')
	case pgast.AExprLike, pgast.AExprILike:
		d.expr(l, ctx)
		d.writeByte(' ')
		s, ok := map[string]string{"~~": "LIKE ", "!~~": "NOT LIKE ", "~~*": "ILIKE ", "!~~*": "NOT ILIKE "}[name]
		if !ok {
			d.fail()
		}
		d.write(s)
		d.expr(r, ctx)
	case pgast.AExprSimilar:
		d.expr(l, ctx)
		d.writeByte(' ')
		switch name {
		case "~":
			d.write("SIMILAR TO ")
		case "!~":
			d.write("NOT SIMILAR TO ")
		default:
			d.fail()
		}
		args := as[*pgast.FuncCall](r).GetArgs()
		if len(args) != 1 && len(args) != 2 {
			d.fail()
			return
		}
		d.expr(args[0], ctx)
		if len(args) == 2 {
			d.write(" ESCAPE ")
			d.expr(args[1], ctx)
		}
	case pgast.AExprBetween, pgast.AExprNotBetween,
		pgast.AExprBetweenSym, pgast.AExprNotBetweenSym:
		d.expr(l, ctx)
		d.writeByte(' ')
		d.write(name)
		d.writeByte(' ')
		for i, n := range as[*pgast.List](r).GetItems() {
			if i > 0 {
				d.write(" AND ")
			}
			d.expr(n, ctx)
		}
	default:
		d.fail()
	}
}

// isOpName reports whether s consists of operator characters only.
func isOpName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(opChars, rune(s[i])) {
			return false
		}
	}
	return true
}

// anyOperator is deparseAnyOperator: [schema.]op.
func (d *deparser) anyOperator(op []pgast.Node) {
	switch len(op) {
	case 2:
		d.write(quoteIdent(as[*pgast.String](op[0]).GetSval()))
		d.writeByte('.')
		d.write(as[*pgast.String](op[1]).GetSval())
	case 1:
		d.write(as[*pgast.String](op[0]).GetSval())
	default:
		d.fail()
	}
}

// qualOp is deparseQualOp.
func (d *deparser) qualOp(op []pgast.Node) {
	if len(op) == 1 && isOpName(as[*pgast.String](op[0]).GetSval()) {
		d.write(as[*pgast.String](op[0]).GetSval())
		return
	}
	d.write("OPERATOR(")
	d.anyOperator(op)
	d.write(")")
}

// subqueryOp is deparseSubqueryOp.
func (d *deparser) subqueryOp(op []pgast.Node) {
	if len(op) == 1 {
		s := as[*pgast.String](op[0]).GetSval()
		if w, ok := map[string]string{"~~": "LIKE", "!~~": "NOT LIKE", "~~*": "ILIKE", "!~~*": "NOT ILIKE"}[s]; ok {
			d.write(w)
			return
		}
	}
	d.qualOp(op)
}

// subLink is deparseSubLink; the subqueries go through selectStmt.
func (d *deparser) subLink(s *pgast.SubLink) {
	sel := as[*pgast.SelectStmt](s.GetSubselect())
	if sel == nil {
		d.fail()
		return
	}
	switch s.GetSubLinkType() {
	case pgast.ExistsSubLink:
		d.write("EXISTS (")
	case pgast.AllSubLink:
		d.expr(s.GetTestexpr(), ctxAExpr)
		d.writeByte(' ')
		d.subqueryOp(s.GetOperName())
		d.write(" ALL (")
	case pgast.AnySubLink:
		d.expr(s.GetTestexpr(), ctxAExpr)
		if len(s.GetOperName()) > 0 {
			d.writeByte(' ')
			d.subqueryOp(s.GetOperName())
			d.write(" ANY ")
		} else {
			d.write(" IN ")
		}
		d.writeByte('(')
	case pgast.ExprSubLink:
		d.write("(")
	case pgast.ArraySubLink:
		d.write("ARRAY(")
	default:
		d.fail()
		return
	}
	d.selectStmt(sel, ctxNone)
	d.writeByte(')')
}

// sqlValueFunctionName is the keyword of a SQLValueFunction, such as
// current_date.
func sqlValueFunctionName(op pgast.SQLValueFunctionOp) string {
	name := strings.TrimPrefix(op.String(), "SVFOP_")
	name = strings.TrimSuffix(name, "_N")
	return strings.ToLower(name)
}
