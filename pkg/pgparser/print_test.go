package pgparser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The printer is checked three ways: against the deparse that libpg_query
// recorded in the oracle tables, against a live build of tools/pgoracle
// (with PGORACLE set to its path), and against the former deparser on the
// same inputs. Trees with nodes the printer leaves to later work (SELECT,
// XML and SQL/JSON) are counted as skipped.

// outOfScope reports whether a tree holds nodes whose printers are still
// stubs: subqueries, XML and SQL/JSON.
func outOfScope(n pgast.Node) bool {
	found := false
	pgast.Inspect(n, func(n pgast.Node) bool {
		switch n := n.(type) {
		case *pgast.SelectStmt, *pgast.XmlExpr, *pgast.XmlSerialize,
			*pgast.JsonObjectConstructor, *pgast.JsonArrayConstructor, *pgast.JsonArrayQueryConstructor,
			*pgast.JsonObjectAgg, *pgast.JsonArrayAgg, *pgast.JsonParseExpr, *pgast.JsonScalarExpr,
			*pgast.JsonSerializeExpr, *pgast.JsonFuncExpr, *pgast.JsonIsPredicate,
			*pgast.JsonTable, *pgast.RangeTableFunc:
			found = true
		case *pgast.FuncCall:
			if isSQLFunc(n, "xmlexists") {
				found = true
			}
		}
		return !found
	})
	return found
}

// selectExpr parses "SELECT <src>" and returns the expression of its one
// unlabelled target, or nil when src does not parse to that alone.
func selectExpr(src string) pgast.Node {
	n, err := parseSelect("SELECT " + src)
	if err != nil {
		return nil
	}
	sel := as[*pgast.SelectStmt](n)
	tl := sel.GetTargetList()
	bare := newSelectStmt()
	bare.TargetList = tl
	if len(tl) != 1 || compactJSON(bare) != compactJSON(sel) {
		return nil // FROM, WHERE and the other clauses are not an expression
	}
	rt := as[*pgast.ResTarget](tl[0])
	if rt == nil || rt.GetName() != "" {
		return nil
	}
	return rt.GetVal()
}

func TestPrintOracle(t *testing.T) {
	t.Parallel()
	var compared, skipped, errs int
	for _, r := range readOracle(t, "exprs.jsonl") {
		if r.Error != "" || (r.Deparse == nil && r.DeparseError == "") {
			continue
		}
		e := selectExpr(r.Expr)
		if e == nil {
			continue // a label or a list, or a parser failure TestExprOracle reports
		}
		if outOfScope(e) {
			skipped++
			continue
		}
		got, err := printExpr(e)
		if r.DeparseError != "" && !strings.HasPrefix(r.DeparseError, "!DEPARSE-ERROR") {
			// gen.py takes a deparse that starts with "!" (a prefix
			// operator) for an error.
			dep := r.DeparseError
			r.Deparse, r.DeparseError = &dep, ""
		}
		if r.DeparseError != "" {
			errs++
			if err == nil {
				t.Errorf("print %s: %q, want an error (%s)", r.Expr, got, r.DeparseError)
			}
			continue
		}
		compared++
		if err != nil {
			t.Errorf("print %s: %v", r.Expr, err)
		} else if got != *r.Deparse {
			t.Errorf("print %s:\n got %s\nwant %s", r.Expr, got, *r.Deparse)
		}
	}
	for _, r := range readOracle(t, "selects.jsonl") {
		if r.Error != "" || r.Deparse == nil {
			continue
		}
		n, err := parseSelect(r.SQL)
		if err != nil {
			continue // TestSelectOracle reports it
		}
		got, err := printSelect(as[*pgast.SelectStmt](n))
		switch {
		case errors.Is(err, errNotPrintable):
			skipped++ // a node whose printer is still a stub
		case err != nil:
			t.Errorf("print %s: %v", r.SQL, err)
		case got != *r.Deparse:
			t.Errorf("print %s:\n got %s\nwant %s", r.SQL, got, *r.Deparse)
		default:
			compared++
		}
	}
	t.Logf("exprs.jsonl and selects.jsonl: %d compared, %d errors expected, %d skipped", compared, errs, skipped)
}

