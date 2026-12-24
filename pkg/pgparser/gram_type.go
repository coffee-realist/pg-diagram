package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// typeName parses Typename:
//
//	[SETOF] SimpleTypename { '[' [Iconst] ']' }
//	[SETOF] SimpleTypename ARRAY [ '[' Iconst ']' ]
func (g *gram) typeName() (*pg_query.TypeName, error) {
	setof := g.accept("setof")
	tn, err := g.simpleTypeName()
	if err != nil {
		return nil, err
	}
	tn.Setof = setof
	if g.accept("array") {
		bound := int64(-1)
		if g.acceptSelf("[") {
			t := g.peek()
			if t.kind != tInt {
				return nil, g.syntaxError()
			}
			g.next()
			bound = t.ival
			if err := g.expectSelf("]"); err != nil {
				return nil, err
			}
		}
		tn.ArrayBounds = []*pg_query.Node{pg_query.MakeIntNode(bound)}
		return tn, nil
	}
	for g.acceptSelf("[") {
		bound := int64(-1)
		if t := g.peek(); t.kind == tInt {
			g.next()
			bound = t.ival
		}
		if err := g.expectSelf("]"); err != nil {
			return nil, err
		}
		tn.ArrayBounds = append(tn.ArrayBounds, pg_query.MakeIntNode(bound))
	}
	return tn, nil
}

// simpleTypeName parses SimpleTypename: the SQL-standard types with syntax
// of their own, mapped to their pg_catalog names, or a generic type name.
func (g *gram) simpleTypeName() (*pg_query.TypeName, error) {
	start := g.peek()
	if start.kind != tIdent && start.kind != tKeyword {
		return g.genericType()
	}
	sys := func(name string) *pg_query.TypeName { return systemTypeName(name, start) }
	switch start.str {
	case "int", "integer":
		g.next()
		return sys("int4"), nil
	case "smallint":
		g.next()
		return sys("int2"), nil
	case "bigint":
		g.next()
		return sys("int8"), nil
	case "real":
		g.next()
		return sys("float4"), nil
	case "boolean":
		g.next()
		return sys("bool"), nil
	case "json":
		g.next()
		return sys("json"), nil
	case "double":
		if g.isAt(1, "precision") {
			g.i += 2
			return sys("float8"), nil
		}
	case "float":
		g.next()
		return g.floatType(start)
	case "decimal", "dec", "numeric":
		g.next()
		tn := sys("numeric")
		mods, err := g.optTypeModifiers()
		tn.Typmods = mods
		return tn, err
	case "bit":
		g.next()
		return g.bitType(start)
	case "character", "char", "varchar", "national", "nchar":
		return g.characterType()
	case "time", "timestamp":
		return g.datetimeType()
	case "interval":
		g.next()
		return g.intervalType(start)
	}
	return g.genericType()
}

// systemTypeName is SystemTypeName: pg_catalog.name, located at t.
func systemTypeName(name string, t token) *pg_query.TypeName {
	return &pg_query.TypeName{
		Names:    strNodes([]string{"pg_catalog", name}),
		Typemod:  -1,
		Location: loc(t),
	}
}

// genericType parses GenericType: type_function_name [attrs]
// [opt_type_modifiers].
func (g *gram) genericType() (*pg_query.TypeName, error) {
	start := g.peek()
	if !isTypeFuncName(start) || g.isLookahead() {
		return nil, g.syntaxError()
	}
	g.next()
	names, err := g.attrs(start.str)
	if err != nil {
		return nil, err
	}
	tn := &pg_query.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)}
	tn.Typmods, err = g.optTypeModifiers()
	return tn, err
}

