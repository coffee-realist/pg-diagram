package sqldump

import (
	"strconv"

	pg_query "pgdiagram/internal/pgast"
)

// xmlExpr is deparseXmlExpr for the forms the parser makes.
func (d *deparser) xmlExpr(x *pg_query.XmlExpr) {
	switch x.GetOp() {
	case pg_query.XmlExprOp_IS_XMLCONCAT:
		d.write("xmlconcat(")
		d.exprList(x.GetArgs())
		d.writeByte(')')
	case pg_query.XmlExprOp_IS_DOCUMENT:
		if len(x.GetArgs()) != 1 {
			d.fail()
			return
		}
		d.expr(x.GetArgs()[0], ctxNone)
		d.write(" IS DOCUMENT")
	default:
		d.fail()
	}
}

// catalogFunc returns the name of a pg_catalog function written with SQL
// syntax (COERCE_SQL_SYNTAX), or "".
func catalogFunc(fc *pg_query.FuncCall) string {
	names := fc.GetFuncname()
	if fc.GetFuncformat() != pg_query.CoercionForm_COERCE_SQL_SYNTAX || len(names) != 2 ||
		names[0].GetString_().GetSval() != "pg_catalog" {
		return ""
	}
	return names[1].GetString_().GetSval()
}

// funcCall is deparseFuncCall: the SQL-standard forms first, then the
// ordinary call with its aggregate and window clauses.
func (d *deparser) funcCall(fc *pg_query.FuncCall, ctx deparseCtx) {
	args := fc.GetArgs()
	names := fc.GetFuncname()
	if len(names) == 2 && names[0].GetString_().GetSval() == "pg_catalog" &&
		names[1].GetString_().GetSval() == "overlay" && len(args) == 4 {
		d.write("OVERLAY(")
		d.expr(args[0], ctxAExpr)
		d.write(" PLACING ")
		d.expr(args[1], ctxAExpr)
		d.write(" FROM ")
		d.expr(args[2], ctxAExpr)
		d.write(" FOR ")
		d.expr(args[3], ctxAExpr)
		d.writeByte(')')
		return
	}
	if d.sqlSyntaxCall(fc, ctx) {
		return
	}
	d.anyName(names)
	d.writeByte('(')
	if fc.GetAggDistinct() {
		d.write("DISTINCT ")
	}
	if fc.GetAggStar() {
		d.writeByte('*')
	} else {
		for i, a := range args {
			if fc.GetFuncVariadic() && i == len(args)-1 {
				d.write("VARIADIC ")
			}
			if na := a.GetNamedArgExpr(); na != nil {
				d.write(na.GetName())
				d.write(" := ")
				d.expr(na.GetArg(), ctxAExpr)
			} else {
				d.expr(a, ctxAExpr)
			}
			if i < len(args)-1 {
				d.write(", ")
			}
		}
	}
	d.writeByte(' ')
	if len(fc.GetAggOrder()) > 0 && !fc.GetAggWithinGroup() {
		d.sortClause(fc.GetAggOrder())
	}
	d.removeTrailingSpace()
	d.write(") ")
	if len(fc.GetAggOrder()) > 0 && fc.GetAggWithinGroup() {
		d.write("WITHIN GROUP (")
		d.sortClause(fc.GetAggOrder())
		d.removeTrailingSpace()
		d.write(") ")
	}
	if fc.GetAggFilter() != nil {
		d.write("FILTER (WHERE ")
		d.expr(fc.GetAggFilter(), ctxAExpr)
		d.write(") ")
	}
	if w := fc.GetOver(); w != nil {
		d.write("OVER ")
		if w.GetName() != "" {
			d.write(w.GetName())
		} else {
			d.windowDef(w)
		}
	}
	d.removeTrailingSpace()
}

