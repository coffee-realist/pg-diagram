package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// Expressions are parsed by precedence climbing over the operator
// precedence table of gram.y (PostgreSQL 17), lowest first. A binary
// operator's right operand takes only operators that bind tighter; the
// operators of a %nonassoc level may not follow each other, as in a = b = c.
const (
	precOr = iota + 1
	precAnd
	precNot
	precIs   // IS, ISNULL, NOTNULL
	precCmp  // < > = <= >= <>
	precLike // BETWEEN IN LIKE ILIKE SIMILAR NOT_LA
	precEscape
	precOp  // generic operators and OPERATOR()
	precAdd // + -
	precMul // * / %
	precExp // ^
	precAt  // AT TIME ZONE, AT LOCAL
	precCollate
	precUnary // unary + and -
	precTypecast
)

// aExpr parses a_expr, the full expression syntax.
func (g *gram) aExpr() (*pg_query.Node, error) { return g.exprPrec(precOr, false) }

// bExpr parses b_expr, the restricted expression of column DEFAULT clauses
// and BETWEEN bounds: no boolean operators, IS NULL, LIKE, IN, BETWEEN,
// COLLATE or AT TIME ZONE, so that the clauses after it stay apart.
func (g *gram) bExpr() (*pg_query.Node, error) { return g.exprPrec(precOr, true) }

// exprPrec parses an expression whose operators bind at least as tightly as
// minPrec; b restricts it to b_expr.
func (g *gram) exprPrec(minPrec int, b bool) (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	g.windowless = false // an operand is no func_expr_windowless
	start := g.peek()
	left, err := g.prefixExpr(b)
	if err != nil {
		return nil, err
	}
	return g.exprRest(left, start, minPrec, b)
}

// prefixExpr parses a prefix operator with its operand, or a c_expr.
func (g *gram) prefixExpr(b bool) (*pg_query.Node, error) {
	t := g.peek()
	switch {
	case t.kind == tSelf && (t.str == "+" || t.str == "-"):
		g.next()
		arg, err := g.exprPrec(precTypecast, b)
		if err != nil {
			return nil, err
		}
		if t.str == "-" {
			return doNegate(arg, loc(t)), nil
		}
		return makeSimpleAExpr(pg_query.A_Expr_Kind_AEXPR_OP, "+", nil, arg, loc(t)), nil
	case g.isQualOp():
		name, err := g.qualOp()
		if err != nil {
			return nil, err
		}
		arg, err := g.exprPrec(precOp+1, b)
		if err != nil {
			return nil, err
		}
		return makeAExpr(pg_query.A_Expr_Kind_AEXPR_OP, name, nil, arg, loc(t)), nil
	case !b && t.kind == tKeyword && t.str == "unique":
		// UNIQUE [NULLS [NOT] DISTINCT] select_with_parens: gram.y parses
		// the predicate and then rejects it.
		g.next()
		if g.accept("nulls") {
			g.accept("not")
			if err := g.expect("distinct"); err != nil {
				return nil, err
			}
		}
		if _, err := g.selectWithParens(); err != nil {
			return nil, err
		}
		return nil, g.errorAt(t, "UNIQUE predicate is not yet implemented")
	case !b && t.kind == tKeyword && t.str == "default":
		// a_expr: DEFAULT, which parse analysis rejects outside VALUES and
		// the like.
		g.next()
		return &pg_query.Node{Node: &pg_query.Node_SetToDefault{SetToDefault: &pg_query.SetToDefault{Location: loc(t)}}}, nil
	case !b && t.kind == tKeyword && t.str == "not":
		g.next()
		arg, err := g.exprPrec(precNot+1, b)
		if err != nil {
			return nil, err
		}
		return makeNotExpr(arg, loc(t)), nil
	}
	return g.cExpr()
}

// isQualOp reports whether a qual_Op starts here: a generic operator or
// OPERATOR(name).
func (g *gram) isQualOp() bool {
	return g.peek().kind == tOp || (g.is("operator") && g.peekAt(1).kind == tSelf && g.peekAt(1).str == "(")
}

