package pgparser

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The printers of print_xmljson.go are checked by the tests of
// print_test.go on the common corpus, and here on generated variants aimed
// at them: every XML and SQL/JSON construct in the operand contexts of
// genContexts, and every operand of genOperands in the argument positions
// of the constructs. JSON_TABLE and XMLTABLE, which stand only in FROM,
// are printed as the one FROM item of "SELECT * FROM <item>" until the
// SELECT printer is written.

// Constructs and their argument positions, X standing for the operand in
// parentheses.
var (
	xjOperands = []string{
		"xmlelement(name a)", `xmlelement(name "A b", xmlattributes(a, b AS c, 'x' AS "select"), a, 'x')`,
		"xmlelement(name a, xmlattributes(a.b))", "xmlforest(a, b AS c, 1 + 2 AS d)", "xmlparse(document a)",
		"xmlparse(content a preserve whitespace)", "xmlparse(content a strip whitespace)", "xmlpi(name a)",
		"xmlpi(name a, 'b')", "xmlroot(a, version '1.0')", "xmlroot(a, version no value, standalone no value)",
		"xmlroot(a, version '1', standalone yes)", "xmlroot(a, version 1, standalone no)", "xmlroot(a, version null)",
		`xmlroot(a, version e'\\x')`, "xmlroot(a, version b)", "xmlconcat(a, b)", "xmlconcat(a)", "a IS DOCUMENT",
		"a IS NOT DOCUMENT", "xmlserialize(content a AS text)", "xmlserialize(document a AS varchar(3) indent)",
		"xmlserialize(content a AS pg_catalog.text no indent)", "xmlexists('//a' PASSING a)",
		"xmlexists('//a' PASSING BY REF a BY VALUE)", "xmlexists('//a' PASSING BY VALUE a)",
		"json_object()", "json_object('a': 1, 'b' VALUE 2 FORMAT JSON)", "json_object(key 'a' value 1)",
		"json_object('a': 1 ABSENT ON NULL WITH UNIQUE KEYS RETURNING jsonb)", "json_object('a': 1 NULL ON NULL WITHOUT UNIQUE)",
		"json_object(RETURNING text FORMAT JSON)", "json_object('a': b FORMAT JSON ENCODING utf8)",
		"json_array()", "json_array(1, a FORMAT JSON NULL ON NULL RETURNING jsonb)", "json_array(1 RETURNING varchar(3))",
		"json_arrayagg(a ORDER BY b DESC NULL ON NULL RETURNING jsonb)", "json_arrayagg(a ABSENT ON NULL)",
		"json_arrayagg(a FORMAT JSON) FILTER (WHERE b) OVER (PARTITION BY c)", "json_arrayagg(a) OVER w",
		"json_arrayagg(a ORDER BY b USING < NULLS LAST)", "json_arrayagg(a) OVER (w ORDER BY b ROWS 1 PRECEDING)",
		"json_objectagg(a: b ABSENT ON NULL WITH UNIQUE KEYS RETURNING jsonb)", "json_objectagg(a: b NULL ON NULL)",
		"json_objectagg(a VALUE b FORMAT JSON) FILTER (WHERE c) OVER w", "json_objectagg(a: b RETURNING text FORMAT JSON ENCODING utf8)",
		"json(a)", "json(a FORMAT JSON ENCODING utf8 WITH UNIQUE KEYS)", "json(a WITHOUT UNIQUE)", "json(a WITH UNIQUE)",
		"json_scalar(a)", "json_serialize(a)", "json_serialize(a FORMAT JSON RETURNING bytea FORMAT JSON ENCODING utf16)",
		"json_serialize(a RETURNING text)", "json_exists(a, '$')", "json_exists(a FORMAT JSON, '$.x' PASSING 1 AS x, b AS \"Y\" TRUE ON ERROR)",
		"json_exists(a, '$' UNKNOWN ON ERROR)", "json_exists(a, '$' ERROR ON ERROR)", "json_exists(a, $1 FALSE ON ERROR)",
		"json_query(a, '$' RETURNING jsonb WITH CONDITIONAL WRAPPER OMIT QUOTES ON SCALAR STRING EMPTY ON EMPTY DEFAULT b ON ERROR)",
		"json_query(a, '$' WITHOUT ARRAY WRAPPER KEEP QUOTES EMPTY OBJECT ON ERROR)", "json_query(a, '$' WITH WRAPPER)",
		"json_query(a, '$' WITH UNCONDITIONAL ARRAY WRAPPER NULL ON EMPTY ERROR ON ERROR)", "json_query(a, '$' EMPTY ARRAY ON ERROR)",
		"json_query(a, '$' RETURNING text FORMAT JSON KEEP QUOTES ON SCALAR STRING)", "json_query(a, '$' PASSING 1 AS \"select\")",
		"json_value(a, '$' RETURNING int DEFAULT 0 ON EMPTY NULL ON ERROR)", "json_value(a, '$' ERROR ON ERROR)",
		"json_value(a FORMAT JSON ENCODING utf32, '$' RETURNING int[])", "a IS JSON", "a IS NOT JSON OBJECT",
		"a IS JSON ARRAY WITH UNIQUE KEYS", "a IS JSON SCALAR WITHOUT UNIQUE KEYS", "a IS JSON VALUE", "a IS NOT JSON WITH UNIQUE",
	}
	xjContexts = []string{
		"xmlelement(name a, X)", "xmlelement(name a, xmlattributes(X AS b, X))", "xmlforest(X AS a, X)",
		"xmlparse(content X)", "xmlpi(name a, X)", "xmlroot(X, version '1')", "xmlconcat(X, X)", "X IS DOCUMENT",
		"X IS NOT DOCUMENT", "xmlserialize(content X AS text)", "xmlexists(X PASSING X)", "json_object(X: X)",
		"json_object(X VALUE X FORMAT JSON)", "json_array(X, X FORMAT JSON)", "json_arrayagg(X ORDER BY X)",
		"json_arrayagg(a) FILTER (WHERE X) OVER (PARTITION BY X)", "json_objectagg(X: X)", "json(X)", "json_scalar(X)",
		"json_serialize(X)", "json_exists(X, X PASSING X AS a)", "json_query(X, '$' DEFAULT X ON EMPTY DEFAULT X ON ERROR)",
		"json_value(X FORMAT JSON, '$')", "X IS JSON", "X IS NOT JSON ARRAY",
	}
)