// sqlSyntaxCall prints the pg_catalog functions that have SQL-standard
// syntax; it reports false for other calls.
func (d *deparser) sqlSyntaxCall(fc *pg_query.FuncCall, ctx deparseCtx) bool {
	args := fc.GetArgs()
	arg := func(i int) {
		d.expr(args[i], ctxAExpr)
	}
	switch name := catalogFunc(fc); {
	case name == "substring" && (len(args) == 2 || len(args) == 3):
		d.write("SUBSTRING(")
		arg(0)
		d.write(" FROM ")
		arg(1)
		if len(args) == 3 {
			d.write(" FOR ")
			arg(2)
		}
		d.writeByte(')')
	case name == "position" && len(args) == 2:
		d.write("POSITION(")
		d.bExpr(args[1])
		d.write(" IN ")
		d.bExpr(args[0])
		d.writeByte(')')
	case name == "overlay" && len(args) == 3:
		d.write("overlay(")
		arg(0)
		d.write(" placing ")
		arg(1)
		d.write(" from ")
		arg(2)
		d.writeByte(')')
	case name == "pg_collation_for" && len(args) == 1:
		d.write("collation for (")
		arg(0)
		d.writeByte(')')
	case name == "extract" && len(args) == 2:
		d.write("extract (")
		arg(0)
		d.write(" FROM ")
		arg(1)
		d.writeByte(')')
	case name == "overlaps" && len(args) == 4:
		d.writeByte('(')
		arg(0)
		d.write(", ")
		arg(1)
		d.write(") overlaps (")
		arg(2)
		d.write(", ")
		arg(3)
		d.write(") ")
	case (name == "ltrim" || name == "btrim" || name == "rtrim") && (len(args) == 1 || len(args) == 2):
		d.write("TRIM (")
		d.write(map[string]string{"ltrim": "LEADING ", "btrim": "BOTH ", "rtrim": "TRAILING "}[name])
		if len(args) == 2 {
			arg(1)
		}
		d.write(" FROM ")
		arg(0)
		d.writeByte(')')
	case name == "timezone" && (len(args) == 1 || len(args) == 2):
		e := args[len(args)-1]
		if ctx != ctxAExpr {
			d.writeByte('(')
		}
		d.parenExpr(e, ctxAExpr, e.GetAExpr() != nil)
		if len(args) == 1 {
			d.write(" AT LOCAL")
		} else {
			d.write(" AT TIME ZONE ")
			arg(0)
		}
		if ctx != ctxAExpr {
			d.writeByte(')')
		}
	case name == "normalize" && (len(args) == 1 || len(args) == 2):
		d.write("normalize (")
		arg(0)
		if len(args) == 2 {
			d.write(", ")
			d.constValue(args[1])
		}
		d.writeByte(')')
	case name == "is_normalized" && (len(args) == 1 || len(args) == 2):
		arg(0)
		d.write(" IS ")
		if len(args) == 2 {
			d.constValue(args[1])
		}
		d.write(" NORMALIZED ")
	case name == "xmlexists" && len(args) == 2:
		d.write("xmlexists (")
		d.expr(args[0], ctxNone)
		d.write(" PASSING ")
		d.expr(args[1], ctxNone)
		d.writeByte(')')
	case name == "system_user":
		d.write("SYSTEM_USER")
	default:
		return false
	}
	return true
}

// constValue prints the value of a constant as deparseValue does outside
// constant context: a string without quotes.
func (d *deparser) constValue(n *pg_query.Node) {
	c := n.GetAConst()
	if c == nil || c.GetIsnull() {
		d.fail()
		return
	}
	d.value(c, ctxNone)
}

// sortClause is deparseOptSortClause outside a SELECT.
func (d *deparser) sortClause(list []*pg_query.Node) {
	if len(list) == 0 {
		return
	}
	d.write("ORDER BY ")
	for i, n := range list {
		if i > 0 {
			d.write(", ")
		}
		d.sortBy(n.GetSortBy())
	}
	d.writeByte(' ')
}

// sortBy is deparseSortBy.
func (d *deparser) sortBy(s *pg_query.SortBy) {
	if s == nil {
		d.fail()
		return
	}
	d.expr(s.GetNode(), ctxAExpr)
	d.writeByte(' ')
	switch s.GetSortbyDir() {
	case pg_query.SortByDir_SORTBY_ASC:
		d.write("ASC ")
	case pg_query.SortByDir_SORTBY_DESC:
		d.write("DESC ")
	case pg_query.SortByDir_SORTBY_USING:
		d.write("USING ")
		d.qualOp(s.GetUseOp())
	}
	switch s.GetSortbyNulls() {
	case pg_query.SortByNulls_SORTBY_NULLS_FIRST:
		d.write("NULLS FIRST ")
	case pg_query.SortByNulls_SORTBY_NULLS_LAST:
		d.write("NULLS LAST ")
	}
	d.removeTrailingSpace()
}

