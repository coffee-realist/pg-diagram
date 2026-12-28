package pgparser

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The tables in testdata/parser/ast record what libpg_query makes of each
// expression ("SELECT <expr>") and each SELECT statement: the parse tree as
// pgast.ParseToJSON prints it, or the error, and for expressions the
// deparse of tools/pgoracle (pgoracle expr). Locations are compared only
// with SQLDUMP_LOCATIONS=1 in the environment.

// oracleRecord is one line of exprs.jsonl or selects.jsonl.
type oracleRecord struct {
	Expr         string          `json:"expr"`
	SQL          string          `json:"sql"`
	Tree         json.RawMessage `json:"tree"`
	Error        string          `json:"error"`
	Deparse      *string         `json:"deparse"`
	DeparseError string          `json:"deparse_error"`
}

func readOracle(t *testing.T, name string) []oracleRecord {
	t.Helper()
	f, err := os.Open("../../testdata/parser/ast/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var recs []oracleRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var r oracleRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(recs) < 100 {
		t.Fatalf("only %d records in %s", len(recs), name)
	}
	return recs
}

// parseSelect parses src, which must be one SELECT statement, with the
// expression grammar alone (statement() belongs to gram_stmt.go).
func parseSelect(src string) (pgast.Node, error) {
	toks, serr := tokenize(src)
	if serr != nil {
		return nil, serr
	}
	g := &gram{src: src, toks: toks}
	n, err := g.selectStmt()
	if err != nil {
		return nil, err
	}
	g.acceptSelf(";")
	if !g.atEOF() {
		return nil, g.syntaxError()
	}
	return n, nil
}

// oracleStmt decodes the first statement of a recorded parse tree.
func oracleStmt(t *testing.T, tree json.RawMessage) pgast.Node {
	t.Helper()
	res := decodeTree(t, tree)
	if len(res.GetStmts()) != 1 {
		t.Fatalf("oracle tree has %d statements", len(res.GetStmts()))
	}
	return res.GetStmts()[0].GetStmt()
}

// checkTree compares the parse of src with the recorded tree or error.
func checkTree(t *testing.T, src string, r oracleRecord) pgast.Node {
	t.Helper()
	got, err := parseSelect(src)
	if r.Error != "" {
		if err == nil {
			t.Errorf("%s: parsed, want error %q:\n%s", src, r.Error, compactJSON(got))
		}
		return nil
	}
	if err != nil {
		t.Errorf("%s: %v", src, err)
		return nil
	}
	want := oracleStmt(t, r.Tree)
	if os.Getenv("SQLDUMP_LOCATIONS") == "" {
		clearLocations(got)
		clearLocations(want)
	}
	if compactJSON(got) != compactJSON(want) {
		t.Errorf("%s: tree differs\n got %s\nwant %s", src, compactJSON(got), compactJSON(want))
	}
	return want
}

func TestExprOracle(t *testing.T) {
	t.Parallel()
	for _, r := range readOracle(t, "exprs.jsonl") {
		want := checkTree(t, "SELECT "+r.Expr, r)
		if want == nil || r.Deparse == nil {
			continue
		}
		rt := as[*pgast.ResTarget](as[*pgast.SelectStmt](want).GetTargetList()[0])
		if rt.GetName() != "" {
			continue // a column label, not part of the expression
		}
		val := rt.GetVal()
		got, err := printExpr(val)
		if err != nil {
			t.Errorf("deparse %s: %v", r.Expr, err)
			continue
		}
		if got != *r.Deparse {
			t.Errorf("deparse %s:\n got %s\nwant %s", r.Expr, got, *r.Deparse)
		}
	}
}

func TestSelectOracle(t *testing.T) {
	t.Parallel()
	for _, r := range readOracle(t, "selects.jsonl") {
		want := checkTree(t, r.SQL, r)
		if want == nil || r.Deparse == nil {
			continue
		}
		got, err := printSelect(as[*pgast.SelectStmt](want))
		if err != nil {
			t.Errorf("deparse %s: %v", r.SQL, err)
			continue
		}
		if got != *r.Deparse {
			t.Errorf("deparse %s:\n got %s\nwant %s", r.SQL, got, *r.Deparse)
		}
	}
}

// TestExprDepth checks that deeply nested input fails cleanly instead of
// exhausting the stack.
func TestExprDepth(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"parens", "SELECT " + strings.Repeat("(", 5000) + "1" + strings.Repeat(")", 5000)},
		{"not", "SELECT " + strings.Repeat("NOT ", 5000) + "true"},
		{"minus", "SELECT " + strings.Repeat("- ", 5000) + "1"},
		{"arrays", "SELECT ARRAY" + strings.Repeat("[", 5000) + "1" + strings.Repeat("]", 5000)},
		{"subqueries", "SELECT " + strings.Repeat("(SELECT ", 3000) + "1" + strings.Repeat(")", 3000)},
		{"from", "SELECT * FROM " + strings.Repeat("(", 5000) + "t" + strings.Repeat(")", 5000)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseSelect(tt.src); err == nil {
				t.Error("parsed, want a depth error")
			}
		})
	}
}