// mathOps are the operators with tokens of their own (MathOp in gram.y).
var mathOps = map[string]int{
	"+": precAdd, "-": precAdd, "*": precMul, "/": precMul, "%": precMul, "^": precExp,
	"<": precCmp, ">": precCmp, "=": precCmp, "<=": precCmp, ">=": precCmp, "<>": precCmp,
}

// binaryPrec returns the precedence of the operator at the current token,
// or 0 if no operator of the a_expr (b_expr if b) grammar starts here.
//
// outer is true at the top level of an expression. There a keyword that
// cannot continue as an operator ends the expression instead, because in a
// select list it may be a bare column label: "SELECT x IS", "SELECT a AND".
// PostgreSQL has shifted the keyword by then either way, so a syntax error
// at it is reported at the token after it (shiftStop). Inside an operand
// the keyword is always an operator: "SELECT NOT x IS" fails after IS.
func (g *gram) binaryPrec(b, outer bool) int {
	t := g.peek()
	switch t.kind {
	case tSelf:
		if t.str == "::" {
			return precTypecast
		}
		return mathOps[t.str]
	case tOp:
		return precOp
	case tIdent:
		switch {
		case t.str == "operator" && g.isQualOp():
			return precOp
		case b:
			return 0
		case t.str == "at":
			// Bison shifts AT TIME as the start of AT TIME ZONE. Before any
			// other word AT is a bare label at the top level, and inside an
			// operand an operator that fails after it.
			if g.isAt(1, "local") || g.isAt(1, "time") {
				return precAt
			}
			return g.stopBefore(outer, precAt)
		}
	case tKeyword:
		if t.str == "is" {
			if b && !g.isBExprIs() || !g.isIsForm() {
				return g.stopBefore(outer, precIs)
			}
			return precIs
		}
		if b {
			return 0
		}
		switch t.str {
		case "or", "and", "between", "like", "ilike":
			prec := map[string]int{"or": precOr, "and": precAnd, "between": precLike, "like": precLike, "ilike": precLike}[t.str]
			if !canStartExpr(g.peekAt(1)) {
				return g.stopBefore(outer, prec)
			}
			return prec
		case "isnull", "notnull":
			return precIs
		case "in":
			if !g.isSelfNext("(") {
				return g.stopBefore(outer, precLike)
			}
			return precLike
		case "similar":
			if !g.isAt(1, "to") {
				return g.stopBefore(outer, precLike)
			}
			return precLike
		case "not":
			if isNotLA(g.peekAt(1)) {
				return precLike
			}
		case "collate":
			if n := g.peekAt(1); !isColID(n) {
				return g.stopBefore(outer, precCollate)
			}
			return precCollate
		}
	}
	return 0
}

// stopBefore handles a keyword that cannot continue as an operator (see
// binaryPrec): at the top level it ends the expression and marks the
// keyword, inside an operand it is the operator prec, which then fails.
func (g *gram) stopBefore(outer bool, prec int) int {
	if !outer {
		return prec
	}
	g.shiftStop = g.i + 1
	return 0
}

// canStartExpr reports whether t can begin an a_expr. Reserved keywords
// cannot, except those that begin expressions of their own.
func canStartExpr(t token) bool {
	switch t.kind {
	case tEOF:
		return false
	case tSelf:
		return t.str == "(" || t.str == "-" || t.str == "+"
	case tKeyword:
		if t.kw != kwReserved {
			return true
		}
		switch t.str {
		case "not", "case", "cast", "array", "null", "true", "false", "current_date", "current_time",
			"current_timestamp", "current_user", "current_role", "current_catalog", "localtime",
			"localtimestamp", "session_user", "user", "system_user", "default",
			"symmetric", "asymmetric", "any", "all", "some", // BETWEEN SYMMETRIC, LIKE ANY
			"unique":
			return true
		}
		return false
	}
	return true
}

// isNotLA reports whether NOT followed by t is the NOT_LA token of the
// PostgreSQL lexer, which binds like the operator it negates.
func isNotLA(t token) bool {
	return isWord(t, "between") || isWord(t, "in") || isWord(t, "like") || isWord(t, "ilike") || isWord(t, "similar")
}