// windowDef is deparseWindowDef; the caller prints the name.
func (d *deparser) windowDef(w *pg_query.WindowDef) {
	opts := w.GetFrameOptions()
	if w.GetRefname() == "" && len(w.GetPartitionClause()) == 0 && len(w.GetOrderClause()) == 0 && opts&frameNonDefault == 0 {
		d.write("()")
		return
	}
	d.writeByte('(')
	d.increaseNesting()
	if w.GetRefname() != "" {
		d.write(quoteIdent(w.GetRefname()))
		d.writeByte(' ')
	}
	if len(w.GetPartitionClause()) > 0 {
		d.write("PARTITION BY ")
		d.exprList(w.GetPartitionClause())
		d.writeByte(' ')
	}
	d.removeTrailingSpace()
	d.appendPart(true)
	d.sortClause(w.GetOrderClause())
	if opts&frameNonDefault != 0 {
		d.appendPartGroup("")
		d.frame(w)
	}
	d.removeTrailingSpace()
	d.decreaseNesting()
	d.writeByte(')')
}

// frame prints the frame clause of a window definition.
func (d *deparser) frame(w *pg_query.WindowDef) {
	opts := w.GetFrameOptions()
	switch {
	case opts&frameRange != 0:
		d.write("RANGE ")
	case opts&frameRows != 0:
		d.write("ROWS ")
	case opts&frameGroups != 0:
		d.write("GROUPS ")
	}
	if opts&frameBetween != 0 {
		d.write("BETWEEN ")
	}
	switch {
	case opts&frameStartUnboundedPre != 0:
		d.write("UNBOUNDED PRECEDING ")
	case opts&frameStartUnboundedFol != 0:
		d.fail()
	case opts&frameStartCurrentRow != 0:
		d.write("CURRENT ROW ")
	case opts&frameStartOffsetPre != 0:
		d.expr(w.GetStartOffset(), ctxAExpr)
		d.write(" PRECEDING ")
	case opts&frameStartOffsetFol != 0:
		d.expr(w.GetStartOffset(), ctxAExpr)
		d.write(" FOLLOWING ")
	}
	if opts&frameBetween != 0 {
		d.write("AND ")
		switch {
		case opts&(frameStartUnboundedPre<<1) != 0:
			d.fail()
		case opts&(frameStartUnboundedFol<<1) != 0:
			d.write("UNBOUNDED FOLLOWING ")
		case opts&frameEndCurrentRow != 0:
			d.write("CURRENT ROW ")
		case opts&(frameStartOffsetPre<<1) != 0:
			d.expr(w.GetEndOffset(), ctxAExpr)
			d.write(" PRECEDING ")
		case opts&(frameStartOffsetFol<<1) != 0:
			d.expr(w.GetEndOffset(), ctxAExpr)
			d.write(" FOLLOWING ")
		}
	}
	switch {
	case opts&frameExcludeCurrentRow != 0:
		d.write("EXCLUDE CURRENT ROW ")
	case opts&frameExcludeGroup != 0:
		d.write("EXCLUDE GROUP ")
	case opts&frameExcludeTies != 0:
		d.write("EXCLUDE TIES ")
	}
}

// typeCast is deparseTypeCast.
func (d *deparser) typeCast(tc *pg_query.TypeCast, ctx deparseCtx) {
	arg, tn := tc.GetArg(), tc.GetTypeName()
	if arg == nil || tn == nil {
		d.fail()
		return
	}
	if ctx == ctxFuncExpr {
		d.write("CAST(")
		d.expr(arg, ctxAExpr)
		d.write(" AS ")
		d.typeName(tn)
		d.writeByte(')')
		return
	}
	parens := needsParensAsBExpr(arg)
	if c := arg.GetAConst(); c != nil {
		names := tn.GetNames()
		if len(names) == 2 && names[0].GetString_().GetSval() == "pg_catalog" {
			switch typ := names[1].GetString_().GetSval(); {
			case typ == "bpchar" && len(tn.GetTypmods()) == 0:
				d.write("char ")
				d.aConst(c)
				return
			case typ == "bool" && c.GetSval() != nil:
				switch c.GetSval().GetSval() {
				case "t":
					d.write("true")
					return
				case "f":
					d.write("false")
					return
				}
			}
		}
		if c.GetFval() != nil || c.GetIval() != nil && c.GetIval().GetIval() < 0 {
			parens = true
		}
		if len(names) == 1 && names[0].GetString_().GetSval() == "point" && c.GetLocation() > tn.GetLocation() {
			d.write(" point ")
			d.aConst(c)
			return
		}
	}
	d.parenExpr(arg, ctxNone, parens)
	d.write("::")
	d.typeName(tn)
}

