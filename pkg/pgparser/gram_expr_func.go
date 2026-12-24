package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// funcExpr parses func_expr after the function name: the arguments, then
// WITHIN GROUP, FILTER and OVER; or, when a string follows the arguments,
// a typed literal of a type with modifiers such as mytype(3) 'x'.
func (g *gram) funcExpr(names []string, first token) (*pg_query.Node, error) {
	fc, err := g.funcApplication(names, first)
	if err != nil {
		return nil, err
	}
	// func_name '(' func_arg_list ')' Sconst needs arguments: "now() 'x'"
	// is a syntax error at the string, which the caller reports.
	if s := g.peek(); isLiteralTok(s) && len(fc.GetArgs()) > 0 {
		if len(fc.GetAggOrder()) > 0 {
			return nil, g.errorAt(s, "type modifier cannot have ORDER BY")
		}
		for _, a := range fc.GetArgs() {
			if a.GetNamedArgExpr() != nil {
				return nil, g.errorAt(s, "type modifier cannot have parameter name")
			}
		}
		if fc.GetAggStar() || fc.GetAggDistinct() || fc.GetFuncVariadic() {
			return nil, g.syntaxError()
		}
		g.next()
		tn := &pg_query.TypeName{Names: strNodes(names), Typmods: fc.GetArgs(), Typemod: -1, Location: loc(first)}
		return typedLiteral(s, tn), nil
	}
	// After the arguments bison shifts WITHIN and FILTER as the start of
	// their clauses rather than as a column label, so they fail after it.
	if g.is("within") {
		w := g.next()
		if err := g.expect("group"); err != nil {
			return nil, err
		}
		if err := g.expectSelf("("); err != nil {
			return nil, err
		}
		order, err := g.sortClause()
		if err != nil {
			return nil, err
		}
		if err := g.expectSelf(")"); err != nil {
			return nil, err
		}
		switch {
		case len(fc.GetAggOrder()) > 0:
			return nil, g.errorAt(w, "cannot use multiple ORDER BY clauses with WITHIN GROUP")
		case fc.GetAggDistinct():
			return nil, g.errorAt(w, "cannot use DISTINCT with WITHIN GROUP")
		case fc.GetFuncVariadic():
			return nil, g.errorAt(w, "cannot use VARIADIC with WITHIN GROUP")
		}
		fc.AggOrder, fc.AggWithinGroup = order, true
	}
	if fc.AggFilter, fc.Over, err = g.filterOver(); err != nil {
		return nil, err
	}
	return funcCallNode(fc), nil
}

// filterOver parses the filter_clause and over_clause after an aggregate:
// [FILTER '(' WHERE a_expr ')'] [OVER window].
func (g *gram) filterOver() (filter *pg_query.Node, over *pg_query.WindowDef, err error) {
	if g.accept("filter") {
		if err := g.expectSelf("("); err != nil {
			return nil, nil, err
		}
		if err := g.expect("where"); err != nil {
			return nil, nil, err
		}
		if filter, err = g.aExpr(); err != nil {
			return nil, nil, err
		}
		if err := g.expectSelf(")"); err != nil {
			return nil, nil, err
		}
	}
	if g.accept("over") {
		if g.isSelf("(") {
			if over, err = g.windowSpec(); err != nil {
				return nil, nil, err
			}
		} else {
			name := g.peek()
			if _, err := g.colID(); err != nil {
				return nil, nil, err
			}
			over = &pg_query.WindowDef{Name: name.str, FrameOptions: frameDefaults, Location: loc(name)}
		}
	}
	return filter, over, nil
}

// funcApplication parses func_application after the name: '(' [ALL |
// DISTINCT] args [ORDER BY ...] ')', '(' '*' ')' or VARIADIC forms.
func (g *gram) funcApplication(names []string, first token) (*pg_query.FuncCall, error) {
	fc := makeFuncCall(strNodes(names), nil, pg_query.CoercionForm_COERCE_EXPLICIT_CALL, loc(first))
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	if g.acceptSelf(")") {
		return fc, nil
	}
	if g.acceptSelf("*") {
		// No argument starts with "*": only the ")" of f(*) may follow.
		fc.AggStar = true
		return fc, g.expectSelf(")")
	}
	if g.accept("distinct") {
		fc.AggDistinct = true
	} else {
		g.accept("all")
	}
	for {
		if g.accept("variadic") {
			fc.FuncVariadic = true
		}
		a, err := g.funcArgExpr()
		if err != nil {
			return nil, err
		}
		fc.Args = append(fc.Args, a)
		if fc.FuncVariadic || !g.acceptSelf(",") {
			break
		}
	}
	if fc.FuncVariadic && fc.AggDistinct {
		return nil, g.syntaxError()
	}
	if g.is("order") {
		var err error
		if fc.AggOrder, err = g.sortClause(); err != nil {
			return nil, err
		}
	}
	return fc, g.expectSelf(")")
}