// isIsForm reports whether IS starts one of the IS forms; otherwise it is
// a bare column label, as in SELECT x is.
func (g *gram) isIsForm() bool {
	k := 1
	if g.isAt(k, "not") {
		k++
	}
	switch t := g.peekAt(k); {
	case t.kind != tKeyword && t.kind != tIdent:
		return false
	default:
		switch t.str {
		case "null", "true", "false", "unknown", "distinct", "document", "normalized", "nfc", "nfd", "nfkc", "nfkd", "json":
			return true
		}
	}
	return false
}

// isBExprIs reports whether the IS here is one b_expr allows: IS [NOT]
// DISTINCT FROM or IS [NOT] DOCUMENT.
func (g *gram) isBExprIs() bool {
	k := 1
	if g.isAt(k, "not") {
		k++
	}
	return g.isAt(k, "distinct") || g.isAt(k, "document")
}

// exprRest applies the binary and postfix operators that follow left, as
// long as they bind at least as tightly as minPrec. start is the first
// token of left, the location of IS JSON.
func (g *gram) exprRest(left *pg_query.Node, start token, minPrec int, b bool) (*pg_query.Node, error) {
	for {
		prec := g.binaryPrec(b, minPrec == precOr)
		if prec == 0 || prec < minPrec {
			return left, nil
		}
		var err error
		left, err = g.binaryOp(left, start, prec, b)
		if err != nil {
			return nil, err
		}
	}
}

// binaryOp parses the operator at the current token, of precedence prec,
// with its right operand.
func (g *gram) binaryOp(left *pg_query.Node, start token, prec int, b bool) (*pg_query.Node, error) {
	t := g.peek()
	switch prec {
	case precOr, precAnd:
		g.next()
		right, err := g.exprPrec(prec+1, b)
		if err != nil {
			return nil, err
		}
		if prec == precOr {
			return makeAndOrExpr(pg_query.BoolExprType_OR_EXPR, left, right, loc(t)), nil
		}
		return makeAndOrExpr(pg_query.BoolExprType_AND_EXPR, left, right, loc(t)), nil
	case precIs:
		return g.isExpr(left, start, b)
	case precLike:
		return g.likeExpr(left)
	case precAt:
		g.next()
		if g.accept("local") {
			// gram.y gives AT LOCAL no location.
			return sqlFuncCall("timezone", []*pg_query.Node{left}, -1), nil
		}
		if err := g.expect("time", "zone"); err != nil {
			return nil, err
		}
		zone, err := g.exprPrec(precAt+1, b)
		if err != nil {
			return nil, err
		}
		return sqlFuncCall("timezone", []*pg_query.Node{zone, left}, loc(t)), nil
	case precCollate:
		g.next()
		name, err := g.anyName()
		if err != nil {
			return nil, err
		}
		return &pg_query.Node{Node: &pg_query.Node_CollateClause{CollateClause: &pg_query.CollateClause{
			Arg: left, Collname: strNodes(name), Location: loc(t),
		}}}, nil
	case precTypecast:
		g.next()
		tn, err := g.typeName()
		if err != nil {
			return nil, err
		}
		return makeTypeCast(left, tn, loc(t)), nil
	}
	// The operators proper: MathOp, generic operators and OPERATOR().
	var name []*pg_query.Node
	if t.kind == tSelf {
		g.next()
		name = []*pg_query.Node{pg_query.MakeStrNode(t.str)}
	} else {
		var err error
		if name, err = g.qualOp(); err != nil {
			return nil, err
		}
	}
	if !b && g.isSubType() {
		return g.subqueryOp(left, name, t)
	}
	right, err := g.exprPrec(prec+1, b)
	if err != nil {
		return nil, err
	}
	if prec == precCmp {
		if err := g.nonAssoc(precCmp, b); err != nil {
			return nil, err
		}
	}
	return makeAExpr(pg_query.A_Expr_Kind_AEXPR_OP, name, left, right, loc(t)), nil
}