// xjFromItems are JSON_TABLE and XMLTABLE items for "SELECT * FROM <item>".
var xjFromItems = []string{
	"xmltable('/a' PASSING x COLUMNS b int)",
	`xmltable('/a' PASSING BY REF x BY REF COLUMNS b int PATH 'b', c text DEFAULT 'x' NOT NULL, d FOR ORDINALITY, "E" int NULL)`,
	"xmltable(xmlnamespaces('http://x' AS x, DEFAULT 'http://d'), '/a' PASSING x COLUMNS b int PATH 'x:b')",
	`xmltable(xmlnamespaces('u' AS "X y"), '/a' PASSING x COLUMNS b int)`,
	"xmltable(xmlnamespaces(DEFAULT 'http://d'), '/a' PASSING x COLUMNS b int)",
	"xmltable('/a' PASSING x COLUMNS b int) AS t", "xmltable('/a' PASSING x COLUMNS b int) t(c)",
	`xmltable('/a' PASSING x COLUMNS b int) AS "T x"("A", b)`, "LATERAL xmltable('/a' PASSING x COLUMNS b int)",
	"xmltable(x PASSING y COLUMNS b int)", "xmltable($1 PASSING $2 COLUMNS b int)",
	"xmltable(f(x) PASSING (a || b) COLUMNS b int)", "xmltable('/a' PASSING (a IS DOCUMENT) COLUMNS b int)",
	`xmltable('/a' PASSING x COLUMNS "B c" int PATH 'b' || 'c')`,
	"xmltable('/a' PASSING x COLUMNS b int PATH ('b' || 'c') DEFAULT (1 + 2))",
	"xmltable('/a' PASSING x COLUMNS b int, c int[] NOT NULL DEFAULT 1)",
	"xmltable('/a' PASSING x COLUMNS b pg_catalog.int4 PATH 'b' NOT NULL)",
	"xmltable('/a' PASSING x COLUMNS b numeric(10,2), c timestamp with time zone, d xml PATH '.')",
	"json_table(a, '$' COLUMNS (b int))", "json_table(a, '$' AS p COLUMNS (b int))",
	"json_table(a FORMAT JSON, '$' PASSING 1 AS x, c AS y COLUMNS (b int))",
	"json_table(a, '$' COLUMNS (b int PATH '$.b', c text FORMAT JSON, d int EXISTS, e FOR ORDINALITY))",
	"json_table(a, '$' COLUMNS (b int PATH '$.b' NULL ON EMPTY ERROR ON ERROR))",
	"json_table(a, '$' COLUMNS (b jsonb FORMAT JSON PATH '$' WITH WRAPPER KEEP QUOTES EMPTY OBJECT ON EMPTY))",
	"json_table(a, '$' COLUMNS (b jsonb PATH '$' OMIT QUOTES DEFAULT 1 ON EMPTY DEFAULT 2 ON ERROR))",
	"json_table(a, '$' COLUMNS (b int EXISTS PATH '$.b' TRUE ON ERROR))",
	"json_table(a, '$' COLUMNS (b int EXISTS UNKNOWN ON ERROR, c int EXISTS ERROR ON ERROR, d int EXISTS FALSE ON ERROR))",
	"json_table(a, '$' COLUMNS (NESTED PATH '$.x' COLUMNS (b int), NESTED '$.y' AS q COLUMNS (c int)))",
	"json_table(a, '$' COLUMNS (NESTED PATH '$.x' AS n1 COLUMNS (NESTED PATH '$.y' COLUMNS (b int))))",
	"json_table(a, '$' COLUMNS (b int) ERROR ON ERROR)", "json_table(a, '$' COLUMNS (b int) EMPTY ON ERROR)",
	"json_table(a, '$' COLUMNS (b int) EMPTY ARRAY ON ERROR)", "json_table(a, '$' COLUMNS (b int)) AS t",
	`json_table(a, '$' COLUMNS (b int)) AS "T x"("A", b)`, "LATERAL json_table(a, '$' COLUMNS (b int)) t(x)",
	"json_table(a, '$' COLUMNS (b int FORMAT JSON ENCODING utf8))", "json_table(a, '$' COLUMNS (b int WITHOUT WRAPPER))",
	"json_table(a, '$' COLUMNS (b text FORMAT JSON WITH CONDITIONAL WRAPPER))",
	`json_table(a, '$' COLUMNS ("B" int, "select" int, c int DEFAULT 1 + 2 ON EMPTY))`,
	"json_table(a, '$' COLUMNS (b int DEFAULT a IS NULL ON ERROR))", "json_table(a || b, '$' COLUMNS (b int))",
	"json_table(a::jsonb, '$' COLUMNS (b int))", "json_table(a, 'strict $' COLUMNS (b int, c FOR ORDINALITY, d text))",
	"json_table(a FORMAT JSON ENCODING utf8, '$' COLUMNS (b int[] PATH '$'))",
	"json_table(a, '$' COLUMNS (b int KEEP QUOTES, c int OMIT QUOTES ON SCALAR STRING, d int WITH WRAPPER))",
	"json_table(a, '$' COLUMNS (b int EMPTY ON EMPTY, c int NULL ON ERROR))",
	"json_table(a, '$' AS p PASSING (a IS JSON) AS x COLUMNS (b int PATH 'lax $.b'))",
}