// printCorpus returns the expressions the live and differential tests
// print: the oracle tables, the hand-written edge cases, the seeds and
// cached corpus of FuzzExpr, and generated variants aimed at the
// parenthesisation model and the joining rules.
func printCorpus(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range readOracle(t, "exprs.jsonl") {
		out = append(out, r.Expr)
	}
	if b, err := os.ReadFile("../../tools/pgoracle/tables/edge_exprs.txt"); err == nil {
		out = append(out, strings.Split(string(b), "\n")...)
	} else {
		t.Fatal(err)
	}
	out = append(out, fuzzExprSeeds...)
	out = append(out, fuzzCache(t, "FuzzExpr")...)
	out = append(out, fuzzCache(t, "FuzzPrintMatchesDeparse")...)
	out = append(out, generatedExprs()...)
	seen := map[string]bool{}
	uniq := out[:0]
	for _, s := range out {
		if s == "" || seen[s] || !utf8.ValidString(s) || strings.ContainsAny(s, "\n\r\t\x00") {
			continue
		}
		seen[s] = true
		uniq = append(uniq, s)
	}
	return uniq
}

// fuzzExprSeeds are the seeds of FuzzExpr in gram_expr_test.go.
var fuzzExprSeeds = []string{
	"1", "a.b[1:2]", "f(x ORDER BY y) FILTER (WHERE z) OVER (w ROWS 1 PRECEDING)",
	"CASE WHEN a THEN b ELSE c END", "x::numeric(10,2)[]", "(SELECT 1 UNION SELECT 2)",
	"interval '1' day to second(3)", "x IN (1, (2), (SELECT 3))", "NOT a IS NOT NULL AND b",
	"* FROM (a JOIN b USING (c)) j, LATERAL f(x) WITH ORDINALITY", "trim(both 'x' from y)",
}