// optTypeModifiers parses opt_type_modifiers: '(' expr_list ')'. Constants
// and plain names, the usual modifiers, are built here; anything else is
// left to the expression parser.
func (g *gram) optTypeModifiers() ([]*pg_query.Node, error) {
	if !g.acceptSelf("(") {
		return nil, nil
	}
	var mods []*pg_query.Node
	for {
		m, err := g.typeModifier()
		if err != nil {
			return nil, err
		}
		mods = append(mods, m)
		if !g.acceptSelf(",") {
			break
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	return mods, nil
}

// typeModifier parses one a_expr of a type modifier list.
func (g *gram) typeModifier() (*pg_query.Node, error) {
	t := g.peek()
	if after := g.peekAt(1); after.kind != tSelf || (after.str != "," && after.str != ")") {
		return g.aExpr()
	}
	switch {
	case t.kind == tInt:
		g.next()
		return pg_query.MakeAConstIntNode(t.ival, loc(t)), nil
	case t.kind == tFloat:
		g.next()
		return &pg_query.Node{Node: &pg_query.Node_AConst{AConst: &pg_query.A_Const{
			Val:      &pg_query.A_Const_Fval{Fval: &pg_query.Float{Fval: t.str}},
			Location: loc(t),
		}}}, nil
	case t.kind == tString:
		g.next()
		return pg_query.MakeAConstStrNode(t.str, loc(t)), nil
	case isColID(t):
		g.next()
		return pg_query.MakeColumnRefNode([]*pg_query.Node{pg_query.MakeStrNode(t.str)}, loc(t)), nil
	}
	return g.aExpr()
}

// intConst is makeIntConst: an integer constant node at location at.
func intConst(v int64, at int32) *pg_query.Node { return pg_query.MakeAConstIntNode(v, at) }

// parenIconst parses '(' Iconst ')' and returns the constant token.
func (g *gram) parenIconst() (token, error) {
	if err := g.expectSelf("("); err != nil {
		return token{}, err
	}
	t := g.peek()
	if t.kind != tInt {
		return token{}, g.syntaxError()
	}
	g.next()
	return t, g.expectSelf(")")
}

// floatType parses opt_float after FLOAT: the precision in bits picks
// float4 or float8.
func (g *gram) floatType(start token) (*pg_query.TypeName, error) {
	if !g.isSelf("(") {
		return systemTypeName("float8", start), nil
	}
	p, err := g.parenIconst()
	if err != nil {
		return nil, err
	}
	switch {
	case p.ival < 1:
		return nil, g.errorAt(p, "precision for type float must be at least 1 bit")
	case p.ival <= 24:
		return systemTypeName("float4", start), nil
	case p.ival <= 53:
		return systemTypeName("float8", start), nil
	}
	return nil, g.errorAt(p, "precision for type float must be less than 54 bits")
}

// bitType parses Bit after BIT: BIT [VARYING] [(expr_list)]. A plain BIT
// without a length is bit(1).
func (g *gram) bitType(start token) (*pg_query.TypeName, error) {
	varying := g.accept("varying")
	name := "bit"
	if varying {
		name = "varbit"
	}
	tn := systemTypeName(name, start)
	if g.isSelf("(") {
		mods, err := g.optTypeModifiers()
		tn.Typmods = mods
		return tn, err
	}
	if !varying {
		tn.Typmods = []*pg_query.Node{intConst(1, -1)}
	}
	return tn, nil
}

// characterType parses Character: CHARACTER, CHAR, VARCHAR, NATIONAL
// CHARACTER, NATIONAL CHAR and NCHAR, each but VARCHAR with an optional
// VARYING, and an optional (length). A plain CHAR is char(1).
func (g *gram) characterType() (*pg_query.TypeName, error) {
	start := g.next()
	name := "varchar"
	if start.str != "varchar" {
		if start.str == "national" && !g.accept("character") && !g.accept("char") {
			return nil, g.syntaxError()
		}
		if !g.accept("varying") {
			name = "bpchar"
		}
	}
	tn := systemTypeName(name, start)
	if g.isSelf("(") {
		n, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		tn.Typmods = []*pg_query.Node{intConst(n.ival, loc(n))}
	} else if name == "bpchar" {
		tn.Typmods = []*pg_query.Node{intConst(1, -1)}
	}
	return tn, nil
}

// datetimeType parses ConstDatetime: TIME or TIMESTAMP, an optional
// (precision) and an optional WITH or WITHOUT TIME ZONE.
func (g *gram) datetimeType() (*pg_query.TypeName, error) {
	start := g.next()
	var mods []*pg_query.Node
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		mods = []*pg_query.Node{intConst(p.ival, loc(p))}
	}
	name := start.str
	// WITH and WITHOUT start a time zone clause only before TIME, as the
	// lexer's lookahead (WITH_LA, WITHOUT_LA) decides.
	if (g.is("with") || g.is("without")) && g.isAt(1, "time") {
		with := g.is("with")
		g.i += 2
		if err := g.expect("zone"); err != nil {
			return nil, err
		}
		if with {
			name += "tz"
		}
	}
	tn := systemTypeName(name, start)
	tn.Typmods = mods
	return tn, nil
}

// intervalType parses the rest of ConstInterval opt_interval, or
// INTERVAL (precision).
func (g *gram) intervalType(start token) (*pg_query.TypeName, error) {
	tn := systemTypeName("interval", start)
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		tn.Typmods = []*pg_query.Node{intConst(pg_query.IntervalFull, -1), intConst(p.ival, loc(p))}
		return tn, nil
	}
	mods, err := g.optInterval()
	tn.Typmods = mods
	return tn, err
}