func xmlJSONExprs() []string {
	var out []string
	for _, c := range genContexts {
		for _, o := range xjOperands {
			out = append(out, strings.ReplaceAll(c, "X", "("+o+")"))
		}
	}
	for _, c := range xjContexts {
		for _, o := range genOperands {
			out = append(out, strings.ReplaceAll(c, "X", "("+o+")"))
		}
		for _, o := range xjOperands {
			out = append(out, strings.ReplaceAll(c, "X", "("+o+")"))
		}
	}
	return append(out, xjOperands...)
}

// fromItem parses "SELECT <src>" and returns the statement and its one FROM
// item when src is "* FROM <item>" and the item is JSON_TABLE or XMLTABLE.
func fromItem(src string) (*pgast.SelectStmt, pgast.Node) {
	rest, ok := strings.CutPrefix(src, "* FROM ")
	if !ok || rest == "" {
		return nil, nil
	}
	n, err := parseSelect("SELECT " + src)
	if err != nil {
		return nil, nil
	}
	sel := as[*pgast.SelectStmt](n)
	bare := newSelectStmt()
	bare.TargetList, bare.FromClause = sel.GetTargetList(), sel.GetFromClause()
	if len(bare.FromClause) != 1 || compactJSON(bare) != compactJSON(sel) {
		return nil, nil
	}
	switch item := bare.FromClause[0].(type) {
	case *pgast.JsonTable, *pgast.RangeTableFunc:
		return sel, item
	}
	return nil, nil
}

