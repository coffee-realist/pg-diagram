package pgparser

import (
	"strconv"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// typeCast prints x::type, and the two casts of a constant that libpg_query
// prints otherwise: to pg_catalog.bpchar without modifiers as the typed
// literal char 'x', and 't' or 'f' to pg_catalog.bool as true or false. In
// both the array bounds of the type are not printed.
func (p *printer) typeCast(n *pgast.TypeCast) {
	tn := n.TypeName
	if tn == nil {
		p.failNode(n)
		return
	}
	if c, ok := n.Arg.(*pgast.A_Const); ok && c != nil {
		switch {
		case hasName(tn.Names, "pg_catalog", "bpchar") && len(tn.Typmods) == 0:
			p.word("char")
			p.aConst(c)
			return
		case hasName(tn.Names, "pg_catalog", "bool"):
			if s, ok := c.Val.(*pgast.String); ok && !c.Isnull && (s.Sval == "t" || s.Sval == "f") {
				if s.Sval == "t" {
					p.word("true")
				} else {
					p.word("false")
				}
				return
			}
		}
	}
	p.exprAt(posCast, n.Arg)
	p.glued("::")
	p.typeName(tn)
}

// builtinTypes are the types of pg_catalog that libpg_query prints by
// their SQL names; other pg_catalog types keep the schema.
var builtinTypes = map[string]string{
	"bpchar":      "char",
	"varchar":     "varchar",
	"numeric":     "numeric",
	"bool":        "boolean",
	"int2":        "smallint",
	"int4":        "int",
	"int8":        "bigint",
	"float4":      "real",
	"float8":      "double precision",
	"time":        "time",
	"timetz":      "time",
	"timestamp":   "timestamp",
	"timestamptz": "timestamp",
	"interval":    "interval",
}

// intervalFields are the field lists of INTERVAL by their typmod mask.
var intervalFields = map[int32]string{
	pgast.IntervalYear:                       "year",
	pgast.IntervalMonth:                      "month",
	pgast.IntervalDay:                        "day",
	pgast.IntervalHour:                       "hour",
	pgast.IntervalMinute:                     "minute",
	pgast.IntervalSecond:                     "second",
	pgast.IntervalYear | pgast.IntervalMonth: "year to month",
	pgast.IntervalDay | pgast.IntervalHour:   "day to hour",
	pgast.IntervalDay | pgast.IntervalHour | pgast.IntervalMinute:                        "day to minute",
	pgast.IntervalDay | pgast.IntervalHour | pgast.IntervalMinute | pgast.IntervalSecond: "day to second",
	pgast.IntervalHour | pgast.IntervalMinute:                                            "hour to minute",
	pgast.IntervalHour | pgast.IntervalMinute | pgast.IntervalSecond:                     "hour to second",
	pgast.IntervalMinute | pgast.IntervalSecond:                                          "minute to second",
}

// typeName prints a type: [SETOF] name[(modifiers)][%TYPE][bounds].
func (p *printer) typeName(tn *pgast.TypeName) {
	if tn.Setof {
		p.word("SETOF")
	}
	if len(tn.Names) == 2 && hasName(tn.Names[:1], "pg_catalog") {
		if s, ok := tn.Names[1].(*pgast.String); ok && s != nil {
			if sql, ok := builtinTypes[s.Sval]; ok {
				p.word(sql)
				switch s.Sval {
				case "interval":
					p.intervalTypmods(tn.Typmods)
				case "timetz", "timestamptz":
					if len(tn.Typmods) > 0 {
						// Only constants are printed here; others fail.
						for _, m := range tn.Typmods {
							if _, ok := m.(*pgast.A_Const); !ok {
								p.failNode(m)
							}
						}
						p.open()
						p.exprList(tn.Typmods)
						p.close()
					}
					p.words("with", "time", "zone")
				default:
					p.typmods(tn.Typmods)
				}
				p.arrayBounds(tn.ArrayBounds)
				return
			}
		}
	}
	if len(tn.Names) == 2 && hasName(tn.Names[:1], "pg_catalog") {
		// The type of pg_catalog keeps its name unquoted.
		if s, ok := tn.Names[1].(*pgast.String); ok && s != nil {
			p.word("pg_catalog." + s.Sval)
		} else {
			p.failNode(tn.Names[1])
		}
	} else {
		p.name(tn.Names)
	}
	p.typmods(tn.Typmods)
	if tn.PctType {
		p.words("%", "type")
	}
	p.arrayBounds(tn.ArrayBounds)
}

// typmods prints the modifiers of a type in parentheses. libpg_query
// prints constants, column references and parameters there and leaves any
// other expression out, keeping its comma: t(1, , 2).
func (p *printer) typmods(mods []pgast.Node) {
	if len(mods) == 0 {
		return
	}
	p.call()
	for i, m := range mods {
		if i > 0 {
			p.comma()
		}
		switch m.(type) {
		case *pgast.A_Const, *pgast.ColumnRef, *pgast.ParamRef:
			p.expr(m)
		default:
			p.blank()
		}
	}
	p.close()
}

// intervalTypmods prints the fields and precision of INTERVAL: the first
// modifier is a mask of fields, printed when it is one of the field lists
// of the grammar; a second one is the precision. Other modifiers are not
// printed, and modifiers other than integer constants fail.
func (p *printer) intervalTypmods(mods []pgast.Node) {
	if len(mods) == 0 {
		return
	}
	vals := make([]int32, 0, 2)
	for _, m := range mods[:min(len(mods), 2)] {
		c, ok := m.(*pgast.A_Const)
		if !ok || c == nil {
			p.failNode(m)
			return
		}
		i, ok := c.Val.(*pgast.Integer)
		if !ok {
			p.failNode(m)
			return
		}
		vals = append(vals, i.Ival)
	}
	if f, ok := intervalFields[vals[0]]; ok {
		p.word(f)
	}
	if len(mods) == 2 {
		p.call()
		p.word(strconv.FormatInt(int64(vals[1]), 10))
		p.close()
	}
}

func (p *printer) arrayBounds(bounds []pgast.Node) {
	for _, b := range bounds {
		i, ok := b.(*pgast.Integer)
		if !ok || i == nil {
			p.failNode(b)
			return
		}
		p.sub()
		if i.Ival >= 0 {
			p.word(strconv.FormatInt(int64(i.Ival), 10))
		}
		p.subClose()
	}
}
