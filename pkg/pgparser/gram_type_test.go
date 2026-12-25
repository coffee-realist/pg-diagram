package pgparser

import (
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// typeCases are column types; each case is "CREATE TABLE t (c <type>)",
// whose ColumnDef type is compared, or a cast in a SELECT (for SETOF,
// which a column does not allow).
var typeCases = []astCase{
	{"int", "int"},
	{"integer", "INTEGER"},
	{"smallint", "smallint"},
	{"bigint", "bigint"},
	{"real", "real"},
	{"float", "float"},
	{"float24", "float(24)"},
	{"float25", "float(25)"},
	{"float0", "float(0)"},
	{"float54", "float(54)"},
	{"double", "double precision"},
	{"double_generic", "double"},
	{"decimal", "decimal(10,2)"},
	{"dec", "dec"},
	{"numeric", "numeric(12)"},
	{"boolean", "boolean"},
	{"bit", "bit"},
	{"bit8", "bit(8)"},
	{"varbit", "bit varying"},
	{"varbit8", "bit varying(8)"},
	{"char", "char"},
	{"char10", "char(10)"},
	{"character_varying", "character varying(20)"},
	{"char_varying", "char varying"},
	{"varchar", "varchar"},
	{"varchar_array", "varchar(10)[]"},
	{"national_char", "national character(3)"},
	{"national_char_varying", "national char varying(4)"},
	{"nchar", "nchar varying"},
	{"varchar_ident", "varchar(n)"},
	{"time", "time"},
	{"time_tz", "time(3) with time zone"},
	{"timestamp", "timestamp without time zone"},
	{"timestamptz", "timestamp(6) with time zone"},
	{"timestamp_with_bad", "timestamp with time"},
	{"interval", "interval"},
	{"interval_prec", "interval(3)"},
	{"interval_year", "interval year"},
	{"interval_month", "interval month"},
	{"interval_day", "interval day"},
	{"interval_hour", "interval hour"},
	{"interval_minute", "interval minute"},
	{"interval_second", "interval second"},
	{"interval_second_prec", "interval second(2)"},
	{"interval_year_month", "interval year to month"},
	{"interval_day_hour", "interval day to hour"},
	{"interval_day_minute", "interval day to minute"},
	{"interval_day_second", "interval day to second(4)"},
	{"interval_hour_minute", "interval hour to minute"},
	{"interval_hour_second", "interval hour to second"},
	{"interval_minute_second", "interval minute to second(1)"},
	{"interval_bad_range", "interval year to day"},
	{"json", "json"},
	{"jsonb", "jsonb"},
	{"generic_mods", "foo(a, 1, 'x', 1.5)"},
	{"qualified", "public.my_type"},
	{"qualified_three", "db.public.my_type[]"},
	{"quoted", `"char"`},
	{"quoted_qualified", `"My Schema"."My Type"(3)`},
	{"keyword_type", "text"},
	{"type_func_keyword", "binary"},
	{"col_name_keyword", "position"},
	{"array_bounds", "int[3][]"},
	{"array_kw", "int array"},
	{"array_kw_bound", "integer array[4]"},
	{"array_bad_bound", "int[x]"},
	{"array_kw_bad", "int array[]"},
	{"geometry", "geometry(Point, 4326)"},
	{"pg_catalog", "pg_catalog.int4"},
	{"trailing_dot", "public."},
	{"reserved", "table"},
	{"setof", "select 1::setof int[]"},
	{"setof_generic", "select 1::setof public.t array"},
}

func typeCaseSQL(c astCase) string {
	if strings.HasPrefix(c.sql, "select ") {
		return c.sql
	}
	return "create table t (c " + c.sql + ")"
}

// TestGramTypeName compares typeName with libpg_query's Typename.
func TestGramTypeName(t *testing.T) {
	t.Parallel()
	cases := make([]astCase, len(typeCases))
	for i, c := range typeCases {
		cases[i] = astCase{c.name, typeCaseSQL(c)}
	}
	want := oracleResults(t, "types", cases)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, ok := want[c.name]
			if !ok || r.SQL != c.sql {
				t.Fatal("expected tree not recorded (go test -update-ast)")
			}
			toks, err := tokenize(c.sql)
			if err != nil {
				t.Fatal(err)
			}
			g := &gram{src: c.sql, toks: toks}
			// The type starts after "create table t (c" or "select 1::".
			g.i = 5
			if strings.HasPrefix(c.sql, "select ") {
				g.i = 3
			}
			tn, perr := g.typeName()
			if perr == nil && !g.isSelf(")") && !g.atEOF() {
				perr = g.syntaxError()
			}
			if r.Error != "" {
				checkError(t, r.Error, perr)
				return
			}
			if perr != nil {
				t.Fatalf("error %v", perr)
			}
			compareTrees(t, oracleTypeName(oracleTree(t, r)), tn)
		})
	}
}

// oracleTypeName digs the type out of a recorded CREATE TABLE or cast.
func oracleTypeName(res *pgast.ParseResult) *pgast.TypeName {
	n := res.GetStmts()[0].GetStmt()
	if cs := as[*pgast.CreateStmt](n); cs != nil {
		return as[*pgast.ColumnDef](cs.GetTableElts()[0]).GetTypeName()
	}
	return as[*pgast.TypeCast](as[*pgast.ResTarget](as[*pgast.SelectStmt](n).GetTargetList()[0]).GetVal()).GetTypeName()
}
