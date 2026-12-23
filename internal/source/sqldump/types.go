package sqldump

import (
	"strconv"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"pgdiagram/internal/schema"
)

// builtinTypes maps internal and alias type names to the names format_type
// prints. Names that print as they are written (text, jsonb, uuid, ...) are
// not listed.
var builtinTypes = map[string]string{
	"int2":        "smallint",
	"smallint":    "smallint",
	"int4":        "integer",
	"int":         "integer",
	"integer":     "integer",
	"int8":        "bigint",
	"bigint":      "bigint",
	"float4":      "real",
	"real":        "real",
	"float8":      "double precision",
	"bool":        "boolean",
	"boolean":     "boolean",
	"varchar":     "character varying",
	"bpchar":      "character",
	"character":   "character",
	"decimal":     "numeric",
	"numeric":     "numeric",
	"varbit":      "bit varying",
	"timestamptz": "timestamp with time zone",
	"timestamp":   "timestamp without time zone",
	"timetz":      "time with time zone",
	"time":        "time without time zone",
}

// serialTypes maps the serial pseudo-types to the integer type they create.
var serialTypes = map[string]string{
	"serial":      "integer",
	"serial4":     "integer",
	"bigserial":   "bigint",
	"serial8":     "bigint",
	"smallserial": "smallint",
	"serial2":     "smallint",
}

// formatType renders a type name as PostgreSQL's format_type prints it. The
// second result reports a serial pseudo-type, which implies a sequence
// default and NOT NULL.
func (p *parser) formatType(tn *pg_query.TypeName) (string, bool) {
	names := strList(tn.GetNames())
	if len(names) == 0 {
		return "", false
	}
	last := names[len(names)-1]
	qualifier := ""
	if len(names) > 1 {
		qualifier = names[len(names)-2]
	}
	array := ""
	if len(tn.GetArrayBounds()) > 0 {
		array = "[]" // format_type prints one pair whatever the dimensions
	}
	mods := typmods(tn.GetTypmods())

	if qualifier == "" || qualifier == "pg_catalog" {
		if qualifier == "" {
			if base, ok := serialTypes[last]; ok && array == "" {
				return base, true
			}
		}
		// "char" reaches here only quoted (CHAR becomes bpchar): it is the
		// one-byte internal type, which takes no modifiers and which
		// format_type prints quoted to tell it from character(1).
		if last == "char" {
			return `"char"` + array, false
		}
		if base, ok := builtinTypes[last]; ok {
			return builtinWithMods(base, mods) + array, false
		}
		if last == "interval" {
			return intervalType(tn.GetTypmods()) + array, false
		}
		if qualifier == "" {
			if q := p.enumSchema(last); q != "" && q != "public" {
				return q + "." + last + withMods(mods) + array, false
			}
		}
		return last + withMods(mods) + array, false
	}
	if qualifier == "public" {
		return last + withMods(mods) + array, false
	}
	return qualifier + "." + last + withMods(mods) + array, false
}

// enumSchema returns the schema of the search path holding an enum of that
// name, or "".
func (p *parser) enumSchema(name string) string {
	for _, s := range p.searchPath {
		if _, ok := p.enums[schema.Name{Schema: s, Name: name}.String()]; ok {
			return s
		}
	}
	return ""
}

// builtinWithMods places type modifiers where format_type puts them:
// "timestamp(3) with time zone", "character varying(20)".
func builtinWithMods(base string, mods []string) string {
	if len(mods) == 0 {
		return base
	}
	for _, zone := range []string{" with time zone", " without time zone"} {
		if head, ok := strings.CutSuffix(base, zone); ok {
			return head + withMods(mods) + zone
		}
	}
	return base + withMods(mods)
}

func withMods(mods []string) string {
	if len(mods) == 0 {
		return ""
	}
	return "(" + strings.Join(mods, ",") + ")"
}

// typmods renders integer type modifiers; other modifier expressions, which
// only user-defined types accept, are deparsed.
func typmods(nodes []*pg_query.Node) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if c := n.GetAConst(); c != nil && c.GetIval() != nil {
			out = append(out, strconv.FormatInt(int64(c.GetIval().GetIval()), 10))
			continue
		}
		out = append(out, deparseExpr(n))
	}
	return out
}

// Interval field bits of the first interval type modifier (datetime.h).
const (
	intervalMonth  = 1 << 1
	intervalYear   = 1 << 2
	intervalDay    = 1 << 3
	intervalHour   = 1 << 10
	intervalMinute = 1 << 11
	intervalSecond = 1 << 12
	intervalFull   = 0x7FFF
)

var intervalFields = map[int32]string{
	intervalYear:                 " year",
	intervalMonth:                " month",
	intervalDay:                  " day",
	intervalHour:                 " hour",
	intervalMinute:               " minute",
	intervalSecond:               " second",
	intervalYear | intervalMonth: " year to month",
	intervalDay | intervalHour:   " day to hour",
	intervalDay | intervalHour | intervalMinute:                  " day to minute",
	intervalDay | intervalHour | intervalMinute | intervalSecond: " day to second",
	intervalHour | intervalMinute:                                " hour to minute",
	intervalHour | intervalMinute | intervalSecond:               " hour to second",
	intervalMinute | intervalSecond:                              " minute to second",
}

// intervalType renders "interval", "interval day to second(3)" or
// "interval(3)" from the parser's field mask and precision modifiers.
func intervalType(mods []*pg_query.Node) string {
	ints := make([]int32, 0, len(mods))
	for _, n := range mods {
		c := n.GetAConst()
		if c == nil || c.GetIval() == nil {
			return "interval"
		}
		ints = append(ints, c.GetIval().GetIval())
	}
	if len(ints) == 0 {
		return "interval"
	}
	fields := ""
	if ints[0] != intervalFull {
		fields = intervalFields[ints[0]]
	}
	if len(ints) > 1 {
		return "interval" + fields + "(" + strconv.FormatInt(int64(ints[1]), 10) + ")"
	}
	return "interval" + fields
}