// printFromItem prints a JSON_TABLE or XMLTABLE FROM item.
func printFromItem(n pgast.Node) (string, error) {
	p := &printer{}
	switch n := n.(type) {
	case *pgast.JsonTable:
		p.jsonTable(n)
	case *pgast.RangeTableFunc:
		p.xmlTable(n)
	default:
		p.failNode(n)
	}
	return p.result()
}

// xmlJSONCase is one input of the tests below: an expression, or a FROM
// item with "* FROM " before it.
type xmlJSONCase struct {
	src  string
	tree pgast.Node        // the expression or the FROM item
	sel  *pgast.SelectStmt // the statement of a FROM item
}

// print prints the case as libpg_query deparses "SELECT <src>" without
// "SELECT ".
func (c xmlJSONCase) print() (string, error) {
	if c.sel == nil {
		return printExpr(c.tree)
	}
	s, err := printFromItem(c.tree)
	return "* FROM " + s, err
}

// deparse prints the case with the former deparser.
func (c xmlJSONCase) deparse() (string, error) {
	if c.sel == nil {
		return deparseNode(c.tree)
	}
	s, err := DeparseSelect(c.sel)
	return strings.TrimPrefix(s, "SELECT "), err
}

// xmlJSONCaseOf returns the case of src, or false when src is neither an
// expression nor a JSON_TABLE or XMLTABLE item, or holds a subquery.
func xmlJSONCaseOf(src string) (xmlJSONCase, bool) {
	if e := selectExpr(src); e != nil {
		return xmlJSONCase{src: src, tree: e}, !outOfScope(e)
	}
	sel, item := fromItem(src)
	if item == nil || hasSubquery(item) {
		return xmlJSONCase{}, false
	}
	return xmlJSONCase{src: src, tree: item, sel: sel}, true
}

// hasSubquery reports whether a FROM item holds a subquery, whose printer
// is still a stub.
func hasSubquery(n pgast.Node) bool {
	found := false
	pgast.Inspect(n, func(n pgast.Node) bool {
		if _, ok := n.(*pgast.SelectStmt); ok {
			found = true
		}
		return !found
	})
	return found
}

// xmlJSONCases returns the cases of the generated variants and the FROM
// items, with the count of inputs left out.
func xmlJSONCases() ([]xmlJSONCase, int) {
	var out []xmlJSONCase
	skipped := 0
	srcs := xmlJSONExprs()
	for _, it := range xjFromItems {
		srcs = append(srcs, "* FROM "+it)
	}
	for _, s := range srcs {
		c, ok := xmlJSONCaseOf(s)
		if !ok {
			skipped++
			continue
		}
		out = append(out, c)
	}
	return out, skipped
}

// TestPrintXMLJSONOracle checks the JSON_TABLE and XMLTABLE items of the
// SELECT oracle table, which TestPrintOracle leaves to the SELECT printer.
func TestPrintXMLJSONOracle(t *testing.T) {
	t.Parallel()
	compared := 0
	for _, r := range readOracle(t, "selects.jsonl") {
		if r.Error != "" || r.Deparse == nil {
			continue
		}
		src, ok := strings.CutPrefix(r.SQL, "SELECT ")
		if !ok {
			continue
		}
		c, ok := xmlJSONCaseOf(src)
		if !ok || c.sel == nil {
			continue
		}
		compared++
		got, err := c.print()
		if want := strings.TrimPrefix(*r.Deparse, "SELECT "); err != nil || got != want {
			t.Errorf("print %s:\n got %q (%v)\nwant %q", r.SQL, got, err, want)
		}
	}
	t.Logf("selects.jsonl: %d FROM items compared", compared)
}