// nonAssoc fails if an operator of the %nonassoc level prec follows an
// operand that ended a rule of that level, as gram.y does for a < b < c.
func (g *gram) nonAssoc(prec int, b bool) error {
	if g.binaryPrec(b, false) == prec {
		return g.syntaxError()
	}
	return nil
}

// isSubType reports whether ANY, SOME or ALL follows: the right side of op
// ANY (array) or op ALL (subquery). They are reserved words that start no
// operand, so after an operator they decide for sub_type by themselves.
func (g *gram) isSubType() bool {
	return g.is("any") || g.is("some") || g.is("all")
}

// subqueryOp parses "ANY|SOME|ALL (subquery | a_expr)" after left and the
// operator name, which was at token op.
func (g *gram) subqueryOp(left *pg_query.Node, name []*pg_query.Node, op token) (*pg_query.Node, error) {
	all := g.next().str == "all"
	r, err := g.parenOrSelect(false)
	if err != nil {
		return nil, err
	}
	if r.sel != nil {
		kind := pg_query.SubLinkType_ANY_SUBLINK
		if all {
			kind = pg_query.SubLinkType_ALL_SUBLINK
		}
		return makeSubLink(kind, left, name, r.sel, loc(op)), nil
	}
	kind := pg_query.A_Expr_Kind_AEXPR_OP_ANY
	if all {
		kind = pg_query.A_Expr_Kind_AEXPR_OP_ALL
	}
	return makeAExpr(kind, name, left, r.expr, loc(op)), nil
}

// qualOp parses qual_Op: a generic operator or OPERATOR(schema.op); MathOp
// is accepted too, as qual_all_Op and subquery_Op do.
func (g *gram) qualOp() ([]*pg_query.Node, error) {
	t := g.peek()
	if t.kind == tOp || t.kind == tSelf && mathOps[t.str] != 0 {
		g.next()
		return []*pg_query.Node{pg_query.MakeStrNode(t.str)}, nil
	}
	if !g.is("operator") {
		return nil, g.syntaxError()
	}
	g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	// any_operator: (ColId '.')* all_Op
	var names []string
	for isColID(g.peek()) {
		names = append(names, g.next().str)
		if err := g.expectSelf("."); err != nil {
			return nil, err
		}
	}
	op := g.peek()
	if op.kind != tOp && (op.kind != tSelf || mathOps[op.str] == 0) {
		return nil, g.syntaxError()
	}
	g.next()
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	return strNodes(append(names, op.str)), nil
}