// TestExprLinear parses and deparses long inputs of the shapes that could
// make a parser quadratic: long operator chains, repeated retries of a
// typed literal and parentheses that are decided late. A linear parser
// takes milliseconds; the bound only catches runaway cases.
func TestExprLinear(t *testing.T) {
	t.Parallel()
	nested := "1"
	for range 900 {
		nested = "((SELECT " + nested + ") + 1)"
	}
	tests := []struct {
		name string
		src  string
	}{
		{"sum", "SELECT 1" + strings.Repeat(" + 1", 200000)},
		{"and", "SELECT a" + strings.Repeat(" AND a", 200000)},
		{"is null", "SELECT a" + strings.Repeat(" IS NULL", 200000)},
		{"list", "SELECT " + strings.Repeat("f(x, 'a'::text), ", 50000) + "1"},
		{"typed literals", "SELECT " + strings.Repeat("numeric(", 900) + "1" + strings.Repeat(")", 900)},
		{"late parens", "SELECT " + nested},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			if n, err := parseSelect(tt.src); err == nil {
				// Trees deeper than maxPrintDepth fail to deparse, which
				// is the bound working.
				for _, rt := range as[*pgast.SelectStmt](n).GetTargetList() {
					_, _ = printExpr(as[*pgast.ResTarget](rt).GetVal())
				}
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

// FuzzExpr checks that no input makes the parser or the deparser panic,
// that what parses deparses to text that parses again, and that the
// statement deparses to text that parses to a tree printing the same. The
// exceptions are the deparses that libpg_query itself leaves unparsable: a
// type modifier printed as an empty slot and a function dropped from FROM.
func FuzzExpr(f *testing.F) {
	for _, s := range fuzzExprSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return // dumps are UTF-8; E'' strings must be
		}
		n, err := parseSelect("SELECT " + s)
		if err != nil {
			return
		}
		sel := as[*pgast.SelectStmt](n)
		whole, err := printSelect(sel)
		if err != nil || strings.Contains(whole, "?") {
			return // $0 prints as ?, as libpg_query prints it, which reads as an operator
		}
		// The deparse of the statement parses again, to a tree that prints
		// the same.
		if again, err := parseSelect(whole); err != nil {
			if !hasOddTypmod(sel) && !hasDroppedFromFunction(sel) &&
				!strings.Contains(err.Error(), "stack depth limit exceeded") {
				t.Errorf("%q deparses to %q, which does not parse: %v", s, whole, err)
			}
		} else if twice, err := printSelect(as[*pgast.SelectStmt](again)); err != nil || twice != whole {
			t.Errorf("%q deparses to %q, which deparses to %q (%v)", s, whole, twice, err)
		}
		for _, rt := range sel.GetTargetList() {
			out, err := printExpr(as[*pgast.ResTarget](rt).GetVal())
			if err != nil || strings.Contains(out, "?") {
				continue // $0 prints as ?, as libpg_query prints it
			}
			// The deparser puts parentheses around nested prefix operators,
			// which cost nesting of their own: a deep enough input stays
			// within maxParseDepth while its deparse does not.
			if _, err := parseSelect("SELECT " + out); err != nil && !strings.Contains(err.Error(), "stack depth limit exceeded") && !hasOddTypmod(rt) {
				t.Errorf("%q deparses to %q, which does not parse: %v", s, out, err)
			}
		}
	})
}

// hasDroppedFromFunction reports whether a FROM clause holds a function
// that libpg_query prints as nothing (see fromFunction), which leaves the
// deparse unparsable.
func hasDroppedFromFunction(n pgast.Node) bool {
	found := false
	pgast.Inspect(n, func(n pgast.Node) bool {
		if rf, ok := n.(*pgast.RangeFunction); ok {
			for _, f := range rf.Functions {
				if fn, _, ok := funcPair(f); ok && !fromFunction(fn) {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// hasOddTypmod reports whether a tree holds a type modifier other than a
// constant, a column reference or a parameter. libpg_query prints such a
// modifier as an empty slot ("t()"), which does not parse again; PostgreSQL
// rejects such modifiers in a type anyway.
func hasOddTypmod(n pgast.Node) bool {
	found := false
	pgast.Inspect(n, func(n pgast.Node) bool {
		if tn, ok := n.(*pgast.TypeName); ok {
			for _, m := range tn.Typmods {
				switch m.(type) {
				case *pgast.A_Const, *pgast.ColumnRef, *pgast.ParamRef:
				default:
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// TestBitStringQuotes checks that a quote ends a bit string, as in
// PostgreSQL: a doubled quote is not one quote there, so the next quote
// starts another string, which may not follow. A bit string continued on
// the next line is one constant, and the other strings keep doubled quotes.
func TestBitStringQuotes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ src, want string }{
		{"B''''", `syntax error at or near "''"`},
		{"X''''", `syntax error at or near "''"`},
		{"B'1''0'", `syntax error at or near "'0'"`},
		{"B'1'\n'0'", "b'10'"},
		{"E'a''b'", "'a''b'"},
		{"U&'a''b'", "'a''b'"},
		{"'a''b'", "'a''b'"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			t.Parallel()
			got := ""
			n, err := parseSelect("SELECT " + tc.src)
			if err == nil {
				got, err = printSelect(as[*pgast.SelectStmt](n))
				got = strings.TrimPrefix(got, "SELECT ")
			}
			if err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}
