package pgparser

import (
	"strings"

	pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// Constructors of expression nodes, named after the C helpers of gram.y
// and makefuncs.c they stand for, so the rules read like gram.y.

func makeAExpr(kind pg_query.A_Expr_Kind, name []*pg_query.Node, l, r *pg_query.Node, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_AExpr{AExpr: &pg_query.A_Expr{
		Kind: kind, Name: name, Lexpr: l, Rexpr: r, Location: location,
	}}}
}

// makeSimpleAExpr is makeSimpleA_Expr: an A_Expr with a one-part name.
func makeSimpleAExpr(kind pg_query.A_Expr_Kind, name string, l, r *pg_query.Node, location int32) *pg_query.Node {
	return makeAExpr(kind, []*pg_query.Node{pg_query.MakeStrNode(name)}, l, r, location)
}

func makeBoolExpr(op pg_query.BoolExprType, args []*pg_query.Node, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_BoolExpr{BoolExpr: &pg_query.BoolExpr{
		Boolop: op, Args: args, Location: location,
	}}}
}

// makeAndOrExpr is makeAndExpr/makeOrExpr: a left operand that is already
// the same kind of BoolExpr takes the right operand as one more argument,
// so a chain of ANDs becomes one flat list.
func makeAndOrExpr(op pg_query.BoolExprType, l, r *pg_query.Node, location int32) *pg_query.Node {
	if b := l.GetBoolExpr(); b != nil && b.GetBoolop() == op {
		b.Args = append(b.Args, r)
		return l
	}
	return makeBoolExpr(op, []*pg_query.Node{l, r}, location)
}

func makeNotExpr(arg *pg_query.Node, location int32) *pg_query.Node {
	return makeBoolExpr(pg_query.BoolExprType_NOT_EXPR, []*pg_query.Node{arg}, location)
}

func makeTypeCast(arg *pg_query.Node, tn *pg_query.TypeName, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_TypeCast{TypeCast: &pg_query.TypeCast{
		Arg: arg, TypeName: tn, Location: location,
	}}}
}

// makeStringConstCast is a string constant cast to a type, as typed
// literals such as date '2020-01-01' parse; the cast has no location.
func makeStringConstCast(s string, location int32, tn *pg_query.TypeName) *pg_query.Node {
	return makeTypeCast(pg_query.MakeAConstStrNode(s, location), tn, -1)
}

// isLiteralTok reports whether t can follow the type name of a typed
// literal: a string, or in libpg_query's grammar also a parameter ($1).
func isLiteralTok(t token) bool { return t.kind == tString || t.kind == tParam }

// typedLiteral is makeStringConstCast, or makeParamRefCast for a
// parameter token.
func typedLiteral(t token, tn *pg_query.TypeName) *pg_query.Node {
	if t.kind == tParam {
		p := &pg_query.Node{Node: &pg_query.Node_ParamRef{ParamRef: &pg_query.ParamRef{Number: int32(t.ival), Location: loc(t)}}} //nolint:gosec // the lexer limits $n to int32
		return makeTypeCast(p, tn, -1)
	}
	return makeStringConstCast(t.str, loc(t), tn)
}

// systemFuncName is SystemFuncName: a function of pg_catalog.
func systemFuncName(name string) []*pg_query.Node {
	return strNodes([]string{"pg_catalog", name})
}

func makeFuncCall(name []*pg_query.Node, args []*pg_query.Node, format pg_query.CoercionForm, location int32) *pg_query.FuncCall {
	return &pg_query.FuncCall{Funcname: name, Args: args, Funcformat: format, Location: location}
}

func funcCallNode(fc *pg_query.FuncCall) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_FuncCall{FuncCall: fc}}
}

