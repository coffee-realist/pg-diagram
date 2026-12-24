package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// typeName parses Typename:
//
//	[SETOF] SimpleTypename { '[' [Iconst] ']' }
//	[SETOF] SimpleTypename ARRAY [ '[' Iconst ']' ]
func (g *gram) typeName() (*pgast.TypeName, error) {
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
		tn.ArrayBounds = []*pgast.Node{pgast.MakeIntNode(bound)}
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
		tn.ArrayBounds = append(tn.ArrayBounds, pgast.MakeIntNode(bound))
	}
	return tn, nil
}

// simpleTypeName parses SimpleTypename: the SQL-standard types with syntax
// of their own, mapped to their pg_catalog names, or a generic type name.
func (g *gram) simpleTypeName() (*pgast.TypeName, error) {
	start := g.peek()
	if start.kind != tIdent && start.kind != tKeyword {
		return g.genericType()
	}
	sys := func(name string) *pgast.TypeName { return systemTypeName(name, start) }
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
func systemTypeName(name string, t token) *pgast.TypeName {
	return &pgast.TypeName{
		Names:    strNodes([]string{"pg_catalog", name}),
		Typemod:  -1,
		Location: loc(t),
	}
}

// genericType parses GenericType: type_function_name [attrs]
// [opt_type_modifiers].
func (g *gram) genericType() (*pgast.TypeName, error) {
	start := g.peek()
	if !isTypeFuncName(start) || g.isLookahead() {
		return nil, g.syntaxError()
	}
	g.next()
	names, err := g.attrs(start.str)
	if err != nil {
		return nil, err
	}
	tn := &pgast.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)}
	tn.Typmods, err = g.optTypeModifiers()
	return tn, err
}

// optTypeModifiers parses opt_type_modifiers: '(' expr_list ')'. Constants
// and plain names, the usual modifiers, are built here; anything else is
// left to the expression parser.
func (g *gram) optTypeModifiers() ([]*pgast.Node, error) {
	if !g.acceptSelf("(") {
		return nil, nil
	}
	var mods []*pgast.Node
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
func (g *gram) typeModifier() (*pgast.Node, error) {
	t := g.peek()
	if after := g.peekAt(1); after.kind != tSelf || (after.str != "," && after.str != ")") {
		return g.aExpr()
	}
	switch {
	case t.kind == tInt:
		g.next()
		return pgast.MakeAConstIntNode(t.ival, loc(t)), nil
	case t.kind == tFloat:
		g.next()
		return &pgast.Node{Node: &pgast.Node_AConst{AConst: &pgast.A_Const{
			Val:      &pgast.A_Const_Fval{Fval: &pgast.Float{Fval: t.str}},
			Location: loc(t),
		}}}, nil
	case t.kind == tString:
		g.next()
		return pgast.MakeAConstStrNode(t.str, loc(t)), nil
	case isColID(t):
		g.next()
		return pgast.MakeColumnRefNode([]*pgast.Node{pgast.MakeStrNode(t.str)}, loc(t)), nil
	}
	return g.aExpr()
}

// intConst is makeIntConst: an integer constant node at location at.
func intConst(v int64, at int32) *pgast.Node { return pgast.MakeAConstIntNode(v, at) }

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
func (g *gram) floatType(start token) (*pgast.TypeName, error) {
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
func (g *gram) bitType(start token) (*pgast.TypeName, error) {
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
		tn.Typmods = []*pgast.Node{intConst(1, -1)}
	}
	return tn, nil
}

// characterType parses Character: CHARACTER, CHAR, VARCHAR, NATIONAL
// CHARACTER, NATIONAL CHAR and NCHAR, each but VARCHAR with an optional
// VARYING, and an optional (length). A plain CHAR is char(1).
func (g *gram) characterType() (*pgast.TypeName, error) {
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
		tn.Typmods = []*pgast.Node{intConst(n.ival, loc(n))}
	} else if name == "bpchar" {
		tn.Typmods = []*pgast.Node{intConst(1, -1)}
	}
	return tn, nil
}

// datetimeType parses ConstDatetime: TIME or TIMESTAMP, an optional
// (precision) and an optional WITH or WITHOUT TIME ZONE.
func (g *gram) datetimeType() (*pgast.TypeName, error) {
	start := g.next()
	var mods []*pgast.Node
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		mods = []*pgast.Node{intConst(p.ival, loc(p))}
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
func (g *gram) intervalType(start token) (*pgast.TypeName, error) {
	tn := systemTypeName("interval", start)
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		tn.Typmods = []*pgast.Node{intConst(pgast.IntervalFull, -1), intConst(p.ival, loc(p))}
		return tn, nil
	}
	mods, err := g.optInterval()
	tn.Typmods = mods
	return tn, err
}

// optInterval parses opt_interval, the fields of an interval, into the
// typmod list gram.y builds: the field mask and, for SECOND, an optional
// precision.
func (g *gram) optInterval() ([]*pgast.Node, error) {
	first := g.peek()
	var mask int64
	switch {
	case g.is("year"):
		mask = pgast.IntervalYear
	case g.is("month"):
		mask = pgast.IntervalMonth
	case g.is("day"):
		mask = pgast.IntervalDay
	case g.is("hour"):
		mask = pgast.IntervalHour
	case g.is("minute"):
		mask = pgast.IntervalMinute
	case g.is("second"):
		return g.intervalSecond(0, first)
	default:
		return nil, nil
	}
	g.next()
	if !g.accept("to") {
		return []*pgast.Node{intConst(mask, loc(first))}, nil
	}
	switch {
	case mask == pgast.IntervalYear && g.accept("month"):
		return []*pgast.Node{intConst(pgast.IntervalYear|pgast.IntervalMonth, loc(first))}, nil
	case mask == pgast.IntervalDay && g.accept("hour"):
		return []*pgast.Node{intConst(pgast.IntervalDay|pgast.IntervalHour, loc(first))}, nil
	case mask == pgast.IntervalDay && g.accept("minute"):
		return []*pgast.Node{intConst(pgast.IntervalDay|pgast.IntervalHour|pgast.IntervalMinute, loc(first))}, nil
	case mask == pgast.IntervalDay && g.is("second"):
		return g.intervalSecond(pgast.IntervalDay|pgast.IntervalHour|pgast.IntervalMinute, first)
	case mask == pgast.IntervalHour && g.accept("minute"):
		return []*pgast.Node{intConst(pgast.IntervalHour|pgast.IntervalMinute, loc(first))}, nil
	case mask == pgast.IntervalHour && g.is("second"):
		return g.intervalSecond(pgast.IntervalHour|pgast.IntervalMinute, first)
	case mask == pgast.IntervalMinute && g.is("second"):
		return g.intervalSecond(pgast.IntervalMinute, first)
	}
	return nil, g.syntaxError()
}

// intervalSecond parses interval_second, SECOND [(precision)], ending a
// field range whose other fields are in mask and which starts at first.
func (g *gram) intervalSecond(mask int64, first token) ([]*pgast.Node, error) {
	g.next() // SECOND
	mods := []*pgast.Node{intConst(mask|pgast.IntervalSecond, loc(first))}
	if g.isSelf("(") {
		p, err := g.parenIconst()
		if err != nil {
			return nil, err
		}
		mods = append(mods, intConst(p.ival, loc(p)))
	}
	return mods, nil
}