// isExpr parses the IS forms and ISNULL/NOTNULL after left.
func (g *gram) isExpr(left *pg_query.Node, start token, b bool) (*pg_query.Node, error) {
	t := g.next()
	switch t.str {
	case "isnull":
		return makeNullTest(left, pg_query.NullTestType_IS_NULL, loc(t)), nil
	case "notnull":
		return makeNullTest(left, pg_query.NullTestType_IS_NOT_NULL, loc(t)), nil
	}
	not := g.accept("not")
	if b && !g.is("distinct") && !g.is("document") {
		return nil, g.syntaxError() // an IS form of a_expr inside a b_expr operand
	}
	switch {
	case g.accept("null"):
		kind := pg_query.NullTestType_IS_NULL
		if not {
			kind = pg_query.NullTestType_IS_NOT_NULL
		}
		return makeNullTest(left, kind, loc(t)), nil
	case g.is("true") || g.is("false") || g.is("unknown"):
		kinds := map[string][2]pg_query.BoolTestType{
			"true":    {pg_query.BoolTestType_IS_TRUE, pg_query.BoolTestType_IS_NOT_TRUE},
			"false":   {pg_query.BoolTestType_IS_FALSE, pg_query.BoolTestType_IS_NOT_FALSE},
			"unknown": {pg_query.BoolTestType_IS_UNKNOWN, pg_query.BoolTestType_IS_NOT_UNKNOWN},
		}[g.next().str]
		kind := kinds[0]
		if not {
			kind = kinds[1]
		}
		return &pg_query.Node{Node: &pg_query.Node_BooleanTest{BooleanTest: &pg_query.BooleanTest{
			Arg: left, Booltesttype: kind, Location: loc(t),
		}}}, nil
	case g.accept("distinct"):
		if err := g.expect("from"); err != nil {
			return nil, err
		}
		right, err := g.exprPrec(precIs+1, b)
		if err != nil {
			return nil, err
		}
		if err := g.nonAssoc(precIs, b); err != nil {
			return nil, err
		}
		kind := pg_query.A_Expr_Kind_AEXPR_DISTINCT
		if not {
			kind = pg_query.A_Expr_Kind_AEXPR_NOT_DISTINCT
		}
		return makeSimpleAExpr(kind, "=", left, right, loc(t)), nil
	case g.accept("document"):
		n := &pg_query.Node{Node: &pg_query.Node_XmlExpr{XmlExpr: &pg_query.XmlExpr{
			Op: pg_query.XmlExprOp_IS_DOCUMENT, Args: []*pg_query.Node{left},
			Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t),
		}}}
		if not {
			return makeNotExpr(n, loc(t)), nil
		}
		return n, nil
	case g.is("json"):
		return g.isJSON(left, start, not)
	}
	// IS [NOT] [form] NORMALIZED
	args := []*pg_query.Node{left}
	if f := g.peek(); isWord(f, "nfc") || isWord(f, "nfd") || isWord(f, "nfkc") || isWord(f, "nfkd") {
		g.next()
		args = append(args, pg_query.MakeAConstStrNode(upperASCII(f.str), loc(f)))
	}
	if err := g.expect("normalized"); err != nil {
		return nil, err
	}
	n := sqlFuncCall("is_normalized", args, loc(t))
	if not {
		return makeNotExpr(n, loc(t)), nil
	}
	return n, nil
}

// isJSON parses the rest of IS [NOT] JSON [VALUE | ARRAY | OBJECT |
// SCALAR] [WITH | WITHOUT UNIQUE [KEYS]]; gram.y locates it at its operand.
func (g *gram) isJSON(left *pg_query.Node, start token, not bool) (*pg_query.Node, error) {
	g.next()
	p := &pg_query.JsonIsPredicate{
		Expr: left, ItemType: pg_query.JsonValueType_JS_TYPE_ANY, Location: loc(start),
		Format: &pg_query.JsonFormat{
			FormatType: pg_query.JsonFormatType_JS_FORMAT_DEFAULT, Encoding: pg_query.JsonEncoding_JS_ENC_DEFAULT, Location: -1,
		},
	}
	switch {
	case g.accept("value"):
	case g.accept("array"):
		p.ItemType = pg_query.JsonValueType_JS_TYPE_ARRAY
	case g.accept("object"):
		p.ItemType = pg_query.JsonValueType_JS_TYPE_OBJECT
	case g.accept("scalar"):
		p.ItemType = pg_query.JsonValueType_JS_TYPE_SCALAR
	}
	// Bison shifts WITH and WITHOUT after IS JSON as the start of the
	// uniqueness clause, even before CHECK OPTION in a view.
	if g.is("with") || g.is("without") {
		var err error
		if p.UniqueKeys, err = g.jsonUniqueOpt(); err != nil {
			return nil, err
		}
	}
	n := &pg_query.Node{Node: &pg_query.Node_JsonIsPredicate{JsonIsPredicate: p}}
	if not {
		return makeNotExpr(n, loc(start)), nil
	}
	return n, nil
}

func makeNullTest(arg *pg_query.Node, kind pg_query.NullTestType, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_NullTest{NullTest: &pg_query.NullTest{
		Arg: arg, Nulltesttype: kind, Location: location,
	}}}
}