// sqlFuncCall is a call of a pg_catalog function written in SQL-standard
// syntax, such as EXTRACT(... FROM ...) or x AT TIME ZONE z.
func sqlFuncCall(name string, args []*pg_query.Node, location int32) *pg_query.Node {
	return funcCallNode(makeFuncCall(systemFuncName(name), args, pg_query.CoercionForm_COERCE_SQL_SYNTAX, location))
}

func makeAConst(val any, location int32) *pg_query.Node {
	c := &pg_query.A_Const{Location: location}
	switch v := val.(type) {
	case int64:
		c.Val = &pg_query.A_Const_Ival{Ival: &pg_query.Integer{Ival: int32(v)}} //nolint:gosec // the lexer makes tInt only of values that fit int32
	case bool:
		c.Val = &pg_query.A_Const_Boolval{Boolval: &pg_query.Boolean{Boolval: v}}
	case nil:
		c.Isnull = true
	}
	return &pg_query.Node{Node: &pg_query.Node_AConst{AConst: c}}
}

func makeFloatConst(s string, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_AConst{AConst: &pg_query.A_Const{
		Val: &pg_query.A_Const_Fval{Fval: &pg_query.Float{Fval: s}}, Location: location,
	}}}
}

func makeBitStringConst(s string, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_AConst{AConst: &pg_query.A_Const{
		Val: &pg_query.A_Const_Bsval{Bsval: &pg_query.BitString{Bsval: s}}, Location: location,
	}}}
}

// doNegate folds a unary minus into a numeric constant, as gram.y does, so
// that -1 is a constant rather than an operator applied to 1. The constant
// takes the location of the minus sign.
func doNegate(n *pg_query.Node, location int32) *pg_query.Node {
	if c := n.GetAConst(); c != nil {
		c.Location = location
		switch v := c.GetVal().(type) {
		case *pg_query.A_Const_Ival:
			v.Ival.Ival = -v.Ival.GetIval()
			return n
		case *pg_query.A_Const_Fval:
			if s, ok := strings.CutPrefix(v.Fval.GetFval(), "-"); ok {
				v.Fval.Fval = s
			} else {
				v.Fval.Fval = "-" + v.Fval.GetFval()
			}
			return n
		}
	}
	return makeSimpleAExpr(pg_query.A_Expr_Kind_AEXPR_OP, "-", nil, n, location)
}

func makeSubLink(kind pg_query.SubLinkType, test *pg_query.Node, op []*pg_query.Node, sel *pg_query.SelectStmt, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_SubLink{SubLink: &pg_query.SubLink{
		SubLinkType: kind, Testexpr: test, OperName: op, Subselect: selectNode(sel), Location: location,
	}}}
}

func selectNode(s *pg_query.SelectStmt) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_SelectStmt{SelectStmt: s}}
}

func makeColumnRefNode(fields []*pg_query.Node, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_ColumnRef{ColumnRef: &pg_query.ColumnRef{Fields: fields, Location: location}}}
}

func makeIndirection(arg *pg_query.Node, ind []*pg_query.Node) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_AIndirection{AIndirection: &pg_query.A_Indirection{Arg: arg, Indirection: ind}}}
}

func makeRowExpr(args []*pg_query.Node, format pg_query.CoercionForm, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_RowExpr{RowExpr: &pg_query.RowExpr{
		Args: args, RowFormat: format, Location: location,
	}}}
}

func makeSQLValueFunction(op pg_query.SQLValueFunctionOp, typmod int32, location int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_SqlvalueFunction{SqlvalueFunction: &pg_query.SQLValueFunction{
		Op: op, Typmod: typmod, Location: location,
	}}}
}

func newSelectStmt() *pg_query.SelectStmt {
	return &pg_query.SelectStmt{LimitOption: pg_query.LimitOption_LIMIT_OPTION_DEFAULT, Op: pg_query.SetOperation_SETOP_NONE}
}

// emptyNode is a NULL element of a node list, such as the one-element
// distinctClause of a plain SELECT DISTINCT.
func emptyNode() *pg_query.Node { return &pg_query.Node{} }
