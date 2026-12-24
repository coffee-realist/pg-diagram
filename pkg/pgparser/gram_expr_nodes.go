package pgparser

import (
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// Constructors of expression nodes, named after the C helpers of gram.y
// and makefuncs.c they stand for, so the rules read like gram.y.

func makeAExpr(kind pgast.A_Expr_Kind, name []*pgast.Node, l, r *pgast.Node, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_AExpr{AExpr: &pgast.A_Expr{
		Kind: kind, Name: name, Lexpr: l, Rexpr: r, Location: location,
	}}}
}

// makeSimpleAExpr is makeSimpleA_Expr: an A_Expr with a one-part name.
func makeSimpleAExpr(kind pgast.A_Expr_Kind, name string, l, r *pgast.Node, location int32) *pgast.Node {
	return makeAExpr(kind, []*pgast.Node{pgast.MakeStrNode(name)}, l, r, location)
}

func makeBoolExpr(op pgast.BoolExprType, args []*pgast.Node, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_BoolExpr{BoolExpr: &pgast.BoolExpr{
		Boolop: op, Args: args, Location: location,
	}}}
}

// makeAndOrExpr is makeAndExpr/makeOrExpr: a left operand that is already
// the same kind of BoolExpr takes the right operand as one more argument,
// so a chain of ANDs becomes one flat list.
func makeAndOrExpr(op pgast.BoolExprType, l, r *pgast.Node, location int32) *pgast.Node {
	if b := l.GetBoolExpr(); b != nil && b.GetBoolop() == op {
		b.Args = append(b.Args, r)
		return l
	}
	return makeBoolExpr(op, []*pgast.Node{l, r}, location)
}

func makeNotExpr(arg *pgast.Node, location int32) *pgast.Node {
	return makeBoolExpr(pgast.BoolExprType_NOT_EXPR, []*pgast.Node{arg}, location)
}

func makeTypeCast(arg *pgast.Node, tn *pgast.TypeName, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_TypeCast{TypeCast: &pgast.TypeCast{
		Arg: arg, TypeName: tn, Location: location,
	}}}
}

// makeStringConstCast is a string constant cast to a type, as typed
// literals such as date '2020-01-01' parse; the cast has no location.
func makeStringConstCast(s string, location int32, tn *pgast.TypeName) *pgast.Node {
	return makeTypeCast(pgast.MakeAConstStrNode(s, location), tn, -1)
}

// isLiteralTok reports whether t can follow the type name of a typed
// literal: a string, or in libpg_query's grammar also a parameter ($1).
func isLiteralTok(t token) bool { return t.kind == tString || t.kind == tParam }

// typedLiteral is makeStringConstCast, or makeParamRefCast for a
// parameter token.
func typedLiteral(t token, tn *pgast.TypeName) *pgast.Node {
	if t.kind == tParam {
		p := &pgast.Node{Node: &pgast.Node_ParamRef{ParamRef: &pgast.ParamRef{Number: int32(t.ival), Location: loc(t)}}} //nolint:gosec // the lexer limits $n to int32
		return makeTypeCast(p, tn, -1)
	}
	return makeStringConstCast(t.str, loc(t), tn)
}

// systemFuncName is SystemFuncName: a function of pg_catalog.
func systemFuncName(name string) []*pgast.Node {
	return strNodes([]string{"pg_catalog", name})
}

func makeFuncCall(name []*pgast.Node, args []*pgast.Node, format pgast.CoercionForm, location int32) *pgast.FuncCall {
	return &pgast.FuncCall{Funcname: name, Args: args, Funcformat: format, Location: location}
}

func funcCallNode(fc *pgast.FuncCall) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_FuncCall{FuncCall: fc}}
}

// sqlFuncCall is a call of a pg_catalog function written in SQL-standard
// syntax, such as EXTRACT(... FROM ...) or x AT TIME ZONE z.
func sqlFuncCall(name string, args []*pgast.Node, location int32) *pgast.Node {
	return funcCallNode(makeFuncCall(systemFuncName(name), args, pgast.CoercionForm_COERCE_SQL_SYNTAX, location))
}

func makeAConst(val any, location int32) *pgast.Node {
	c := &pgast.A_Const{Location: location}
	switch v := val.(type) {
	case int64:
		c.Val = &pgast.A_Const_Ival{Ival: &pgast.Integer{Ival: int32(v)}} //nolint:gosec // the lexer makes tInt only of values that fit int32
	case bool:
		c.Val = &pgast.A_Const_Boolval{Boolval: &pgast.Boolean{Boolval: v}}
	case nil:
		c.Isnull = true
	}
	return &pgast.Node{Node: &pgast.Node_AConst{AConst: c}}
}

func makeFloatConst(s string, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_AConst{AConst: &pgast.A_Const{
		Val: &pgast.A_Const_Fval{Fval: &pgast.Float{Fval: s}}, Location: location,
	}}}
}

func makeBitStringConst(s string, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_AConst{AConst: &pgast.A_Const{
		Val: &pgast.A_Const_Bsval{Bsval: &pgast.BitString{Bsval: s}}, Location: location,
	}}}
}

// doNegate folds a unary minus into a numeric constant, as gram.y does, so
// that -1 is a constant rather than an operator applied to 1. The constant
// takes the location of the minus sign.
func doNegate(n *pgast.Node, location int32) *pgast.Node {
	if c := n.GetAConst(); c != nil {
		c.Location = location
		switch v := c.GetVal().(type) {
		case *pgast.A_Const_Ival:
			v.Ival.Ival = -v.Ival.GetIval()
			return n
		case *pgast.A_Const_Fval:
			if s, ok := strings.CutPrefix(v.Fval.GetFval(), "-"); ok {
				v.Fval.Fval = s
			} else {
				v.Fval.Fval = "-" + v.Fval.GetFval()
			}
			return n
		}
	}
	return makeSimpleAExpr(pgast.A_Expr_Kind_AEXPR_OP, "-", nil, n, location)
}

func makeSubLink(kind pgast.SubLinkType, test *pgast.Node, op []*pgast.Node, sel *pgast.SelectStmt, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_SubLink{SubLink: &pgast.SubLink{
		SubLinkType: kind, Testexpr: test, OperName: op, Subselect: selectNode(sel), Location: location,
	}}}
}

func selectNode(s *pgast.SelectStmt) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_SelectStmt{SelectStmt: s}}
}

func makeColumnRefNode(fields []*pgast.Node, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_ColumnRef{ColumnRef: &pgast.ColumnRef{Fields: fields, Location: location}}}
}

func makeIndirection(arg *pgast.Node, ind []*pgast.Node) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_AIndirection{AIndirection: &pgast.A_Indirection{Arg: arg, Indirection: ind}}}
}

func makeRowExpr(args []*pgast.Node, format pgast.CoercionForm, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_RowExpr{RowExpr: &pgast.RowExpr{
		Args: args, RowFormat: format, Location: location,
	}}}
}

func makeSQLValueFunction(op pgast.SQLValueFunctionOp, typmod int32, location int32) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_SqlvalueFunction{SqlvalueFunction: &pgast.SQLValueFunction{
		Op: op, Typmod: typmod, Location: location,
	}}}
}

func newSelectStmt() *pgast.SelectStmt {
	return &pgast.SelectStmt{LimitOption: pgast.LimitOption_LIMIT_OPTION_DEFAULT, Op: pgast.SetOperation_SETOP_NONE}
}

// emptyNode is a NULL element of a node list, such as the one-element
// distinctClause of a plain SELECT DISTINCT.
func emptyNode() *pgast.Node { return &pgast.Node{} }
