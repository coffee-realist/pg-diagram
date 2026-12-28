package pgparser

import (
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// exprClass is the class of an expression node in the parenthesisation
// model: a set of one bit. An operand position is a set of classes
// (operandPos), and an operand whose class is in the set is printed in
// parentheses. libpg_query does not reason about precedence: it wraps the
// operands of each construct by the kind of node they are, so the sets
// below are what its output shows, also where that changes the meaning
// (it prints (a OR b) IS NULL as a OR b IS NULL).
type exprClass uint32

const (
	// clsOp: A_Expr of kind OP (prefix and infix operators, OPERATOR(...)),
	// DISTINCT and NOT DISTINCT.
	clsOp exprClass = 1 << iota
	// clsPred: the other A_Expr kinds: op ANY/ALL (...), NULLIF, IN, LIKE,
	// ILIKE, SIMILAR TO and the BETWEEN forms.
	clsPred
	clsAnd
	clsOr
	clsNot
	clsNullTest
	clsBoolTest
	clsCast
	clsCollate
	// clsSigned: a numeric constant written with a sign or a point: a
	// Float constant or a negative Integer.
	clsSigned
	// clsZone: x AT TIME ZONE z and x AT LOCAL.
	clsZone
	// clsFunc: the other function calls, in SQL-standard syntax or not.
	clsFunc
	clsColumn
	clsIndirection
	clsRow
	clsArray
	// clsDefault: DEFAULT (SetToDefault).
	clsDefault
	// clsJSONQuery: JSON_EXISTS, JSON_QUERY and JSON_VALUE.
	clsJSONQuery
	// clsJSON: JSON(...), JSON_SCALAR, JSON_SERIALIZE and IS JSON. The other
	// SQL/JSON constructors and the XML functions are clsOther.
	clsJSON
	// clsOther: everything else (constants, parameters, CASE, COALESCE,
	// subqueries, ...), which no position wraps.
	clsOther
)

// operandPos is the set of classes an operand position wraps.
type operandPos = exprClass

const (
	// posAny: lists, arguments and the parts of keyword syntax: never
	// wrapped.
	posAny operandPos = 0
	// posOperand: the operands of operators, DISTINCT and the like.
	posOperand = clsOp | clsPred | clsAnd | clsOr | clsNot | clsNullTest | clsBoolTest
	// posCast: the argument of x::type.
	posCast = posOperand | clsSigned | clsZone
	// posCollate: the argument of COLLATE and the left of AT TIME ZONE.
	posCollate = clsOp | clsPred
	// posSubscript: the argument of an indirection that starts with a
	// subscript, (x)[1]; posField: of one that starts with a field, (x).f,
	// which also wraps a column reference.
	posSubscript = clsOp | clsPred | clsCast | clsZone | clsFunc | clsIndirection | clsRow | clsArray | clsJSONQuery
	posField     = posSubscript | clsColumn
	// posBoolTest: the argument of IS [NOT] TRUE, FALSE, UNKNOWN.
	posBoolTest = clsAnd | clsOr | clsNot
	// posBool: the arguments of NOT, AND and OR. The parser folds a
	// left-nested AND into one node, and OR alike, so only the nesting
	// written on the right shows: a AND (b AND c).
	posBool = clsAnd | clsOr
	// posPosition: the operands of POSITION(a IN b).
	posPosition = clsPred | clsAnd | clsOr | clsNullTest | clsBoolTest | clsCast | clsCollate | clsZone | clsDefault |
		clsJSONQuery | clsJSON
)

// classOf returns the class of an expression node.
func classOf(n pgast.Node) exprClass {
	switch n := n.(type) {
	case *pgast.A_Expr:
		switch n.Kind {
		case pgast.AExprOp, pgast.AExprDistinct, pgast.AExprNotDistinct:
			return clsOp
		}
		return clsPred
	case *pgast.BoolExpr:
		switch n.Boolop {
		case pgast.AndExpr:
			return clsAnd
		case pgast.OrExpr:
			return clsOr
		}
		return clsNot
	case *pgast.NullTest:
		return clsNullTest
	case *pgast.BooleanTest:
		return clsBoolTest
	case *pgast.TypeCast:
		return clsCast
	case *pgast.CollateClause:
		return clsCollate
	case *pgast.A_Const:
		switch v := n.Val.(type) {
		case *pgast.Float:
			return clsSigned
		case *pgast.Integer:
			if v.Ival < 0 {
				return clsSigned
			}
		}
		return clsOther
	case *pgast.FuncCall:
		if isSQLFunc(n, "timezone") {
			return clsZone
		}
		return clsFunc
	case *pgast.JsonFuncExpr:
		return clsJSONQuery
	case *pgast.JsonParseExpr, *pgast.JsonScalarExpr, *pgast.JsonSerializeExpr, *pgast.JsonIsPredicate:
		return clsJSON
	case *pgast.ColumnRef:
		return clsColumn
	case *pgast.A_Indirection:
		return clsIndirection
	case *pgast.RowExpr:
		return clsRow
	case *pgast.A_ArrayExpr:
		return clsArray
	case *pgast.SetToDefault:
		return clsDefault
	}
	return clsOther
}

// exprAt prints n at an operand position: in parentheses when its class is
// one the position wraps.
func (p *printer) exprAt(pos operandPos, n pgast.Node) {
	if classOf(n)&pos != 0 {
		p.open()
		p.expr(n)
		p.close()
		return
	}
	p.expr(n)
}

// exprList prints expressions separated by commas.
func (p *printer) exprList(list []pgast.Node) {
	for i, n := range list {
		if i > 0 {
			p.comma()
		}
		p.expr(n)
	}
}

// expr prints an expression in a position that wraps nothing (posAny).
func (p *printer) expr(n pgast.Node) {
	if p.err != nil {
		return
	}
	if !p.enter() {
		return
	}
	defer p.leave()
	switch n := n.(type) {
	case *pgast.A_Const:
		p.aConst(n)
	case *pgast.ColumnRef:
		p.columnRef(n)
	case *pgast.ParamRef:
		p.paramRef(n)
	case *pgast.A_Expr:
		p.aExpr(n)
	case *pgast.BoolExpr:
		p.boolExpr(n)
	case *pgast.NullTest:
		p.exprAt(posAny, n.Arg)
		if n.Nulltesttype == pgast.IsNotNull {
			p.words("IS", "NOT", "NULL")
		} else {
			p.words("IS", "NULL")
		}
	case *pgast.BooleanTest:
		p.booleanTest(n)
	case *pgast.TypeCast:
		p.typeCast(n)
	case *pgast.CollateClause:
		p.exprAt(posCollate, n.Arg)
		p.word("COLLATE")
		p.name(n.Collname)
	case *pgast.FuncCall:
		p.funcCall(n)
	case *pgast.A_Indirection:
		p.indirection(n)
	case *pgast.A_ArrayExpr:
		p.arrayExpr(n)
	case *pgast.RowExpr:
		if n.RowFormat == pgast.CoerceExplicitCall {
			p.word("ROW")
			p.call()
		} else {
			p.open()
		}
		p.exprList(n.Args)
		p.close()
	case *pgast.CaseExpr:
		p.caseExpr(n)
	case *pgast.CoalesceExpr:
		p.word("COALESCE")
		p.call()
		p.exprList(n.Args)
		p.close()
	case *pgast.MinMaxExpr:
		if n.Op == pgast.IsLeast {
			p.word("LEAST")
		} else {
			p.word("GREATEST")
		}
		p.call()
		p.exprList(n.Args)
		p.close()
	case *pgast.GroupingFunc:
		p.word("GROUPING")
		p.call()
		p.exprList(n.Args)
		p.close()
	case *pgast.MergeSupportFunc:
		p.word("merge_action")
		p.call()
		p.close()
		p.blank() // libpg_query leaves a blank after it: "merge_action()  + 1"
	case *pgast.SQLValueFunction:
		p.sqlValueFunction(n)
	case *pgast.SetToDefault:
		p.word("DEFAULT")
	case *pgast.SubLink:
		p.subLink(n)
	default:
		p.otherExpr(n)
	}
}

func (p *printer) aConst(c *pgast.A_Const) {
	if c.Isnull {
		p.word("NULL")
		return
	}
	switch v := c.Val.(type) {
	case *pgast.Integer:
		p.word(strconv.FormatInt(int64(v.Ival), 10))
	case *pgast.Float:
		p.word(v.Fval)
	case *pgast.Boolean:
		if v.Boolval {
			p.word("true")
		} else {
			p.word("false")
		}
	case *pgast.String:
		p.word(stringLiteral(v.Sval))
	case *pgast.BitString:
		if v.Bsval == "" {
			p.failNode(c)
			return
		}
		p.word(v.Bsval[:1] + "'" + v.Bsval[1:] + "'")
	default:
		p.failNode(c)
	}
}

// stringLiteral quotes s as a SQL string constant: quotes doubled, and the
// E'...' form with doubled backslashes when s holds a backslash. The value
// ends at a NUL byte, as the C string of libpg_query does.
func stringLiteral(s string) string {
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	q := strings.ReplaceAll(s, "'", "''")
	if strings.Contains(s, `\`) {
		return "E'" + strings.ReplaceAll(q, `\`, `\\`) + "'"
	}
	return "'" + q + "'"
}

func (p *printer) columnRef(c *pgast.ColumnRef) {
	if len(c.Fields) == 0 {
		p.failNode(c)
		return
	}
	var b strings.Builder
	for i, f := range c.Fields {
		if i > 0 {
			b.WriteByte('.')
		}
		switch f := f.(type) {
		case *pgast.String:
			b.WriteString(quoteIdent(f.Sval))
		case *pgast.A_Star:
			b.WriteByte('*')
		default:
			p.failNode(f)
			return
		}
	}
	p.word(b.String())
}

func (p *printer) paramRef(r *pgast.ParamRef) {
	if r.Number == 0 {
		p.word("?")
		return
	}
	p.word("$" + strconv.FormatInt(int64(r.Number), 10))
}

// indirection prints (arg).field, (arg)[i] and their chains.
func (p *printer) indirection(n *pgast.A_Indirection) {
	if !p.enter() { // an indirection counts two levels of the bound
		return
	}
	defer p.leave()
	pos := posSubscript
	if len(n.Indirection) > 0 {
		if _, ok := n.Indirection[0].(*pgast.A_Indices); !ok {
			pos = posField
		}
	}
	p.exprAt(pos, n.Arg)
	p.indirectionList(n.Indirection)
}

// indirectionList prints field selections, ".*" and subscripts, each
// sticking to what precedes it.
func (p *printer) indirectionList(list []pgast.Node) {
	for _, ind := range list {
		switch ind := ind.(type) {
		case *pgast.String:
			p.glued(".")
			p.ident(ind.Sval)
		case *pgast.A_Star:
			p.glued(".")
			p.word("*")
		case *pgast.A_Indices:
			p.sub()
			if ind.IsSlice {
				if ind.Lidx != nil {
					p.expr(ind.Lidx)
				}
				p.glued(":")
				if ind.Uidx != nil {
					p.expr(ind.Uidx)
				}
			} else {
				p.expr(ind.Uidx)
			}
			p.subClose()
		default:
			p.failNode(ind)
		}
	}
}

func (p *printer) arrayExpr(n *pgast.A_ArrayExpr) {
	if !p.enter() { // an array constructor counts two levels of the bound
		return
	}
	defer p.leave()
	p.word("ARRAY")
	p.sub()
	p.exprList(n.Elements)
	p.subClose()
}

func (p *printer) boolExpr(n *pgast.BoolExpr) {
	switch n.Boolop {
	case pgast.NotExpr:
		if len(n.Args) != 1 {
			p.failNode(n)
			return
		}
		p.word("NOT")
		p.exprAt(posBool, n.Args[0])
	case pgast.AndExpr, pgast.OrExpr:
		op := "AND"
		if n.Boolop == pgast.OrExpr {
			op = "OR"
		}
		for i, a := range n.Args {
			if i > 0 {
				if n.Boolop == pgast.AndExpr {
					p.trim()
				}
				p.word(op)
			}
			p.exprAt(posBool, a)
		}
	default:
		p.failNode(n)
	}
}

func (p *printer) booleanTest(n *pgast.BooleanTest) {
	p.exprAt(posBoolTest, n.Arg)
	p.word("IS")
	switch n.Booltesttype {
	case pgast.IsTrue:
		p.word("TRUE")
	case pgast.IsNotTrue:
		p.words("NOT", "TRUE")
	case pgast.IsFalse:
		p.word("FALSE")
	case pgast.IsNotFalse:
		p.words("NOT", "FALSE")
	case pgast.IsUnknown:
		p.word("UNKNOWN")
	case pgast.IsNotUnknown:
		p.words("NOT", "UNKNOWN")
	default:
		p.failNode(n)
	}
}

// opName returns the operator of an A_Expr or SubLink as written: a bare
// operator, or OPERATOR(schema.op) for a qualified one.
func (p *printer) opName(names []pgast.Node) (string, bool) {
	switch len(names) {
	case 1:
		if s, ok := names[0].(*pgast.String); ok && s != nil {
			return s.Sval, true
		}
	case 2:
		schema, ok1 := names[0].(*pgast.String)
		op, ok2 := names[1].(*pgast.String)
		if ok1 && ok2 && schema != nil && op != nil {
			return "OPERATOR(" + quoteIdent(schema.Sval) + "." + op.Sval + ")", true
		}
	}
	return "", false
}

// likeOps are the operators that op ANY/ALL prints as LIKE and ILIKE.
var likeOps = map[string]string{
	"~~":   "LIKE",
	"!~~":  "NOT LIKE",
	"~~*":  "ILIKE",
	"!~~*": "NOT ILIKE",
}

func (p *printer) aExpr(n *pgast.A_Expr) {
	op, ok := p.opName(n.Name)
	if !ok {
		p.failNode(n)
		return
	}
	switch n.Kind {
	case pgast.AExprOp:
		if n.Lexpr != nil {
			p.exprAt(posOperand, n.Lexpr)
		}
		p.word(op)
		p.exprAt(posOperand, n.Rexpr)
	case pgast.AExprOpAny, pgast.AExprOpAll:
		p.expr(n.Lexpr)
		if w, ok := likeOps[op]; ok {
			op = w
		}
		p.word(op)
		if n.Kind == pgast.AExprOpAny {
			p.word("ANY")
		} else {
			p.word("ALL")
		}
		p.call()
		p.expr(n.Rexpr)
		p.close()
	case pgast.AExprDistinct:
		p.exprAt(posOperand, n.Lexpr)
		p.words("IS", "DISTINCT", "FROM")
		p.exprAt(posOperand, n.Rexpr)
	case pgast.AExprNotDistinct:
		p.expr(n.Lexpr)
		p.words("IS", "NOT", "DISTINCT", "FROM")
		p.expr(n.Rexpr)
	case pgast.AExprNullIf:
		p.word("NULLIF")
		p.call()
		p.expr(n.Lexpr)
		p.comma()
		p.expr(n.Rexpr)
		p.close()
	case pgast.AExprIn:
		list, ok := n.Rexpr.(*pgast.List)
		if !ok || list == nil || (op != "=" && op != "<>") {
			p.failNode(n)
			return
		}
		p.expr(n.Lexpr)
		if op == "<>" {
			p.word("NOT")
		}
		p.word("IN")
		p.open()
		p.exprList(list.Items)
		p.close()
	case pgast.AExprLike, pgast.AExprILike, pgast.AExprSimilar:
		p.likeExpr(n, op)
	case pgast.AExprBetween, pgast.AExprNotBetween, pgast.AExprBetweenSym, pgast.AExprNotBetweenSym:
		list, ok := n.Rexpr.(*pgast.List)
		if !ok || list == nil || len(list.Items) != 2 {
			p.failNode(n)
			return
		}
		p.expr(n.Lexpr)
		switch n.Kind {
		case pgast.AExprBetween:
			p.word("BETWEEN")
		case pgast.AExprNotBetween:
			p.words("NOT", "BETWEEN")
		case pgast.AExprBetweenSym:
			p.words("BETWEEN", "SYMMETRIC")
		default:
			p.words("NOT", "BETWEEN", "SYMMETRIC")
		}
		p.expr(list.Items[0])
		p.word("AND")
		p.expr(list.Items[1])
	default:
		p.failNode(n)
	}
}

// likeExpr prints [NOT] LIKE, ILIKE and SIMILAR TO. The pattern of SIMILAR
// TO is a call of similar_to_escape(pattern [, escape]), printed back as
// the pattern and its ESCAPE.
func (p *printer) likeExpr(n *pgast.A_Expr, op string) {
	var kw string
	not := false
	switch n.Kind {
	case pgast.AExprLike:
		kw, not = "LIKE", op == "!~~"
		if !not && op != "~~" {
			p.failNode(n)
			return
		}
	case pgast.AExprILike:
		kw, not = "ILIKE", op == "!~~*"
		if !not && op != "~~*" {
			p.failNode(n)
			return
		}
	default:
		kw, not = "SIMILAR TO", op == "!~"
		if !not && op != "~" {
			p.failNode(n)
			return
		}
	}
	p.expr(n.Lexpr)
	if not {
		p.word("NOT")
	}
	p.word(kw)
	if n.Kind != pgast.AExprSimilar {
		p.expr(n.Rexpr)
		return
	}
	fc, ok := n.Rexpr.(*pgast.FuncCall)
	if !ok || fc == nil || !hasName(fc.Funcname, "pg_catalog", "similar_to_escape") ||
		len(fc.Args) < 1 || len(fc.Args) > 2 {
		p.failNode(n)
		return
	}
	p.expr(fc.Args[0])
	if len(fc.Args) == 2 {
		p.word("ESCAPE")
		p.expr(fc.Args[1])
	}
}

// hasName reports whether names is the qualified name parts.
func hasName(names []pgast.Node, parts ...string) bool {
	if len(names) != len(parts) {
		return false
	}
	for i, part := range parts {
		s, ok := names[i].(*pgast.String)
		if !ok || s == nil || s.Sval != part {
			return false
		}
	}
	return true
}

func (p *printer) caseExpr(n *pgast.CaseExpr) {
	p.word("CASE")
	if n.Arg != nil {
		p.expr(n.Arg)
		p.trim()
	}
	for _, a := range n.Args {
		w, ok := a.(*pgast.CaseWhen)
		if !ok || w == nil {
			p.failNode(a)
			return
		}
		p.word("WHEN")
		p.expr(w.Expr)
		p.word("THEN")
		p.expr(w.Result)
		p.trim()
	}
	if n.Defresult != nil {
		p.word("ELSE")
		p.expr(n.Defresult)
		p.trim()
	}
	p.word("END")
}

// svfNames are the names of SQLValueFunction ops, as printed.
var svfNames = map[pgast.SQLValueFunctionOp]string{
	pgast.SVFOpCurrentDate:       "current_date",
	pgast.SVFOpCurrentTime:       "current_time",
	pgast.SVFOpCurrentTimeN:      "current_time",
	pgast.SVFOpCurrentTimestamp:  "current_timestamp",
	pgast.SVFOpCurrentTimestampN: "current_timestamp",
	pgast.SVFOpLocalTime:         "localtime",
	pgast.SVFOpLocalTimeN:        "localtime",
	pgast.SVFOpLocalTimestamp:    "localtimestamp",
	pgast.SVFOpLocalTimestampN:   "localtimestamp",
	pgast.SVFOpCurrentRole:       "current_role",
	pgast.SVFOpCurrentUser:       "current_user",
	pgast.SVFOpUser:              "user",
	pgast.SVFOpSessionUser:       "session_user",
	pgast.SVFOpCurrentCatalog:    "current_catalog",
	pgast.SVFOpCurrentSchema:     "current_schema",
}

func (p *printer) sqlValueFunction(n *pgast.SQLValueFunction) {
	name, ok := svfNames[n.Op]
	if !ok {
		p.failNode(n)
		return
	}
	p.word(name)
	switch n.Op {
	case pgast.SVFOpCurrentTimeN, pgast.SVFOpCurrentTimestampN, pgast.SVFOpLocalTimeN, pgast.SVFOpLocalTimestampN:
		p.call()
		p.word(strconv.FormatInt(int64(n.Typmod), 10))
		p.close()
	}
}

// subLink prints a subquery in an expression; the query itself is printed
// by selectStmt.
func (p *printer) subLink(n *pgast.SubLink) {
	sel, ok := n.Subselect.(*pgast.SelectStmt)
	if !ok || sel == nil {
		p.failNode(n)
		return
	}
	switch n.SubLinkType {
	case pgast.ExistsSubLink:
		p.word("EXISTS")
		p.open()
	case pgast.AnySubLink, pgast.AllSubLink:
		p.expr(n.Testexpr)
		if len(n.OperName) == 0 && n.SubLinkType == pgast.AnySubLink {
			p.word("IN")
		} else {
			op, ok := p.opName(n.OperName)
			if !ok {
				p.failNode(n)
				return
			}
			if w, ok := likeOps[op]; ok {
				op = w
			}
			p.word(op)
			if n.SubLinkType == pgast.AnySubLink {
				p.word("ANY")
			} else {
				p.word("ALL")
			}
		}
		p.open()
	case pgast.ExprSubLink:
		p.open()
	case pgast.ArraySubLink:
		p.word("ARRAY")
		p.call()
	default:
		p.failNode(n)
		return
	}
	p.selectStmt(sel)
	p.close()
}

// otherExpr routes the XML and SQL/JSON nodes to their printers in
// print_xmljson.go and fails for nodes that are no expression.
func (p *printer) otherExpr(n pgast.Node) {
	switch n := n.(type) {
	case *pgast.XmlExpr:
		p.xmlExpr(n)
	case *pgast.XmlSerialize:
		p.xmlSerialize(n)
	case *pgast.JsonObjectConstructor:
		p.jsonObjectConstructor(n)
	case *pgast.JsonArrayConstructor:
		p.jsonArrayConstructor(n)
	case *pgast.JsonArrayQueryConstructor:
		p.jsonArrayQueryConstructor(n)
	case *pgast.JsonObjectAgg:
		p.jsonObjectAgg(n)
	case *pgast.JsonArrayAgg:
		p.jsonArrayAgg(n)
	case *pgast.JsonParseExpr:
		p.jsonParseExpr(n)
	case *pgast.JsonScalarExpr:
		p.jsonScalarExpr(n)
	case *pgast.JsonSerializeExpr:
		p.jsonSerializeExpr(n)
	case *pgast.JsonFuncExpr:
		p.jsonFuncExpr(n)
	case *pgast.JsonIsPredicate:
		p.jsonIsPredicate(n)
	default:
		p.failNode(n)
	}
}
