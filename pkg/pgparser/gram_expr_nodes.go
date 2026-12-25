package pgparser

import (
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// Constructors of expression nodes, named after the C helpers of gram.y
// and makefuncs.c they stand for, so the rules read like gram.y.

// as returns n as the node type T, or nil when n is nil or another kind
// of node.
func as[T pgast.Node](n pgast.Node) T {
	t, _ := n.(T)
	return t
}

// makeString is makeString of value.c: a name, a part of a qualified name
// or a keyword used as an option value.
func makeString(s string) *pgast.String { return &pgast.String{Sval: s} }

// makeInteger is makeInteger of value.c, as in an array bound or an option
// value. Integer holds 32 bits, as in PostgreSQL; the callers pass integer
// tokens, which the lexer makes only of values that fit.
func makeInteger(i int64) *pgast.Integer {
	return &pgast.Integer{Ival: int32(i)} //nolint:gosec // see above
}

// makeStringConst is the string literal s.
func makeStringConst(s string, location int32) *pgast.A_Const {
	return &pgast.A_Const{Val: makeString(s), Location: location}
}

// makeIntConst is the integer literal i, which fits in 32 bits as for
// makeInteger.
func makeIntConst(i int64, location int32) *pgast.A_Const {
	return &pgast.A_Const{Val: makeInteger(i), Location: location}
}

func makeAExpr(kind pgast.A_Expr_Kind, name []pgast.Node, l, r pgast.Node, location int32) pgast.Node {
	return &pgast.A_Expr{
		Kind: kind, Name: name, Lexpr: l, Rexpr: r, Location: location,
	}
}

// makeSimpleAExpr is makeSimpleA_Expr: an A_Expr with a one-part name.
func makeSimpleAExpr(kind pgast.A_Expr_Kind, name string, l, r pgast.Node, location int32) pgast.Node {
	return makeAExpr(kind, []pgast.Node{makeString(name)}, l, r, location)
}

func makeBoolExpr(op pgast.BoolExprType, args []pgast.Node, location int32) pgast.Node {
	return &pgast.BoolExpr{
		Boolop: op, Args: args, Location: location,
	}
}

// makeAndOrExpr is makeAndExpr/makeOrExpr: a left operand that is already
// the same kind of BoolExpr takes the right operand as one more argument,
// so a chain of ANDs becomes one flat list.
func makeAndOrExpr(op pgast.BoolExprType, l, r pgast.Node, location int32) pgast.Node {
	if b := as[*pgast.BoolExpr](l); b != nil && b.GetBoolop() == op {
		b.Args = append(b.Args, r)
		return l
	}
	return makeBoolExpr(op, []pgast.Node{l, r}, location)
}

func makeNotExpr(arg pgast.Node, location int32) pgast.Node {
	return makeBoolExpr(pgast.NotExpr, []pgast.Node{arg}, location)
}

func makeTypeCast(arg pgast.Node, tn *pgast.TypeName, location int32) pgast.Node {
	return &pgast.TypeCast{
		Arg: arg, TypeName: tn, Location: location,
	}
}

// makeStringConstCast is a string constant cast to a type, as typed
// literals such as date '2020-01-01' parse; the cast has no location.
func makeStringConstCast(s string, location int32, tn *pgast.TypeName) pgast.Node {
	return makeTypeCast(makeStringConst(s, location), tn, -1)
}

// isLiteralTok reports whether t can follow the type name of a typed
// literal: a string, or in libpg_query's grammar also a parameter ($1).
func isLiteralTok(t token) bool { return t.kind == tString || t.kind == tParam }

// typedLiteral is makeStringConstCast, or makeParamRefCast for a
// parameter token.
func typedLiteral(t token, tn *pgast.TypeName) pgast.Node {
	if t.kind == tParam {
		p := &pgast.ParamRef{Number: int32(t.ival), Location: loc(t)} //nolint:gosec // the lexer limits $n to int32
		return makeTypeCast(p, tn, -1)
	}
	return makeStringConstCast(t.str, loc(t), tn)
}

// systemFuncName is SystemFuncName: a function of pg_catalog.
func systemFuncName(name string) []pgast.Node {
	return strNodes([]string{"pg_catalog", name})
}

func makeFuncCall(name []pgast.Node, args []pgast.Node, format pgast.CoercionForm, location int32) *pgast.FuncCall {
	return &pgast.FuncCall{Funcname: name, Args: args, Funcformat: format, Location: location}
}

// sqlFuncCall is a call of a pg_catalog function written in SQL-standard
// syntax, such as EXTRACT(... FROM ...) or x AT TIME ZONE z.
func sqlFuncCall(name string, args []pgast.Node, location int32) pgast.Node {
	return makeFuncCall(systemFuncName(name), args, pgast.CoerceSQLSyntax, location)
}

func makeAConst(val any, location int32) pgast.Node {
	c := &pgast.A_Const{Location: location}
	switch v := val.(type) {
	case int64:
		c.Val = &pgast.Integer{Ival: int32(v)} //nolint:gosec // the lexer makes tInt only of values that fit int32
	case bool:
		c.Val = &pgast.Boolean{Boolval: v}
	case nil:
		c.Isnull = true
	}
	return c
}

func makeFloatConst(s string, location int32) pgast.Node {
	return &pgast.A_Const{
		Val: &pgast.Float{Fval: s}, Location: location,
	}
}

func makeBitStringConst(s string, location int32) pgast.Node {
	return &pgast.A_Const{
		Val: &pgast.BitString{Bsval: s}, Location: location,
	}
}

// doNegate folds a unary minus into a numeric constant, as gram.y does, so
// that -1 is a constant rather than an operator applied to 1. The constant
// takes the location of the minus sign.
func doNegate(n pgast.Node, location int32) pgast.Node {
	if c := as[*pgast.A_Const](n); c != nil {
		c.Location = location
		switch v := c.GetVal().(type) {
		case *pgast.Integer:
			v.Ival = -v.GetIval()
			return n
		case *pgast.Float:
			if s, ok := strings.CutPrefix(v.GetFval(), "-"); ok {
				v.Fval = s
			} else {
				v.Fval = "-" + v.GetFval()
			}
			return n
		}
	}
	return makeSimpleAExpr(pgast.AExprOp, "-", nil, n, location)
}

func makeSubLink(kind pgast.SubLinkType, test pgast.Node, op []pgast.Node, sel *pgast.SelectStmt, location int32) pgast.Node {
	return &pgast.SubLink{
		SubLinkType: kind, Testexpr: test, OperName: op, Subselect: sel, Location: location,
	}
}

func makeColumnRefNode(fields []pgast.Node, location int32) pgast.Node {
	return &pgast.ColumnRef{Fields: fields, Location: location}
}

func makeIndirection(arg pgast.Node, ind []pgast.Node) pgast.Node {
	return &pgast.A_Indirection{Arg: arg, Indirection: ind}
}

func makeRowExpr(args []pgast.Node, format pgast.CoercionForm, location int32) pgast.Node {
	return &pgast.RowExpr{
		Args: args, RowFormat: format, Location: location,
	}
}

func makeSQLValueFunction(op pgast.SQLValueFunctionOp, typmod int32, location int32) pgast.Node {
	return &pgast.SQLValueFunction{
		Op: op, Typmod: typmod, Location: location,
	}
}

func newSelectStmt() *pgast.SelectStmt {
	return &pgast.SelectStmt{LimitOption: pgast.LimitOptionDefault, Op: pgast.SetOpNone}
}