// likeExpr parses [NOT] BETWEEN, IN, LIKE, ILIKE and SIMILAR TO after left.
func (g *gram) likeExpr(left *pg_query.Node) (*pg_query.Node, error) {
	t := g.peek() // the location is that of NOT when there is one
	not := g.accept("not")
	switch op := g.next(); op.str {
	case "between":
		return g.betweenExpr(left, not, t)
	case "in":
		r, err := g.parenOrSelect(true)
		if err != nil {
			return nil, err
		}
		if r.sel != nil {
			n := makeSubLink(pg_query.SubLinkType_ANY_SUBLINK, left, nil, r.sel, loc(t))
			if not {
				return makeNotExpr(n, loc(t)), nil
			}
			return n, nil
		}
		list := r.row
		if list == nil {
			list = []*pg_query.Node{r.expr}
		}
		name := "="
		if not {
			name = "<>"
		}
		return makeSimpleAExpr(pg_query.A_Expr_Kind_AEXPR_IN, name, left, pg_query.MakeListNode(list), loc(t)), nil
	case "like", "ilike":
		name, kind := "~~", pg_query.A_Expr_Kind_AEXPR_LIKE
		if op.str == "ilike" {
			name, kind = "~~*", pg_query.A_Expr_Kind_AEXPR_ILIKE
		}
		if not {
			name = "!" + name
		}
		if g.isSubType() {
			return g.subqueryOp(left, []*pg_query.Node{pg_query.MakeStrNode(name)}, t)
		}
		pat, err := g.exprPrec(precEscape, false)
		if err != nil {
			return nil, err
		}
		if g.accept("escape") {
			esc, err := g.exprPrec(precEscape, false)
			if err != nil {
				return nil, err
			}
			pat = funcCallNode(makeFuncCall(systemFuncName("like_escape"), []*pg_query.Node{pat, esc},
				pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t)))
		}
		if err := g.nonAssoc(precLike, false); err != nil {
			return nil, err
		}
		return makeSimpleAExpr(kind, name, left, pat, loc(t)), nil
	}
	// SIMILAR TO
	if err := g.expect("to"); err != nil {
		return nil, err
	}
	pat, err := g.exprPrec(precEscape, false)
	if err != nil {
		return nil, err
	}
	args := []*pg_query.Node{pat}
	if g.accept("escape") {
		esc, err := g.exprPrec(precEscape, false)
		if err != nil {
			return nil, err
		}
		args = append(args, esc)
	}
	if err := g.nonAssoc(precLike, false); err != nil {
		return nil, err
	}
	name := "~"
	if not {
		name = "!~"
	}
	fc := funcCallNode(makeFuncCall(systemFuncName("similar_to_escape"), args, pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(t)))
	return makeSimpleAExpr(pg_query.A_Expr_Kind_AEXPR_SIMILAR, name, left, fc, loc(t)), nil
}

// betweenExpr parses the rest of [NOT] BETWEEN [SYMMETRIC] b_expr AND a_expr.
func (g *gram) betweenExpr(left *pg_query.Node, not bool, t token) (*pg_query.Node, error) {
	sym := false
	if g.accept("symmetric") {
		sym = true
	} else {
		g.accept("asymmetric")
	}
	lo, err := g.bExpr()
	if err != nil {
		return nil, err
	}
	if err := g.expect("and"); err != nil {
		return nil, err
	}
	hi, err := g.exprPrec(precLike+1, false)
	if err != nil {
		return nil, err
	}
	if err := g.nonAssoc(precLike, false); err != nil {
		return nil, err
	}
	kind, name := pg_query.A_Expr_Kind_AEXPR_BETWEEN, "BETWEEN"
	switch {
	case not && sym:
		kind, name = pg_query.A_Expr_Kind_AEXPR_NOT_BETWEEN_SYM, "NOT BETWEEN SYMMETRIC"
	case not:
		kind, name = pg_query.A_Expr_Kind_AEXPR_NOT_BETWEEN, "NOT BETWEEN"
	case sym:
		kind, name = pg_query.A_Expr_Kind_AEXPR_BETWEEN_SYM, "BETWEEN SYMMETRIC"
	}
	return makeSimpleAExpr(kind, name, left, pg_query.MakeListNode([]*pg_query.Node{lo, hi}), loc(t)), nil
}

// upperASCII upper-cases a keyword such as nfc.
func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}