// funcArgExpr parses func_arg_expr: an a_expr, or name := a_expr and
// name => a_expr.
func (g *gram) funcArgExpr() (*pg_query.Node, error) {
	t, op := g.peek(), g.peekAt(1)
	if isTypeFuncName(t) && op.kind == tSelf && (op.str == ":=" || op.str == "=>") {
		g.i += 2
		arg, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		return &pg_query.Node{Node: &pg_query.Node_NamedArgExpr{NamedArgExpr: &pg_query.NamedArgExpr{
			Name: t.str, Arg: arg, Argnumber: -1, Location: loc(t),
		}}}, nil
	}
	return g.aExpr()
}

// funcArgList parses func_arg_list up to the closing parenthesis, which it
// consumes.
func (g *gram) funcArgList() ([]*pg_query.Node, error) {
	var args []*pg_query.Node
	if g.acceptSelf(")") {
		return nil, nil
	}
	for {
		a, err := g.funcArgExpr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if !g.acceptSelf(",") {
			return args, g.expectSelf(")")
		}
	}
}

// sortClause parses ORDER BY sortby_list.
func (g *gram) sortClause() ([]*pg_query.Node, error) {
	if err := g.expect("order", "by"); err != nil {
		return nil, err
	}
	var list []*pg_query.Node
	for {
		s, err := g.sortBy()
		if err != nil {
			return nil, err
		}
		list = append(list, s)
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// sortBy parses sortby: a_expr [ASC | DESC | USING op] [NULLS FIRST | LAST].
func (g *gram) sortBy() (*pg_query.Node, error) {
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	sb := &pg_query.SortBy{Node: e, SortbyDir: pg_query.SortByDir_SORTBY_DEFAULT,
		SortbyNulls: pg_query.SortByNulls_SORTBY_NULLS_DEFAULT, Location: -1}
	switch {
	case g.accept("asc"):
		sb.SortbyDir = pg_query.SortByDir_SORTBY_ASC
	case g.accept("desc"):
		sb.SortbyDir = pg_query.SortByDir_SORTBY_DESC
	case g.is("using"):
		g.next()
		sb.SortbyDir, sb.Location = pg_query.SortByDir_SORTBY_USING, loc(g.peek())
		if sb.UseOp, err = g.qualOp(); err != nil {
			return nil, err
		}
	}
	if g.is("nulls") && (g.isAt(1, "first") || g.isAt(1, "last")) {
		g.next()
		sb.SortbyNulls = pg_query.SortByNulls_SORTBY_NULLS_FIRST
		if g.next().str == "last" {
			sb.SortbyNulls = pg_query.SortByNulls_SORTBY_NULLS_LAST
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_SortBy{SortBy: sb}}, nil
}

// Frame options of window definitions (FRAMEOPTION_* of parsenodes.h).
const (
	frameNonDefault        = 0x00001
	frameRange             = 0x00002
	frameRows              = 0x00004
	frameGroups            = 0x00008
	frameBetween           = 0x00010
	frameStartUnboundedPre = 0x00020
	frameStartUnboundedFol = 0x00080
	frameStartCurrentRow   = 0x00200
	frameEndCurrentRow     = 0x00400
	frameStartOffsetPre    = 0x00800
	frameStartOffsetFol    = 0x02000
	frameExcludeCurrentRow = 0x08000
	frameExcludeGroup      = 0x10000
	frameExcludeTies       = 0x20000
	frameDefaults          = frameRange | frameStartUnboundedPre | frameEndCurrentRow
)

// windowSpec parses window_specification: '(' [existing name] [PARTITION
// BY ...] [ORDER BY ...] [frame clause] ')'.
func (g *gram) windowSpec() (*pg_query.WindowDef, error) {
	open := g.next()
	wd := &pg_query.WindowDef{FrameOptions: frameDefaults, Location: loc(open)}
	t := g.peek()
	frameWord := t.kind == tIdent && (t.str == "partition" || t.str == "range" || t.str == "rows" || t.str == "groups")
	if isColID(t) && !frameWord {
		wd.Refname = g.next().str
	}
	var err error
	if g.is("partition") {
		g.next()
		if err := g.expect("by"); err != nil {
			return nil, err
		}
		if wd.PartitionClause, err = g.exprList(); err != nil {
			return nil, err
		}
	}
	if g.is("order") {
		if wd.OrderClause, err = g.sortClause(); err != nil {
			return nil, err
		}
	}
	if err := g.frameClause(wd); err != nil {
		return nil, err
	}
	return wd, g.expectSelf(")")
}

// frameClause parses opt_frame_clause into the frame options and offsets.
func (g *gram) frameClause(wd *pg_query.WindowDef) error {
	var mode int32
	switch {
	case g.is("range"):
		mode = frameRange
	case g.is("rows"):
		mode = frameRows
	case g.is("groups"):
		mode = frameGroups
	default:
		return nil
	}
	t := g.next()
	opts := int32(frameNonDefault) | mode
	between := false
	if g.is("between") {
		// BETWEEN is also a col_name_keyword that can start the offset
		// expression of a single bound. Bison decides by the token after
		// it: one that starts a bound shifts BETWEEN as the frame's, one
		// of BETWEEN's own %nonassoc level is an error, anything else
		// makes it a column name.
		switch n := g.peekAt(1); {
		case isWord(n, "between") || isWord(n, "like") || isWord(n, "ilike") || isWord(n, "similar"):
			return g.syntaxErrorAt(n)
		case canStartExpr(n):
			between = true
			g.next()
		}
	}
	if between {
		start, so, err := g.frameBound()
		if err != nil {
			return err
		}
		if err := g.expect("and"); err != nil {
			return err
		}
		end, eo, err := g.frameBound()
		if err != nil {
			return err
		}
		switch {
		case start&frameStartUnboundedFol != 0:
			return g.errorAt(t, "frame start cannot be UNBOUNDED FOLLOWING")
		case end&frameStartUnboundedPre != 0:
			return g.errorAt(t, "frame end cannot be UNBOUNDED PRECEDING")
		case start&frameStartCurrentRow != 0 && end&frameStartOffsetPre != 0:
			return g.errorAt(t, "frame starting from current row cannot have preceding rows")
		case start&frameStartOffsetFol != 0 && end&(frameStartOffsetPre|frameStartCurrentRow) != 0:
			return g.errorAt(t, "frame starting from following row cannot have preceding rows")
		}
		opts |= start | end<<1 | frameBetween
		wd.StartOffset, wd.EndOffset = so, eo
	} else {
		start, so, err := g.frameBound()
		if err != nil {
			return err
		}
		switch {
		case start&frameStartUnboundedFol != 0:
			return g.errorAt(t, "frame start cannot be UNBOUNDED FOLLOWING")
		case start&frameStartOffsetFol != 0:
			return g.errorAt(t, "frame starting from following row cannot end with current row")
		}
		opts |= start | frameEndCurrentRow
		wd.StartOffset = so
	}
	if g.accept("exclude") {
		switch {
		case g.accept("current"):
			if err := g.expect("row"); err != nil {
				return err
			}
			opts |= frameExcludeCurrentRow
		case g.accept("group"):
			opts |= frameExcludeGroup
		case g.accept("ties"):
			opts |= frameExcludeTies
		case g.accept("no"):
			if err := g.expect("others"); err != nil {
				return err
			}
		default:
			return g.syntaxError()
		}
	}
	wd.FrameOptions = opts
	return nil
}

// frameBound parses frame_bound and returns its options as a frame start.
func (g *gram) frameBound() (int32, *pg_query.Node, error) {
	switch {
	case g.acceptSeq("unbounded", "preceding"):
		return frameStartUnboundedPre, nil, nil
	case g.acceptSeq("unbounded", "following"):
		return frameStartUnboundedFol, nil, nil
	case g.acceptSeq("current", "row"):
		return frameStartCurrentRow, nil, nil
	}
	e, err := g.aExpr()
	if err != nil {
		return 0, nil, err
	}
	switch {
	case g.accept("preceding"):
		return frameStartOffsetPre, e, nil
	case g.accept("following"):
		return frameStartOffsetFol, e, nil
	}
	return 0, nil, g.syntaxError()
}