// optInterval parses opt_interval, the fields of an interval, into the
// typmod list gram.y builds: the field mask and, for SECOND, an optional
// precision.
func (g *gram) optInterval() ([]*pg_query.Node, error) {
	first := g.peek()
	var mask int64
	switch {
	case g.is("year"):
		mask = pg_query.IntervalYear
	case g.is("month"):
		mask = pg_query.IntervalMonth
	case g.is("day"):
		mask = pg_query.IntervalDay
	case g.is("hour"):
		mask = pg_query.IntervalHour
	case g.is("minute"):
		mask = pg_query.IntervalMinute
	case g.is("second"):
		return g.intervalSecond(0, first)
	default:
		return nil, nil
	}
	g.next()
	if !g.accept("to") {
		return []*pg_query.Node{intConst(mask, loc(first))}, nil
	}
	switch {
	case mask == pg_query.IntervalYear && g.accept("month"):
		return []*pg_query.Node{intConst(pg_query.IntervalYear|pg_query.IntervalMonth, loc(first))}, nil
	case mask == pg_query.IntervalDay && g.accept("hour"):
		return []*pg_query.Node{intConst(pg_query.IntervalDay|pg_query.IntervalHour, loc(first))}, nil
	case mask == pg_query.IntervalDay && g.accept("minute"):
		return []*pg_query.Node{intConst(pg_query.IntervalDay|pg_query.IntervalHour|pg_query.IntervalMinute, loc(first))}, nil
	case mask == pg_query.IntervalDay && g.is("second"):
		return g.intervalSecond(pg_query.IntervalDay|pg_query.IntervalHour|pg_query.IntervalMinute, first)
	case mask == pg_query.IntervalHour && g.accept("minute"):
		return []*pg_query.Node{intConst(pg_query.IntervalHour|pg_query.IntervalMinute, loc(first))}, nil
	case mask == pg_query.IntervalHour && g.is("second"):
		return g.intervalSecond(pg_query.IntervalHour|pg_query.IntervalMinute, first)
	case mask == pg_query.IntervalMinute && g.is("second"):
		return g.intervalSecond(pg_query.IntervalMinute, first)
	}
	return nil, g.syntaxError()
}

// intervalSecond parses interval_second, SECOND [(precision)], ending a
// field range whose other fields are in mask and which starts at first.
func (g *gram) intervalSecond(mask int64, first token) ([]*pg_query.Node, error) {
	g.next() // SECOND
	mods := []*pg_query.Node{intConst(mask|pg_query.IntervalSecond, loc(first))}
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		mods = append(mods, intConst(p.ival, loc(p)))
	}
	return mods, nil
}