// fuzzCache reads the inputs the fuzzer of the named target cached in
// GOCACHE, when there are any.
func fuzzCache(t *testing.T, target string) []string {
	t.Helper()
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		return nil
	}
	dir := filepath.Join(strings.TrimSpace(string(cache)), "fuzz", "github.com", "coffee-realist", "pg-diagram", "pkg", "pgparser", target)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "string("); ok {
				if s, err := strconv.Unquote(strings.TrimSuffix(v, ")")); err == nil {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// Operands and contexts of the generated variants: every operand in every
// context, X standing for the operand in parentheses.
var (
	genOperands = []string{
		"a+b", "-a", "a IS NULL", "a IS NOT NULL", "a IS TRUE", "a IS NOT UNKNOWN", "NOT a", "a AND b", "a OR b",
		"a::int", "a COLLATE \"C\"", "1.5", "-1", "-1.5", "1", "1e5", "'s'", "'a\\b'", "NULL", "true", "f(a)",
		"a IN (1)", "a NOT IN (1, 2)", "a BETWEEN 1 AND 2", "a NOT BETWEEN SYMMETRIC 1 AND 2", "a LIKE 'x'",
		"a NOT ILIKE 'x'", "a SIMILAR TO 'x' ESCAPE '#'", "a LIKE 'x' ESCAPE '#'", "a IS DISTINCT FROM b",
		"a IS NOT DISTINCT FROM b", "a = ANY(b)", "a < ALL(b)", "a ~~ ANY(b)", "a AT TIME ZONE 'z'", "a AT LOCAL",
		"extract(year from a)", "ROW(1,2)", "(1,2)", "ARRAY[1]", "ARRAY[[1],[2]]", "CASE WHEN a THEN b END",
		"CASE a WHEN 1 THEN b ELSE c END", "(a).b", "a[1]", "a[1:2]", "$1", "current_date", "localtime(2)",
		"coalesce(a,b)", "greatest(a,b)", "nullif(a,b)", "a.b", "x'1F'", "b'1'", "a = b", "a OPERATOR(pg_catalog.+) b",
		"'1 day'::interval", "interval '1' day to second(2)", "'t'::boolean", "N'x'", "'x'::text::int",
		"a IS NORMALIZED", "a IS NOT NFC NORMALIZED", "normalize(a, nfd)", "trim(a)", "trim(leading 'x' from a)",
		"trim(a, 'x', 'y')", "position(a in b)", "substring(a from 1 for 2)", "substring(a for 2)",
		"substring(a similar 'x' escape '#')", "overlay(a placing b from 1)", "overlay(a placing b from 1 for 2)",
		"collation for (a)", "system_user", "(a,b) overlaps (c,d)", "count(*)", "count(DISTINCT a)",
		"string_agg(a, ',' ORDER BY b DESC NULLS LAST)", "f(a ORDER BY b USING > NULLS FIRST)",
		"percentile_cont(0.5) WITHIN GROUP (ORDER BY a)", "sum(a) FILTER (WHERE b) OVER w",
		"sum(a) OVER (PARTITION BY b ORDER BY c ROWS BETWEEN 1 PRECEDING AND CURRENT ROW EXCLUDE TIES)",
		"f(VARIADIC a)", "f(a => 1)", "left(a, 1)", "pg_catalog.overlay(a, b, c, d)", "a::timestamp(3) with time zone",
		"a::pg_catalog.interval(7168, 2)", "a::setof int[]", "a::bit varying(3)", "a::char", "a::float(10)",
		"a::double precision[]", "a::numeric(10,2)", "a::\"interval\"", "a::foo.bar(1, 'x')", "GROUPING(a)", "DEFAULT",
		"a ->> 'b'", "|/ a", "a !~~* b", "a.*", "\"A\".\"b c\"",
	}
	genContexts = []string{
		"X", "X + z", "z * X", "- X", "X IS NULL", "X IS NOT TRUE", "NOT X", "X AND z", "z AND X", "X OR z",
		"z OR X", "X::int", "X COLLATE \"C\"", "(X).f", "(X)[1]", "X IN (z)", "z IN (X, w)", "X BETWEEN z AND w",
		"z NOT BETWEEN X AND w", "X LIKE z", "z ILIKE X", "X SIMILAR TO z", "z NOT SIMILAR TO X ESCAPE w",
		"X IS DISTINCT FROM z", "z IS DISTINCT FROM X", "X IS NOT DISTINCT FROM z", "X = ANY(z)", "z = ANY(X)",
		"X <> ALL(z)", "X AT TIME ZONE z", "z AT TIME ZONE X", "X AT LOCAL", "extract(year from X)", "f(X, w)",
		"f(a => X)", "nullif(X, z)", "coalesce(X, z)", "CASE X WHEN X THEN X ELSE X END", "CASE WHEN X THEN X END",
		"ARRAY[X, z]", "ROW(X)", "(X, z)", "position(X in z)", "position(z in X)", "substring(X from z for w)",
		"trim(both X from z)", "trim(X)", "overlay(X placing z from w for v)", "normalize(X)", "X IS NORMALIZED",
		"collation for (X)", "f(z ORDER BY X DESC)", "f(z) FILTER (WHERE X)", "f() OVER (PARTITION BY X ORDER BY X)",
		"f() OVER (ORDER BY z ROWS BETWEEN X PRECEDING AND X FOLLOWING)", "z[X]", "z[X:X]", "z OPERATOR(pg_catalog.-) X",
		"(X, z) overlaps (w, v)", "greatest(X)",
	}
)

// Types and their contexts: the forms of gram_type in casts, typed literals
// and the like, T standing for the type; and calls in a few contexts.
var (
	genTypes = []string{
		"int", "integer", "smallint", "bigint", "int4", "pg_catalog.int8", "real", "float", "float(3)", "float(40)",
		"double precision", "decimal", "dec(5)", "numeric(10, 2)", "numeric(a)", "boolean", "bool", "char", "character(3)",
		"nchar", "national character varying(2)", "varchar", "char varying(5)", "bpchar", "pg_catalog.bpchar",
		"text", "pg_catalog.text", `"char"`, "bit", "bit(3)", "bit varying", "bit varying(2)", "varbit", "json", "jsonb",
		"time", "time(2)", "time with time zone", "time(1) without time zone", "timetz", "timestamp", "timestamp(0)",
		"timestamp(3) with time zone", "timestamptz", "pg_catalog.timestamptz(2)", "interval", "interval(2)",
		"interval year", "interval month", "interval day", "interval hour", "interval minute", "interval second(1)",
		"interval year to month", "interval day to hour", "interval day to minute", "interval day to second(3)",
		"interval hour to minute", "interval hour to second", "interval minute to second(0)",
		"pg_catalog.interval(1, 3)", "pg_catalog.interval(32767)", "pg_catalog.interval(2, 3, 4)", "pg_catalog.interval(a)",
		"pg_catalog.interval(32767, a)", `"interval"`, `"Foo"`, "a.b", "a.b.c", `"select"`, `pg_catalog."select"`,
		`pg_catalog."Bit"`, `a."left"`, "mytype(1, 'a')", "int[]", "int[3]", "int[][]", "int array", "int array[2]",
		"text[3][4]", "varchar(3)[2]", "timestamp with time zone[]", "a.b%TYPE", "a%TYPE", "setof int", "setof a.b%TYPE",
		"pg_catalog.bool", "pg_catalog.bool[]", "pg_catalog.float4(5)", "t(1, a+1, 2)", "t(a+1, b+1)", "numeric(1+2)",
		"t(f(1))", "t(-1)", "t($1)", "t(a.*)", "t(x IS NULL)", "pg_catalog.timetz(1+2)", "pg_catalog.timestamptz(a.b)",
		"pg_catalog.timetz(1, 2)", "pg_catalog.numeric(1, a+1, 2)",
	}
	genTypeContexts = []string{
		"x::T", "'t'::T", "'f'::T", "1::T", "-1::T", "1.5::T", "NULL::T", `'a\b'::T`, "CAST(x AS T)", "(x::T)[1]",
		"(x::T).f", "x::T::text", "-x::T", "x::T IS NULL", `x::T COLLATE "C"`,
	}
	genLiteralTypes = []string{
		"int", "bigint", "boolean", "char", "char(3)", "varchar(3)", "bit", "bit varying", "numeric(10,2)",
		"double precision", "real", "float", "name", "public.mytype", `"char"`, "date", "time", "time(2)",
		"time with time zone", "timestamp(3)", "timestamp with time zone", "timestamptz", "interval", "interval(2)",
		"json", "f(1)", "numeric(10, 2)", "national character varying",
	}
	genFuncs = []string{
		"f()", "f(*)", "count(*) FILTER (WHERE x)", "f(DISTINCT x, y ORDER BY y)", "f(x ORDER BY y USING <)",
		"f(x ORDER BY y USING OPERATOR(pg_catalog.<) NULLS LAST)", "f(x ORDER BY y ASC NULLS FIRST, z DESC)",
		"f(VARIADIC x)", "f(x, VARIADIC y)", `f(a => x, "B" => y)`, "a.b.f(x)", `"F"(x)`, `pg_catalog."select"(x)`,
		"left(x, 1)", "right(x, 1)", "current_schema()", "substring(x, 1)", "overlay(x, 'a', 1)", "pg_catalog.overlay(a, b, c, d)",
		"pg_catalog.overlay(a, b, c)", "pg_catalog.overlay(a, b, c, d) OVER w", "pg_catalog.extract(a, b)",
		"pg_catalog.timezone(a, b)", "pg_catalog.btrim(a)", "pg_catalog.position(a, b)", "pg_catalog.is_normalized(a)",
		"pg_catalog.pg_collation_for(a)", "pg_catalog.system_user()", "pg_catalog.like_escape(a, b)",
		"pg_catalog.similar_to_escape(a)", "percentile_cont(0.5) WITHIN GROUP (ORDER BY x DESC)",
		"max(x) WITHIN GROUP (ORDER BY y) FILTER (WHERE z)", "sum(x) OVER w", "sum(x) OVER (w)", "sum(x) OVER ()",
		"sum(x) OVER (w ORDER BY y)", "sum(x) OVER (PARTITION BY a, b)", "sum(x) OVER (PARTITION BY a ORDER BY b)",
		"sum(x) OVER (ROWS UNBOUNDED PRECEDING)", "sum(x) OVER (ROWS 3 PRECEDING)", "sum(x) OVER (RANGE CURRENT ROW)",
		"sum(x) OVER (GROUPS 2 PRECEDING EXCLUDE GROUP)", "sum(x) OVER (RANGE BETWEEN CURRENT ROW AND 2 FOLLOWING)",
		"sum(x) OVER (ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE CURRENT ROW)",
		"sum(x) OVER (ROWS BETWEEN 1 FOLLOWING AND 2 FOLLOWING)", "sum(x) OVER (ROWS CURRENT ROW EXCLUDE NO OTHERS)",
		"sum(x) OVER (ORDER BY y RANGE BETWEEN '1 day'::interval PRECEDING AND CURRENT ROW EXCLUDE TIES)",
		"sum(x) OVER (PARTITION BY a IS NORMALIZED ORDER BY b IS NORMALIZED ROWS BETWEEN c IS NORMALIZED PRECEDING AND CURRENT ROW)",
		"f() OVER (ORDER BY a IS NORMALIZED)", "f() OVER (PARTITION BY a IS NORMALIZED)",
		"f(x ORDER BY y IS NORMALIZED NULLS FIRST)", "f(x) FILTER (WHERE y IS NORMALIZED) OVER (ORDER BY z)",
		"extract(epoch from x)", "extract('hour' from x)", `extract("Year" from x)`, "x AT TIME ZONE 'UTC' AT LOCAL",
		"normalize(x)", "normalize(x, nfkc)", "x IS NFKD NORMALIZED", "x IS NOT NORMALIZED", "trim(trailing from x)",
		"trim(leading x, y)", "trim(from x, y, z)", "substring(x for 2 from 1)", "substring(x from 1)",
		"position(a || b in c)", "collation for (x)", "system_user", "row(a, b) overlaps row(c, d)",
		"TREAT(x AS text)", "TREAT(x AS a.b)", "GROUPING(a, b)", "MERGE_ACTION()", "CURRENT_TIME(3)", "LOCALTIMESTAMP(0)",
		"CURRENT_ROLE", "USER", "CURRENT_CATALOG", "CURRENT_SCHEMA", "SESSION_USER", "CURRENT_USER",
	}
)

func generatedExprs() []string {
	var out []string
	for _, c := range genContexts {
		for _, o := range genOperands {
			out = append(out, strings.ReplaceAll(c, "X", "("+o+")"))
		}
	}
	for _, c := range genTypeContexts {
		for _, ty := range genTypes {
			out = append(out, strings.ReplaceAll(c, "T", ty))
		}
	}
	for _, ty := range genLiteralTypes {
		out = append(out, ty+" 'x'", ty+" '1'", ty+" $1")
	}
	for _, f := range genFuncs {
		out = append(out, f, f+" + 1", "-"+f, "("+f+")::int", "("+f+").f", "("+f+")[1]", f+" IS NULL")
	}
	return out
}

// runOracle runs pgoracle expr on the expressions and returns its output
// for each: the deparse, or a line starting with "!".
func runOracle(t *testing.T, path string, exprs []string) []string {
	t.Helper()
	cmd := exec.Command(path, "expr")
	cmd.Stdin = strings.NewReader(strings.Join(exprs, "\n") + "\n")
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("pgoracle: %v", err)
	}
	// A deparse may hold newlines (of string constants), so the records
	// are found by the input that starts each of them.
	out := string(b)
	res := make([]string, len(exprs))
	pos := 0
	for i, e := range exprs {
		prefix := e + "\t"
		if !strings.HasPrefix(out[pos:], prefix) {
			t.Fatalf("pgoracle output out of step at %q", e)
		}
		pos += len(prefix)
		end := len(out)
		if i+1 < len(exprs) {
			if j := strings.Index(out[pos:], "\n"+exprs[i+1]+"\t"); j >= 0 {
				end = pos + j
			}
		}
		res[i] = strings.TrimSuffix(out[pos:end], "\n")
		pos = end + 1
	}
	return res
}

func TestPrintLiveOracle(t *testing.T) {
	path := os.Getenv("PGORACLE")
	if path == "" {
		t.Skip("PGORACLE is not set")
	}
	var exprs []string
	var trees []pgast.Node
	skipped := 0
	for _, s := range printCorpus(t) {
		e := selectExpr(s)
		if e == nil {
			continue
		}
		if outOfScope(e) {
			skipped++
			continue
		}
		exprs = append(exprs, s)
		trees = append(trees, e)
	}
	want := runOracle(t, path, exprs)
	compared, mismatches, parseDiffs := 0, 0, 0
	for i, s := range exprs {
		got, err := printExpr(trees[i])
		w := want[i]
		switch {
		case strings.HasPrefix(w, "!ERROR"):
			parseDiffs++ // our parser accepts what PostgreSQL rejects: not the printer's matter
			continue
		case strings.HasPrefix(w, "!DEPARSE-ERROR"):
			compared++
			if err == nil {
				mismatches++
				t.Errorf("print %s: %q, want an error (%s)", s, got, w)
			}
		default:
			compared++
			if err != nil || got != w {
				mismatches++
				t.Errorf("print %s:\n got %q (%v)\nwant %q", s, got, err, w)
			}
		}
	}
	t.Logf("live oracle: %d compared, %d mismatches, %d skipped out of scope, %d rejected by PostgreSQL",
		compared, mismatches, skipped, parseDiffs)
}

// samePrint compares printExpr with the former deparser on one tree and
// returns a description of the difference, or "".
func samePrint(e pgast.Node) string {
	got, err := printExpr(e)
	old, oldErr := deparseNode(e)
	switch {
	case (err == nil) != (oldErr == nil):
		return fmt.Sprintf("print %q (%v), deparse %q (%v)", got, err, old, oldErr)
	case err == nil && got != old:
		return fmt.Sprintf("print %q, deparse %q", got, old)
	}
	return ""
}

// formerDeparseBug reports whether a tree holds a construct the former
// deparser printed otherwise than libpg_query (checked by
// TestPrintLiveOracle on the same corpus):
//
//   - TRIM with more than two arguments, which libpg_query prints as
//     TRIM (BOTH  FROM x) without the other arguments;
//   - a CASE operand or last result that ends in the blank of IS NORMALIZED
//     or OVERLAPS, which libpg_query drops before WHEN and END;
//   - INTERVAL modifiers that are not integer constants, which libpg_query
//     fails on, or a precision after a mask that names no fields, which it
//     prints;
//   - other type modifiers than constants, column references and
//     parameters, which libpg_query leaves out (and fails on for time and
//     timestamp with time zone, as on column references there).
func formerDeparseBug(e pgast.Node) bool {
	found := false
	pgast.Inspect(e, func(n pgast.Node) bool {
		switch n := n.(type) {
		case *pgast.FuncCall:
			if (isSQLFunc(n, "btrim") || isSQLFunc(n, "ltrim") || isSQLFunc(n, "rtrim")) && len(n.Args) > 2 {
				found = true
			}
		case *pgast.TypeName:
			for _, m := range n.Typmods {
				switch m.(type) {
				case *pgast.A_Const:
				case *pgast.ColumnRef, *pgast.ParamRef:
					if hasName(n.Names, "pg_catalog", "timetz") || hasName(n.Names, "pg_catalog", "timestamptz") {
						found = true
					}
				default:
					found = true
				}
			}
			if hasName(n.Names, "pg_catalog", "interval") && len(n.Typmods) > 0 {
				var vals []int32
				for _, m := range n.Typmods[:min(len(n.Typmods), 2)] {
					if i := as[*pgast.A_Const](m).GetIval(); i != nil {
						vals = append(vals, i.Ival)
					} else {
						found = true
					}
				}
				if len(vals) == 2 && len(n.Typmods) == 2 && vals[0] != pgast.IntervalFull && intervalFields[vals[0]] == "" {
					found = true
				}
			}
		case *pgast.CaseExpr:
			last := n.Defresult
			if last == nil && len(n.Args) > 0 {
				if w, ok := n.Args[len(n.Args)-1].(*pgast.CaseWhen); ok && w != nil {
					last = w.Result
				}
			}
			if endsInBlank(n.Arg) || endsInBlank(last) {
				found = true
			}
		}
		return !found
	})
	return found
}

// endsInBlank reports whether the print of n ends in an empty operand.
func endsInBlank(n pgast.Node) bool {
	if n == nil {
		return false
	}
	p := &printer{}
	p.expr(n)
	last := len(p.toks) - 1
	return last >= 0 && p.toks[last] == printToken{}
}

func TestPrintMatchesDeparse(t *testing.T) {
	t.Parallel()
	compared, skipped, known := 0, 0, 0
	for _, s := range printCorpus(t) {
		e := selectExpr(s)
		if e == nil {
			continue
		}
		if outOfScope(e) {
			skipped++
			continue
		}
		if formerDeparseBug(e) {
			known++
			continue
		}
		compared++
		if d := samePrint(e); d != "" {
			t.Errorf("%s: %s", s, d)
		}
	}
	t.Logf("former deparser: %d compared, %d skipped out of scope, %d known former deparser bugs", compared, skipped, known)
}

// TestPrintDepth checks that trees nested deeper than maxPrintDepth fail
// with errPrintDepth, at the depth the former deparser failed.
func TestPrintDepth(t *testing.T) {
	t.Parallel()
	leaf := func() pgast.Node { return &pgast.ColumnRef{Fields: []pgast.Node{makeString("x")}} }
	tests := []struct {
		name string
		wrap func(pgast.Node) pgast.Node
		ok   int // the deepest nesting that prints
	}{
		{"not", func(n pgast.Node) pgast.Node {
			return &pgast.BoolExpr{Boolop: pgast.NotExpr, Args: []pgast.Node{n}}
		}, maxPrintDepth - 2},
		{"array", func(n pgast.Node) pgast.Node {
			return &pgast.A_ArrayExpr{Elements: []pgast.Node{n}}
		}, maxPrintDepth/2 - 1},
		{"indirection", func(n pgast.Node) pgast.Node {
			return &pgast.A_Indirection{Arg: n, Indirection: []pgast.Node{makeString("f")}}
		}, maxPrintDepth/2 - 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := leaf()
			for range tt.ok {
				n = tt.wrap(n)
			}
			if _, err := printExpr(n); err != nil {
				t.Errorf("depth %d: %v", tt.ok, err)
			}
			if _, err := printExpr(tt.wrap(n)); !errors.Is(err, errPrintDepth) {
				t.Errorf("depth %d: %v, want errPrintDepth", tt.ok+1, err)
			}
		})
	}
}

