package pgparser

import (
	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// isSQLFunc reports whether fc is the call of pg_catalog.name that the
// parser makes of SQL-standard syntax (COERCE_SQL_SYNTAX).
func isSQLFunc(fc *pgast.FuncCall, name string) bool {
	return fc.Funcformat == pgast.CoerceSQLSyntax && hasName(fc.Funcname, "pg_catalog", name)
}

// funcCall prints a function call, in SQL-standard syntax where the parser
// made the call of it.
func (p *printer) funcCall(fc *pgast.FuncCall) {
	if p.sqlSyntaxCall(fc) {
		return
	}
	p.name(fc.Funcname)
	p.call()
	switch {
	case fc.AggStar:
		p.word("*")
	default:
		if fc.AggDistinct {
			p.word("DISTINCT")
		}
		for i, a := range fc.Args {
			if i > 0 {
				p.comma()
			}
			if fc.FuncVariadic && i == len(fc.Args)-1 {
				p.word("VARIADIC")
			}
			if na, ok := a.(*pgast.NamedArgExpr); ok && na != nil {
				p.word(na.Name)
				p.word(":=")
				p.expr(na.Arg)
				continue
			}
			p.expr(a)
		}
	}
	if len(fc.AggOrder) > 0 && !fc.AggWithinGroup {
		p.words("ORDER", "BY")
		p.sortList(fc.AggOrder)
	}
	p.close()
	if fc.AggWithinGroup {
		p.words("WITHIN", "GROUP")
		p.open()
		p.words("ORDER", "BY")
		p.sortList(fc.AggOrder)
		p.close()
	}
	if fc.AggFilter != nil {
		p.word("FILTER")
		p.open()
		p.word("WHERE")
		p.expr(fc.AggFilter)
		p.close()
	}
	if fc.Over != nil {
		p.word("OVER")
		if fc.Over.Name != "" {
			p.word(fc.Over.Name) // not quoted by libpg_query, as in WINDOW: OVER x y
		} else {
			p.windowDef(fc.Over)
		}
	}
}

// sqlSyntaxCall prints the calls that libpg_query prints in SQL-standard
// syntax and reports whether fc was one. OVERLAY with four arguments is
// printed so even when written as a call, whatever else the call has.
func (p *printer) sqlSyntaxCall(fc *pgast.FuncCall) bool {
	args := fc.Args
	if hasName(fc.Funcname, "pg_catalog", "overlay") && len(args) == 4 {
		p.word("OVERLAY")
		p.call()
		p.expr(args[0])
		p.word("PLACING")
		p.expr(args[1])
		p.word("FROM")
		p.expr(args[2])
		p.word("FOR")
		p.expr(args[3])
		p.close()
		return true
	}
	if fc.Funcformat != pgast.CoerceSQLSyntax || len(fc.Funcname) != 2 || !hasName(fc.Funcname[:1], "pg_catalog") {
		return false
	}
	s, _ := fc.Funcname[1].(*pgast.String)
	if s == nil {
		return false
	}
	switch name := s.Sval; {
	case name == "extract" && len(args) == 2:
		p.word("extract")
		p.open()
		p.expr(args[0])
		p.word("FROM")
		p.expr(args[1])
		p.close()
	case name == "overlaps" && len(args) == 4:
		p.parens(func() { p.exprList(args[:2]) })
		p.word("overlaps")
		p.parens(func() { p.exprList(args[2:]) })
		p.blank()
	case name == "overlay" && len(args) == 3:
		p.word("overlay")
		p.call()
		p.expr(args[0])
		p.word("placing")
		p.expr(args[1])
		p.word("from")
		p.expr(args[2])
		p.close()
	case name == "position" && len(args) == 2:
		p.word("POSITION")
		p.call()
		p.exprAt(posPosition, args[1])
		p.word("IN")
		p.exprAt(posPosition, args[0])
		p.close()
	case name == "substring" && (len(args) == 2 || len(args) == 3):
		p.word("SUBSTRING")
		p.call()
		p.expr(args[0])
		p.word("FROM")
		p.expr(args[1])
		if len(args) == 3 {
			p.word("FOR")
			p.expr(args[2])
		}
		p.close()
	case (name == "btrim" || name == "ltrim" || name == "rtrim") && len(args) > 0:
		p.word("TRIM")
		p.open()
		switch name {
		case "ltrim":
			p.word("LEADING")
		case "rtrim":
			p.word("TRAILING")
		default:
			p.word("BOTH")
		}
		if len(args) == 2 {
			p.expr(args[1])
		} else {
			p.blank()
		}
		p.word("FROM")
		p.expr(args[0])
		p.close()
	case name == "normalize" && (len(args) == 1 || len(args) == 2):
		p.word("normalize")
		p.open()
		p.expr(args[0])
		if len(args) == 2 {
			p.comma()
			p.normalForm(args[1])
		}
		p.close()
	case name == "is_normalized" && (len(args) == 1 || len(args) == 2):
		p.expr(args[0])
		p.word("IS")
		if len(args) == 2 {
			p.normalForm(args[1])
		} else {
			p.blank()
		}
		p.word("NORMALIZED")
		p.blank()
	case name == "timezone" && len(args) == 2:
		p.exprAt(posCollate, args[1])
		p.words("AT", "TIME", "ZONE")
		p.expr(args[0])
	case name == "timezone" && len(args) == 1:
		p.exprAt(posCollate, args[0])
		p.words("AT", "LOCAL")
	case name == "pg_collation_for" && len(args) == 1:
		p.words("collation", "for")
		p.open()
		p.expr(args[0])
		p.close()
	case name == "system_user" && len(args) == 0:
		p.word("SYSTEM_USER")
	case name == "xmlexists":
		p.xmlExists(fc)
	default:
		return false
	}
	return true
}

// normalForm prints the normal form of NORMALIZE and IS NORMALIZED, which
// the parser keeps as a string constant, as the bare word.
func (p *printer) normalForm(n pgast.Node) {
	c, ok := n.(*pgast.A_Const)
	if !ok || c == nil {
		p.failNode(n)
		return
	}
	s, ok := c.Val.(*pgast.String)
	if !ok {
		p.failNode(n)
		return
	}
	p.word(s.Sval)
}

// sortList prints the items of an ORDER BY, which must be SortBy nodes.
func (p *printer) sortList(list []pgast.Node) {
	for i, n := range list {
		if i > 0 {
			p.comma()
		}
		sb, ok := n.(*pgast.SortBy)
		if !ok || sb == nil {
			p.failNode(n)
			return
		}
		p.sortBy(sb)
	}
}

// sortBy prints one ORDER BY item: expr [ASC | DESC | USING op] [NULLS
// FIRST | LAST].
func (p *printer) sortBy(sb *pgast.SortBy) {
	p.expr(sb.Node)
	switch sb.SortbyDir {
	case pgast.SortByAsc:
		p.word("ASC")
	case pgast.SortByDesc:
		p.word("DESC")
	case pgast.SortByUsing:
		op, ok := p.opName(sb.UseOp)
		if !ok {
			p.failNode(sb)
			return
		}
		p.words("USING", op)
		if sb.SortbyNulls != pgast.SortByNullsDefault {
			p.stick()
		}
	}
	switch sb.SortbyNulls {
	case pgast.SortByNullsFirst:
		p.words("NULLS", "FIRST")
	case pgast.SortByNullsLast:
		p.words("NULLS", "LAST")
	}
}

// The end-of-frame bits of WindowDef.FrameOptions; the start bits are the
// frame* constants of gram_expr_func.go, and each end bit is the start bit
// shifted left by one.
const (
	frameEndUnboundedFol = frameStartUnboundedFol << 1
	frameEndOffsetPre    = frameStartOffsetPre << 1
	frameEndOffsetFol    = frameStartOffsetFol << 1
)

// windowDef prints a window specification in parentheses: [name]
// [PARTITION BY ...] [ORDER BY ...] [frame].
func (p *printer) windowDef(w *pgast.WindowDef) {
	p.open()
	if w.Refname != "" {
		p.ident(w.Refname)
	}
	if len(w.PartitionClause) > 0 {
		p.words("PARTITION", "BY")
		p.exprList(w.PartitionClause)
		p.trim()
	}
	if len(w.OrderClause) > 0 {
		p.words("ORDER", "BY")
		p.sortList(w.OrderClause)
		p.trim()
	}
	p.frame(w)
	p.trim()
	p.close()
}

// frame prints the frame clause of a window, when it is not the default.
func (p *printer) frame(w *pgast.WindowDef) {
	opts := w.FrameOptions
	if opts&frameNonDefault == 0 {
		return
	}
	switch {
	case opts&frameRange != 0:
		p.word("RANGE")
	case opts&frameRows != 0:
		p.word("ROWS")
	case opts&frameGroups != 0:
		p.word("GROUPS")
	default:
		p.failNode(w)
		return
	}
	if opts&frameBetween != 0 {
		p.word("BETWEEN")
	}
	switch {
	case opts&frameStartUnboundedPre != 0:
		p.words("UNBOUNDED", "PRECEDING")
	case opts&frameStartUnboundedFol != 0:
		p.words("UNBOUNDED", "FOLLOWING")
	case opts&frameStartCurrentRow != 0:
		p.words("CURRENT", "ROW")
	case opts&frameStartOffsetPre != 0:
		p.expr(w.StartOffset)
		p.word("PRECEDING")
	case opts&frameStartOffsetFol != 0:
		p.expr(w.StartOffset)
		p.word("FOLLOWING")
	default:
		p.failNode(w)
		return
	}
	if opts&frameBetween != 0 {
		p.word("AND")
		switch {
		case opts&frameEndUnboundedFol != 0:
			p.words("UNBOUNDED", "FOLLOWING")
		case opts&frameEndCurrentRow != 0:
			p.words("CURRENT", "ROW")
		case opts&frameEndOffsetPre != 0:
			p.expr(w.EndOffset)
			p.word("PRECEDING")
		case opts&frameEndOffsetFol != 0:
			p.expr(w.EndOffset)
			p.word("FOLLOWING")
		default:
			p.failNode(w)
			return
		}
	}
	switch {
	case opts&frameExcludeCurrentRow != 0:
		p.words("EXCLUDE", "CURRENT", "ROW")
	case opts&frameExcludeGroup != 0:
		p.words("EXCLUDE", "GROUP")
	case opts&frameExcludeTies != 0:
		p.words("EXCLUDE", "TIES")
	}
}