func TestPrintXMLJSONLiveOracle(t *testing.T) {
	path := os.Getenv("PGORACLE")
	if path == "" {
		t.Skip("PGORACLE is not set")
	}
	cases, skipped := xmlJSONCases()
	srcs := make([]string, len(cases))
	for i, c := range cases {
		srcs[i] = c.src
	}
	want := runOracle(t, path, srcs)
	compared, mismatches, parseDiffs := 0, 0, 0
	for i, c := range cases {
		got, err := c.print()
		w := want[i]
		switch {
		case strings.HasPrefix(w, "!ERROR"):
			parseDiffs++ // our parser accepts what PostgreSQL rejects
		case strings.HasPrefix(w, "!DEPARSE-ERROR"):
			compared++
			if err == nil {
				mismatches++
				t.Errorf("print %s: %q, want an error (%s)", c.src, got, w)
			}
		default:
			compared++
			if err != nil || got != w {
				mismatches++
				t.Errorf("print %s:\n got %q (%v)\nwant %q", c.src, got, err, w)
			}
		}
	}
	t.Logf("live oracle: %d compared, %d mismatches, %d skipped, %d rejected by PostgreSQL",
		compared, mismatches, skipped, parseDiffs)
}

// formerXMLJSONBug reports whether a case holds a construct the former
// deparser printed otherwise than libpg_query (checked by
// TestPrintXMLJSONLiveOracle on the same cases), those of formerDeparseBug
// and:
//
//   - AT TIME ZONE or AT LOCAL as the argument of IS DOCUMENT, which
//     libpg_query does not parenthesise.
func formerXMLJSONBug(c xmlJSONCase) bool {
	if formerDeparseBug(c.tree) {
		return true
	}
	found := false
	pgast.Inspect(c.tree, func(n pgast.Node) bool {
		if x, ok := n.(*pgast.XmlExpr); ok && x.Op == pgast.IsDocument && len(x.Args) == 1 && classOf(x.Args[0]) == clsZone {
			found = true
		}
		return !found
	})
	return found
}

// sameXMLJSONPrint compares the printer with the former deparser on one
// case and returns a description of the difference, or "".
func sameXMLJSONPrint(c xmlJSONCase) string {
	got, err := c.print()
	old, oldErr := c.deparse()
	switch {
	case (err == nil) != (oldErr == nil):
		return fmt.Sprintf("print %q (%v), deparse %q (%v)", got, err, old, oldErr)
	case err == nil && got != old:
		return fmt.Sprintf("print %q, deparse %q", got, old)
	}
	return ""
}

func TestPrintXMLJSONMatchesDeparse(t *testing.T) {
	t.Parallel()
	cases, skipped := xmlJSONCases()
	compared, known := 0, 0
	for _, c := range cases {
		if formerXMLJSONBug(c) {
			known++
			continue
		}
		compared++
		if d := sameXMLJSONPrint(c); d != "" {
			t.Errorf("%s: %s", c.src, d)
		}
	}
	t.Logf("former deparser: %d compared, %d skipped, %d known former deparser bugs", compared, skipped, known)
}

// FuzzPrintXMLJSONMatchesDeparse checks that the printer and the former
// deparser agree on XML and SQL/JSON expressions and FROM items.
func FuzzPrintXMLJSONMatchesDeparse(f *testing.F) {
	for _, s := range xjOperands {
		f.Add(s)
	}
	for _, it := range xjFromItems {
		f.Add("* FROM " + it)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		c, ok := xmlJSONCaseOf(s)
		if !ok || !hasXMLJSON(c.tree) || formerXMLJSONBug(c) {
			return
		}
		if d := sameXMLJSONPrint(c); d != "" {
			t.Errorf("%q: %s", s, d)
		}
	})
}

// hasXMLJSON reports whether a tree holds an XML or SQL/JSON construct;
// the other expressions are the matter of FuzzPrintMatchesDeparse.
func hasXMLJSON(n pgast.Node) bool {
	found := false
	pgast.Inspect(n, func(n pgast.Node) bool {
		switch n := n.(type) {
		case *pgast.XmlExpr, *pgast.XmlSerialize, *pgast.JsonObjectConstructor, *pgast.JsonArrayConstructor,
			*pgast.JsonArrayQueryConstructor, *pgast.JsonObjectAgg, *pgast.JsonArrayAgg, *pgast.JsonParseExpr,
			*pgast.JsonScalarExpr, *pgast.JsonSerializeExpr, *pgast.JsonFuncExpr, *pgast.JsonIsPredicate,
			*pgast.JsonTable, *pgast.RangeTableFunc:
			found = true
		case *pgast.FuncCall:
			found = isSQLFunc(n, "xmlexists")
		}
		return !found
	})
	return found
}
