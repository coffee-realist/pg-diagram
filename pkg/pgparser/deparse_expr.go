package pgparser

import (
	"strconv"
	"strings"

	pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// expr is deparseExpr, the a_expr rule.
func (d *deparser) expr(n *pg_query.Node, ctx deparseCtx) {
	if n == nil || !d.enter() {
		d.leave()
		return
	}
	defer d.leave()
	switch v := n.GetNode().(type) {
	case *pg_query.Node_ColumnRef, *pg_query.Node_AConst, *pg_query.Node_ParamRef, *pg_query.Node_AIndirection,
		*pg_query.Node_CaseExpr, *pg_query.Node_SubLink, *pg_query.Node_AArrayExpr, *pg_query.Node_RowExpr,
		*pg_query.Node_GroupingFunc:
		d.cExpr(n)
	case *pg_query.Node_TypeCast:
		d.typeCast(v.TypeCast, ctxNone)
	case *pg_query.Node_CollateClause:
		d.collateClause(v.CollateClause)
	case *pg_query.Node_AExpr:
		d.aExpr(v.AExpr, ctxAExpr)
	case *pg_query.Node_BoolExpr:
		d.boolExpr(v.BoolExpr)
	case *pg_query.Node_NullTest:
		d.expr(v.NullTest.GetArg(), ctxAExpr)
		if v.NullTest.GetNulltesttype() == pg_query.NullTestType_IS_NOT_NULL {
			d.write(" IS NOT NULL")
		} else {
			d.write(" IS NULL")
		}
	case *pg_query.Node_BooleanTest:
		d.booleanTest(v.BooleanTest)
	case *pg_query.Node_JsonIsPredicate:
		d.jsonIsPredicate(v.JsonIsPredicate)
	case *pg_query.Node_SetToDefault:
		d.write("DEFAULT")
	case *pg_query.Node_MergeSupportFunc:
		d.write("merge_action() ")
	case *pg_query.Node_JsonParseExpr, *pg_query.Node_JsonScalarExpr, *pg_query.Node_JsonSerializeExpr,
		*pg_query.Node_JsonFuncExpr:
		d.jsonExprNode(n)
	case *pg_query.Node_FuncCall, *pg_query.Node_SqlvalueFunction, *pg_query.Node_MinMaxExpr,
		*pg_query.Node_CoalesceExpr, *pg_query.Node_XmlExpr, *pg_query.Node_XmlSerialize,
		*pg_query.Node_JsonObjectAgg, *pg_query.Node_JsonArrayAgg, *pg_query.Node_JsonObjectConstructor,
		*pg_query.Node_JsonArrayConstructor, *pg_query.Node_JsonArrayQueryConstructor:
		d.funcExpr(n, ctx)
	default:
		d.fail()
	}
}

// bExpr is deparseBExpr: the nodes b_expr has print as they are, all others
// go through c_expr, which puts them in parentheses.
func (d *deparser) bExpr(n *pg_query.Node) {
	if a := n.GetAExpr(); a != nil {
		switch a.GetKind() {
		case pg_query.A_Expr_Kind_AEXPR_OP, pg_query.A_Expr_Kind_AEXPR_DISTINCT, pg_query.A_Expr_Kind_AEXPR_NOT_DISTINCT:
			d.aExpr(a, ctxNone)
			return
		}
	}
	if b := n.GetBoolExpr(); b != nil && b.GetBoolop() == pg_query.BoolExprType_NOT_EXPR {
		d.boolExpr(b)
		return
	}
	if x := n.GetXmlExpr(); x != nil {
		d.funcExpr(n, ctxNone)
		return
	}
	d.cExpr(n)
}

// cExpr is deparseCExpr: nodes outside c_expr go into parentheses.
func (d *deparser) cExpr(n *pg_query.Node) {
	if n == nil || !d.enter() {
		d.leave()
		d.fail()
		return
	}
	defer d.leave()
	switch v := n.GetNode().(type) {
	case *pg_query.Node_ColumnRef:
		d.columnRef(v.ColumnRef)
	case *pg_query.Node_AConst:
		d.aConst(v.AConst)
	case *pg_query.Node_ParamRef:
		d.paramRef(v.ParamRef)
	case *pg_query.Node_AIndirection:
		d.aIndirection(v.AIndirection)
	case *pg_query.Node_CaseExpr:
		d.caseExpr(v.CaseExpr)
	case *pg_query.Node_SubLink:
		d.subLink(v.SubLink)
	case *pg_query.Node_AArrayExpr:
		d.write("ARRAY[")
		d.exprList(v.AArrayExpr.GetElements())
		d.writeByte(']')
	case *pg_query.Node_RowExpr:
		switch v.RowExpr.GetRowFormat() {
		case pg_query.CoercionForm_COERCE_EXPLICIT_CALL:
			d.write("ROW")
		case pg_query.CoercionForm_COERCE_IMPLICIT_CAST:
		default:
			d.fail()
		}
		d.write("(")
		d.exprList(v.RowExpr.GetArgs())
		d.writeByte(')')
	case *pg_query.Node_GroupingFunc:
		d.write("GROUPING(")
		d.exprList(v.GroupingFunc.GetArgs())
		d.writeByte(')')
	case *pg_query.Node_FuncCall, *pg_query.Node_SqlvalueFunction, *pg_query.Node_MinMaxExpr,
		*pg_query.Node_CoalesceExpr, *pg_query.Node_XmlExpr, *pg_query.Node_XmlSerialize,
		*pg_query.Node_JsonObjectAgg, *pg_query.Node_JsonArrayAgg, *pg_query.Node_JsonObjectConstructor,
		*pg_query.Node_JsonArrayConstructor, *pg_query.Node_JsonArrayQueryConstructor:
		d.funcExpr(n, ctxNone)
	default:
		d.writeByte('(')
		d.expr(n, ctxAExpr)
		d.writeByte(')')
	}
}

// funcExpr is deparseFuncExpr, the func_expr rule.
func (d *deparser) funcExpr(n *pg_query.Node, ctx deparseCtx) {
	switch v := n.GetNode().(type) {
	case *pg_query.Node_FuncCall:
		d.funcCall(v.FuncCall, ctx)
	case *pg_query.Node_SqlvalueFunction:
		d.sqlValueFunction(v.SqlvalueFunction)
	case *pg_query.Node_MinMaxExpr:
		if v.MinMaxExpr.GetOp() == pg_query.MinMaxOp_IS_LEAST {
			d.write("LEAST(")
		} else {
			d.write("GREATEST(")
		}
		d.exprList(v.MinMaxExpr.GetArgs())
		d.writeByte(')')
	case *pg_query.Node_CoalesceExpr:
		d.write("COALESCE(")
		d.exprList(v.CoalesceExpr.GetArgs())
		d.writeByte(')')
	case *pg_query.Node_XmlExpr:
		d.xmlExpr(v.XmlExpr)
	case *pg_query.Node_XmlSerialize:
		d.xmlSerialize(v.XmlSerialize)
	case *pg_query.Node_JsonObjectAgg, *pg_query.Node_JsonArrayAgg, *pg_query.Node_JsonObjectConstructor,
		*pg_query.Node_JsonArrayConstructor, *pg_query.Node_JsonArrayQueryConstructor:
		d.jsonFuncNode(n)
	default:
		d.fail()
	}
}

// exprList is deparseExprList.
func (d *deparser) exprList(list []*pg_query.Node) {
	for i, n := range list {
		if i > 0 {
			d.write(", ")
		}
		d.expr(n, ctxAExpr)
	}
}

// columnRef is deparseColumnRef.
func (d *deparser) columnRef(cr *pg_query.ColumnRef) {
	fields := cr.GetFields()
	if len(fields) == 0 {
		d.fail()
		return
	}
	switch {
	case fields[0].GetAStar() != nil:
		d.writeByte('*')
	case fields[0].GetString_() != nil:
		d.write(quoteIdent(fields[0].GetString_().GetSval()))
	}
	d.optIndirection(fields[1:])
}

// optIndirection is deparseOptIndirection.
func (d *deparser) optIndirection(ind []*pg_query.Node) {
	for _, n := range ind {
		switch {
		case n.GetString_() != nil:
			d.writeByte('.')
			d.write(quoteIdent(n.GetString_().GetSval()))
		case n.GetAStar() != nil:
			d.write(".*")
		case n.GetAIndices() != nil:
			ai := n.GetAIndices()
			d.writeByte('[')
			if ai.GetLidx() != nil {
				d.expr(ai.GetLidx(), ctxAExpr)
			}
			if ai.GetIsSlice() {
				d.writeByte(':')
			}
			if ai.GetUidx() != nil {
				d.expr(ai.GetUidx(), ctxAExpr)
			}
			d.writeByte(']')
		default:
			d.fail()
		}
	}
}

// aIndirection is deparseAIndirection.
func (d *deparser) aIndirection(ai *pg_query.A_Indirection) {
	arg, ind := ai.GetArg(), ai.GetIndirection()
	if arg == nil || len(ind) == 0 {
		d.fail()
		return
	}
	var parens bool
	switch arg.GetNode().(type) {
	case *pg_query.Node_AIndirection, *pg_query.Node_FuncCall, *pg_query.Node_AExpr, *pg_query.Node_TypeCast,
		*pg_query.Node_RowExpr, *pg_query.Node_AArrayExpr, *pg_query.Node_JsonFuncExpr:
		parens = true
	case *pg_query.Node_ColumnRef:
		parens = ind[0].GetAIndices() == nil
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
func (d *deparser) paramRef(p *pg_query.ParamRef) {
	if p.GetNumber() == 0 {
		d.writeByte('?')
		return
	}
	d.write("$" + strconv.Itoa(int(p.GetNumber())))
}

// aConst is deparseAConst.
func (d *deparser) aConst(c *pg_query.A_Const) {
	if c.GetIsnull() {
		d.write("NULL")
		return
	}
	d.value(c, ctxConstant)
}

// value is deparseValue for the value of a constant.
func (d *deparser) value(c *pg_query.A_Const, ctx deparseCtx) {
	switch v := c.GetVal().(type) {
	case *pg_query.A_Const_Ival:
		d.write(strconv.Itoa(int(v.Ival.GetIval())))
	case *pg_query.A_Const_Fval:
		d.write(v.Fval.GetFval())
	case *pg_query.A_Const_Boolval:
		if v.Boolval.GetBoolval() {
			d.write("true")
		} else {
			d.write("false")
		}
	case *pg_query.A_Const_Sval:
		if ctx == ctxConstant {
			d.stringLiteral(v.Sval.GetSval())
		} else {
			d.write(v.Sval.GetSval())
		}
	case *pg_query.A_Const_Bsval:
		s := v.Bsval.GetBsval()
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
func (d *deparser) sqlValueFunction(f *pg_query.SQLValueFunction) {
	name := sqlValueFunctionName(f.GetOp())
	if f.GetOp() == pg_query.SQLValueFunctionOp_SQLVALUE_FUNCTION_OP_UNDEFINED {
		d.fail()
		return
	}
	d.write(name)
	if f.GetTypmod() != -1 {
		d.write("(" + strconv.Itoa(int(f.GetTypmod())) + ")")
	}
}

// caseExpr is deparseCaseExpr with deparseCaseWhen.
func (d *deparser) caseExpr(c *pg_query.CaseExpr) {
	d.write("CASE ")
	if c.GetArg() != nil {
		d.expr(c.GetArg(), ctxAExpr)
		d.writeByte(' ')
	}
	d.increaseNesting()
	for _, w := range c.GetArgs() {
		cw := w.GetCaseWhen()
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
func (d *deparser) booleanTest(b *pg_query.BooleanTest) {
	if b.GetArg() == nil {
		d.fail()
		return
	}
	parens := b.GetArg().GetBoolExpr() != nil
	if parens {
		d.writeByte('(')
	}
	d.expr(b.GetArg(), ctxAExpr)
	if parens {
		d.writeByte(')')
	}
	s, ok := map[pg_query.BoolTestType]string{
		pg_query.BoolTestType_IS_TRUE:        " IS TRUE",
		pg_query.BoolTestType_IS_NOT_TRUE:    " IS NOT TRUE",
		pg_query.BoolTestType_IS_FALSE:       " IS FALSE",
		pg_query.BoolTestType_IS_NOT_FALSE:   " IS NOT FALSE",
		pg_query.BoolTestType_IS_UNKNOWN:     " IS UNKNOWN",
		pg_query.BoolTestType_IS_NOT_UNKNOWN: " IS NOT UNKNOWN",
	}[b.GetBooltesttype()]
	if !ok {
		d.fail()
	}
	d.write(s)
}

// jsonIsPredicate is deparseJsonIsPredicate; the parser makes only the
// default format, which prints nothing.
func (d *deparser) jsonIsPredicate(j *pg_query.JsonIsPredicate) {
	if j.GetFormat().GetFormatType() != pg_query.JsonFormatType_JS_FORMAT_DEFAULT {
		d.fail()
		return
	}
	d.expr(j.GetExpr(), ctxAExpr)
	d.write(" IS ")
	s, ok := map[pg_query.JsonValueType]string{
		pg_query.JsonValueType_JS_TYPE_ANY: "JSON ", pg_query.JsonValueType_JS_TYPE_ARRAY: "JSON ARRAY ",
		pg_query.JsonValueType_JS_TYPE_OBJECT: "JSON OBJECT ", pg_query.JsonValueType_JS_TYPE_SCALAR: "JSON SCALAR ",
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
func (d *deparser) collateClause(c *pg_query.CollateClause) {
	if arg := c.GetArg(); arg != nil {
		parens := arg.GetAExpr() != nil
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
func (d *deparser) anyName(names []*pg_query.Node) {
	for i, n := range names {
		if n.GetString_() == nil {
			d.fail()
			return
		}
		if i > 0 {
			d.writeByte('.')
		}
		d.write(quoteIdent(n.GetString_().GetSval()))
	}
}

// boolExpr is deparseBoolExpr.
func (d *deparser) boolExpr(b *pg_query.BoolExpr) {
	isAndOr := func(n *pg_query.Node) bool {
		x := n.GetBoolExpr()
		return x != nil && (x.GetBoolop() == pg_query.BoolExprType_AND_EXPR || x.GetBoolop() == pg_query.BoolExprType_OR_EXPR)
	}
	args := b.GetArgs()
	switch b.GetBoolop() {
	case pg_query.BoolExprType_AND_EXPR, pg_query.BoolExprType_OR_EXPR:
		for i, a := range args {
			if i > 0 {
				if b.GetBoolop() == pg_query.BoolExprType_AND_EXPR {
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
	case pg_query.BoolExprType_NOT_EXPR:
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
func needsParensAsBExpr(n *pg_query.Node) bool {
	switch n.GetNode().(type) {
	case *pg_query.Node_BoolExpr, *pg_query.Node_BooleanTest, *pg_query.Node_NullTest, *pg_query.Node_AExpr:
		return true
	}
	return false
}

// parenExpr prints n, in parentheses if parens.
func (d *deparser) parenExpr(n *pg_query.Node, ctx deparseCtx, parens bool) {
	if parens {
		d.writeByte('(')
	}
	d.expr(n, ctx)
	if parens {
		d.writeByte(')')
	}
}

// aExpr is deparseAExpr.
func (d *deparser) aExpr(a *pg_query.A_Expr, ctx deparseCtx) {
	if a.GetRexpr() == nil {
		d.fail()
		return
	}
	l, r := a.GetLexpr(), a.GetRexpr()
	name := ""
	if names := a.GetName(); len(names) == 1 {
		name = names[0].GetString_().GetSval()
	}
	switch a.GetKind() {
	case pg_query.A_Expr_Kind_AEXPR_OP:
		if l != nil {
			d.parenExpr(l, ctx, needsParensAsBExpr(l))
			d.writeByte(' ')
		}
		d.qualOp(a.GetName())
		d.writeByte(' ')
		d.parenExpr(r, ctx, needsParensAsBExpr(r))
	case pg_query.A_Expr_Kind_AEXPR_OP_ANY, pg_query.A_Expr_Kind_AEXPR_OP_ALL:
		d.expr(l, ctx)
		d.writeByte(' ')
		d.subqueryOp(a.GetName())
		if a.GetKind() == pg_query.A_Expr_Kind_AEXPR_OP_ANY {
			d.write(" ANY(")
		} else {
			d.write(" ALL(")
		}
		d.expr(r, ctx)
		d.writeByte(')')
	case pg_query.A_Expr_Kind_AEXPR_DISTINCT:
		d.parenExpr(l, ctx, needsParensAsBExpr(l))
		d.write(" IS DISTINCT FROM ")
		d.parenExpr(r, ctx, needsParensAsBExpr(r))
	case pg_query.A_Expr_Kind_AEXPR_NOT_DISTINCT:
		d.expr(l, ctx)
		d.write(" IS NOT DISTINCT FROM ")
		d.expr(r, ctx)
	case pg_query.A_Expr_Kind_AEXPR_NULLIF:
		d.write("NULLIF(")
		d.expr(l, ctx)
		d.write(", ")
		d.expr(r, ctx)
		d.writeByte(')')
	case pg_query.A_Expr_Kind_AEXPR_IN:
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
		if r.GetSubLink() != nil {
			d.subLink(r.GetSubLink())
		} else {
			d.exprList(r.GetList().GetItems())
		}
		d.writeByte(')')
	case pg_query.A_Expr_Kind_AEXPR_LIKE, pg_query.A_Expr_Kind_AEXPR_ILIKE:
		d.expr(l, ctx)
		d.writeByte(' ')
		s, ok := map[string]string{"~~": "LIKE ", "!~~": "NOT LIKE ", "~~*": "ILIKE ", "!~~*": "NOT ILIKE "}[name]
		if !ok {
			d.fail()
		}
		d.write(s)
		d.expr(r, ctx)
	case pg_query.A_Expr_Kind_AEXPR_SIMILAR:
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
		args := r.GetFuncCall().GetArgs()
		if len(args) != 1 && len(args) != 2 {
			d.fail()
			return
		}
		d.expr(args[0], ctx)
		if len(args) == 2 {
			d.write(" ESCAPE ")
			d.expr(args[1], ctx)
		}
	case pg_query.A_Expr_Kind_AEXPR_BETWEEN, pg_query.A_Expr_Kind_AEXPR_NOT_BETWEEN,
		pg_query.A_Expr_Kind_AEXPR_BETWEEN_SYM, pg_query.A_Expr_Kind_AEXPR_NOT_BETWEEN_SYM:
		d.expr(l, ctx)
		d.writeByte(' ')
		d.write(name)
		d.writeByte(' ')
		for i, n := range r.GetList().GetItems() {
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
func (d *deparser) anyOperator(op []*pg_query.Node) {
	switch len(op) {
	case 2:
		d.write(quoteIdent(op[0].GetString_().GetSval()))
		d.writeByte('.')
		d.write(op[1].GetString_().GetSval())
	case 1:
		d.write(op[0].GetString_().GetSval())
	default:
		d.fail()
	}
}

// qualOp is deparseQualOp.
func (d *deparser) qualOp(op []*pg_query.Node) {
	if len(op) == 1 && isOpName(op[0].GetString_().GetSval()) {
		d.write(op[0].GetString_().GetSval())
		return
	}
	d.write("OPERATOR(")
	d.anyOperator(op)
	d.write(")")
}

// subqueryOp is deparseSubqueryOp.
func (d *deparser) subqueryOp(op []*pg_query.Node) {
	if len(op) == 1 {
		s := op[0].GetString_().GetSval()
		if w, ok := map[string]string{"~~": "LIKE", "!~~": "NOT LIKE", "~~*": "ILIKE", "!~~*": "NOT ILIKE"}[s]; ok {
			d.write(w)
			return
		}
	}
	d.qualOp(op)
}

// subLink is deparseSubLink; the subqueries go through selectStmt.
func (d *deparser) subLink(s *pg_query.SubLink) {
	sel := s.GetSubselect().GetSelectStmt()
	if sel == nil {
		d.fail()
		return
	}
	switch s.GetSubLinkType() {
	case pg_query.SubLinkType_EXISTS_SUBLINK:
		d.write("EXISTS (")
	case pg_query.SubLinkType_ALL_SUBLINK:
		d.expr(s.GetTestexpr(), ctxAExpr)
		d.writeByte(' ')
		d.subqueryOp(s.GetOperName())
		d.write(" ALL (")
	case pg_query.SubLinkType_ANY_SUBLINK:
		d.expr(s.GetTestexpr(), ctxAExpr)
		if len(s.GetOperName()) > 0 {
			d.writeByte(' ')
			d.subqueryOp(s.GetOperName())
			d.write(" ANY ")
		} else {
			d.write(" IN ")
		}
		d.writeByte('(')
	case pg_query.SubLinkType_EXPR_SUBLINK:
		d.write("(")
	case pg_query.SubLinkType_ARRAY_SUBLINK:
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
func sqlValueFunctionName(op pg_query.SQLValueFunctionOp) string {
	name := strings.TrimPrefix(op.String(), "SVFOP_")
	name = strings.TrimSuffix(name, "_N")
	return strings.ToLower(name)
}