// TestPrintRender checks the joining rules of the renderer on token
// streams of their own.
func TestPrintRender(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func(p *printer)
		want  string
	}{
		{"words", func(p *printer) { p.words("a", "IS", "NULL") }, "a IS NULL"},
		{"call", func(p *printer) {
			p.word("f")
			p.call()
			p.word("a")
			p.comma()
			p.word("b")
			p.close()
		}, "f(a, b)"},
		{"open after keyword", func(p *printer) { p.words("x", "IN"); p.open(); p.word("1"); p.close() }, "x IN (1)"},
		{"glued", func(p *printer) { p.word("x"); p.glued("::"); p.word("int") }, "x::int"},
		{"blank", func(p *printer) { p.words("BOTH"); p.blank(); p.words("FROM", "x") }, "BOTH  FROM x"},
		{"blank before close", func(p *printer) { p.word("NORMALIZED"); p.blank(); p.close() }, "NORMALIZED )"},
		{"trim", func(p *printer) { p.word("a"); p.blank(); p.trim(); p.word("AND") }, "a AND"},
		{"trailing blank", func(p *printer) { p.word("a"); p.blank() }, "a"},
		{"stick", func(p *printer) { p.words("USING", ">"); p.stick(); p.words("NULLS", "LAST") }, "USING >NULLS LAST"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &printer{}
			tt.build(p)
			if got := render(p.toks); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// FuzzPrintMatchesDeparse checks that the printer and the former deparser
// agree on every expression that parses and that the printer covers.
func FuzzPrintMatchesDeparse(f *testing.F) {
	for _, s := range fuzzExprSeeds {
		f.Add(s)
	}
	for _, o := range genOperands {
		f.Add(o)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		e := selectExpr(s)
		if e == nil || outOfScope(e) || formerDeparseBug(e) {
			return
		}
		if d := samePrint(e); d != "" {
			t.Errorf("%q: %s", s, d)
		}
	})
}