// catalogTypeNames are the pg_catalog types the deparser writes with their
// SQL names.
var catalogTypeNames = map[string]string{
	"bpchar": "char", "varchar": "varchar", "numeric": "numeric", "bool": "boolean", "int2": "smallint",
	"int4": "int", "int8": "bigint", "real": "real", "float4": "real", "float8": "double precision",
	"time": "time", "timestamp": "timestamp",
}

// typeName is deparseTypeName.
func (d *deparser) typeName(tn *pg_query.TypeName) {
	if tn.GetSetof() {
		d.write("SETOF ")
	}
	names, mods := tn.GetNames(), tn.GetTypmods()
	skipMods := false
	if len(names) == 2 && names[0].GetString_().GetSval() == "pg_catalog" {
		name := names[1].GetString_().GetSval()
		switch sql, ok := catalogTypeNames[name]; {
		case ok:
			d.write(sql)
		case name == "timetz" || name == "timestamptz":
			d.write(map[string]string{"timetz": "time ", "timestamptz": "timestamp "}[name])
			if len(mods) > 0 {
				d.writeByte('(')
				for i, m := range mods {
					if i > 0 {
						d.write(", ")
					}
					d.write(strconv.Itoa(int(m.GetAConst().GetIval().GetIval())))
				}
				d.write(") ")
			}
			d.write("with time zone")
			skipMods = true
		case name == "interval":
			d.write("interval")
			if len(mods) > 0 {
				d.intervalTypmods(mods)
				skipMods = true
			}
		default:
			d.write("pg_catalog.")
			d.write(name)
		}
	} else {
		d.anyName(names)
	}
	if len(mods) > 0 && !skipMods {
		d.writeByte('(')
		for i, m := range mods {
			if i > 0 {
				d.write(", ")
			}
			switch v := m.GetNode().(type) {
			case *pg_query.Node_AConst:
				d.aConst(v.AConst)
			case *pg_query.Node_ParamRef:
				d.paramRef(v.ParamRef)
			case *pg_query.Node_ColumnRef:
				d.columnRef(v.ColumnRef)
			default:
				d.fail()
			}
		}
		d.writeByte(')')
	}
	for _, b := range tn.GetArrayBounds() {
		d.writeByte('[')
		if i := b.GetInteger(); i != nil && i.GetIval() != -1 {
			d.write(strconv.Itoa(int(i.GetIval())))
		}
		d.writeByte(']')
	}
	if tn.GetPctType() {
		d.write("%type")
	}
}

// intervalTypmods is deparseIntervalTypmods: the fields and precision of
// an interval type.
func (d *deparser) intervalTypmods(mods []*pg_query.Node) {
	const fullRange, fullPrecision = 0x7FFF, 0xFFFF
	c := mods[0].GetAConst()
	if c == nil || c.GetIval() == nil {
		d.fail()
		return
	}
	switch f := c.GetIval().GetIval(); f {
	case fullRange:
	default:
		s, ok := map[int32]string{
			1 << 2: " year", 1 << 1: " month", 1 << 3: " day", 1 << 10: " hour", 1 << 11: " minute", 1 << 12: " second",
			1<<2 | 1<<1: " year to month", 1<<3 | 1<<10: " day to hour", 1<<3 | 1<<10 | 1<<11: " day to minute",
			1<<3 | 1<<10 | 1<<11 | 1<<12: " day to second", 1<<10 | 1<<11: " hour to minute",
			1<<10 | 1<<11 | 1<<12: " hour to second", 1<<11 | 1<<12: " minute to second",
		}[f]
		if !ok {
			d.fail()
		}
		d.write(s)
	}
	if len(mods) == 2 {
		if p := mods[1].GetAConst().GetIval().GetIval(); p != fullPrecision {
			d.write("(" + strconv.Itoa(int(p)) + ")")
		}
	}
}

// selectStmt would print a subquery; the deparser does not support them,
// which only expressions with subqueries need.
func (d *deparser) selectStmt(_ *pg_query.SelectStmt, _ deparseCtx) { d.fail() }
