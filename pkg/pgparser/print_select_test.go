package pgparser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The statement printer is checked as the expression printer is (see
// print_test.go): against the deparses recorded in selects.jsonl, against
// a live pgoracle over a corpus of statements, and against the former
// deparser. Trees with XML or SQL/JSON nodes are counted as skipped, since
// their printers are written elsewhere.

func TestPrintSelectOracle(t *testing.T) {
	t.Parallel()
	compared, skipped := 0, 0
	for _, r := range readOracle(t, "selects.jsonl") {
		if r.Error != "" || (r.Deparse == nil && r.DeparseError == "") {
			continue
		}
		n, err := parseSelect(r.SQL)
		if err != nil {
			continue // TestSelectOracle reports it
		}
		sel := as[*pgast.SelectStmt](n)
		if outOfScope(sel) {
			skipped++
			continue
		}
		compared++
		got, err := printSelect(sel)
		switch {
		case r.DeparseError != "":
			if err == nil {
				t.Errorf("print %s: %q, want an error (%s)", r.SQL, got, r.DeparseError)
			}
		case err != nil:
			t.Errorf("print %s: %v", r.SQL, err)
		case got != *r.Deparse:
			t.Errorf("print %s:\n got %s\nwant %s", r.SQL, got, *r.Deparse)
		}
	}
	t.Logf("selects.jsonl: %d compared, %d skipped (XML or SQL/JSON)", compared, skipped)
}

// selectCorpus returns the statements the live and differential tests
// print: selects.jsonl, the hand-written edge cases, the view queries of
// the SQL files in testdata, the cached corpus of the fuzz target and
// generated variants.
func selectCorpus(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range readOracle(t, "selects.jsonl") {
		out = append(out, r.SQL)
	}
	b, err := os.ReadFile("../../tools/pgoracle/tables/edge_selects.txt")
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, strings.Split(string(b), "\n")...)
	out = append(out, viewQueries(t)...)
	out = append(out, fuzzSelectSeeds...)
	out = append(out, fuzzCache(t, "FuzzPrintSelectMatchesDeparse")...)
	out = append(out, generatedSelects()...)
	seen := map[string]bool{}
	uniq := out[:0]
	for _, s := range out {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			continue
		}
		seen[s] = true
		uniq = append(uniq, s)
	}
	return uniq
}

// viewQueries returns the queries of the CREATE VIEW statements in
// testdata/*.sql and testdata/parser/*.sql: the text after the AS that
// starts the query, without WITH CHECK OPTION.
func viewQueries(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pat := range []string{"../../testdata/*.sql", "../../testdata/parser/*.sql"} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		stmts, err := splitStatements(string(b))
		if err != nil {
			continue // unterminated.sql and the like
		}
		for _, st := range stmts {
			if q := viewQuery(st); q != "" {
				out = append(out, q)
			}
		}
	}
	return out
}

// viewQuery returns the query of a CREATE VIEW statement, or "".
func viewQuery(st string) string {
	toks, err := tokenize(st)
	if err != nil || len(toks) < 4 || !isWord(toks[0], "create") {
		return ""
	}
	view := -1
	for i := 1; i < min(len(toks), 7); i++ {
		if isWord(toks[i], "view") {
			view = i
			break
		}
	}
	if view < 0 {
		return ""
	}
	depth := 0
	for i := view + 1; i+1 < len(toks); i++ {
		switch {
		case toks[i].kind == tSelf && toks[i].str == "(":
			depth++
		case toks[i].kind == tSelf && toks[i].str == ")":
			depth--
		case depth == 0 && isWord(toks[i], "as"):
			q := strings.TrimSpace(st[toks[i+1].pos:])
			q = strings.TrimSuffix(q, ";")
			low := strings.ToLower(q)
			for _, opt := range []string{"with check option", "with cascaded check option", "with local check option"} {
				if strings.HasSuffix(low, opt) {
					q = strings.TrimSpace(q[:len(q)-len(opt)])
				}
			}
			return q
		}
	}
	return ""
}

// fuzzSelectSeeds are the seeds of FuzzPrintSelectMatchesDeparse.
var fuzzSelectSeeds = []string{
	"SELECT DISTINCT ON (a) a, b AS c INTO TEMP x FROM ONLY s.t AS y (p, q) WHERE a GROUP BY ROLLUP (a, (b, c)) HAVING true",
	"WITH RECURSIVE r (n) AS NOT MATERIALIZED (SELECT 1 UNION ALL SELECT n FROM r) CYCLE n SET c USING p SELECT * FROM r",
	"(SELECT 1 ORDER BY 1) UNION ALL SELECT 2 INTERSECT (VALUES (3)) ORDER BY 1 FETCH FIRST 2 ROWS WITH TIES",
	"SELECT * FROM a NATURAL LEFT JOIN (b JOIN c USING (x) AS u) AS j (p) CROSS JOIN LATERAL f(1) WITH ORDINALITY",
	"SELECT * FROM ROWS FROM (f(1) AS (a int), g(2)) x, t TABLESAMPLE system (1) REPEATABLE (2) FOR UPDATE OF t SKIP LOCKED",
	"SELECT sum(a) OVER w FROM t WINDOW w AS (PARTITION BY b ORDER BY c) ORDER BY 1 LIMIT ALL OFFSET 2",
}

// The parts of the generated variants: FROM items, queries that stand as
// operands of set operations and subqueries, and clauses that end a query.
var (
	genFromItems = []string{
		"t", "ONLY t", "s.t x", `"C".s.t AS "X" ("A", b)`, "t x(a, b)", "(SELECT 1) s", "(SELECT 1) AS s (a)",
		"LATERAL (SELECT 1) s", "(VALUES (1), (2)) v (a)", "f(1)", "f(1) AS x", "f(1) WITH ORDINALITY",
		"LATERAL f(1) WITH ORDINALITY AS x (a, n)", "f(1) AS x (a int, b text COLLATE \"C\")", "f(1) AS (a int[])",
		"ROWS FROM (f(1))", "ROWS FROM (f(1), g(2) AS (b numeric(10, 2))) WITH ORDINALITY AS x (a)",
		"LATERAL ROWS FROM (f(1) AS (a int)) x", "coalesce(1, 2)", "current_date", "unnest(ARRAY[1, 2]) u",
		"t TABLESAMPLE system (1)", "ONLY t AS x (a) TABLESAMPLE bernoulli (1 + 1) REPEATABLE (a)",
		"t TABLESAMPLE s.m (1, 2)", "(a JOIN b ON true)", "(a JOIN b ON true) j", "(a CROSS JOIN b) AS j (x)",
		"(a NATURAL JOIN b) j", "(a JOIN b USING (x)) j", "(a JOIN b USING (x) AS q) j", "(a LEFT JOIN b USING (x) AS q)",
		"((a JOIN b ON x) j JOIN c ON y) k", "((SELECT 1) s JOIN c ON true)",
	}
	genJoins = []string{
		"X JOIN Y ON true", "X LEFT JOIN Y ON a = b AND c OR d", "X RIGHT OUTER JOIN Y USING (a, b)",
		"X FULL JOIN Y USING (a) AS u", "X CROSS JOIN Y", "X NATURAL JOIN Y", "X NATURAL LEFT JOIN Y",
		"X NATURAL FULL JOIN Y", "X INNER JOIN Y ON (SELECT true)",
	}
	genQueries = []string{
		"SELECT 1", "SELECT a FROM t", "VALUES (1)", "TABLE t", "SELECT DISTINCT a FROM t", "SELECT 1 ORDER BY 1",
		"SELECT 1 LIMIT 1", "SELECT 1 OFFSET 1", "SELECT 1 FOR UPDATE", "SELECT 1 ORDER BY 1 FETCH FIRST 1 ROW WITH TIES",
		"WITH w AS (SELECT 1) SELECT * FROM w", "SELECT 1 UNION SELECT 2", "SELECT 1 INTERSECT ALL SELECT 2",
		"SELECT 1 EXCEPT SELECT 2", "VALUES (1) ORDER BY 1", "SELECT a INTO x FROM t",
	}
	genSetOps = []string{"UNION", "UNION ALL", "INTERSECT", "INTERSECT ALL", "EXCEPT", "EXCEPT ALL"}
	genTails  = []string{
		"ORDER BY 1", "ORDER BY a DESC NULLS FIRST, b USING < NULLS LAST", "LIMIT 1", "LIMIT ALL", "LIMIT NULL",
		"LIMIT (1 + 1) OFFSET (2)", "OFFSET 1 ROWS", "FETCH FIRST ROW ONLY", "OFFSET 1 FETCH NEXT 2 ROWS ONLY",
		"ORDER BY 1 FETCH FIRST (1 + 1) ROWS WITH TIES", "ORDER BY 1 OFFSET 2 FETCH FIRST -1 ROW WITH TIES",
		"ORDER BY 1 FETCH FIRST a::int ROWS WITH TIES", "FOR UPDATE", "FOR NO KEY UPDATE OF t, s.u NOWAIT",
		"FOR SHARE SKIP LOCKED FOR KEY SHARE OF t", "LIMIT 1 FOR UPDATE",
	}
	genSelectClauses = []string{
		"SELECT DISTINCT a, b FROM t", "SELECT DISTINCT ON (a, b + 1) a FROM t", "SELECT ALL a FROM t",
		"SELECT t.*, a AS b, c d, e AS \"select\", f AS value FROM t", "SELECT", "SELECT FROM t", "SELECT a INTO x FROM t",
		"SELECT a INTO TEMP TABLE x FROM t", "SELECT a INTO UNLOGGED s.x", "SELECT a INTO LOCAL TEMPORARY x",
		"SELECT a FROM t WHERE a = 1 AND b OR c", "SELECT a FROM t GROUP BY a, (b, c), ()",
		"SELECT a FROM t GROUP BY DISTINCT ROLLUP (a, (b, c)), CUBE (a), GROUPING SETS (a, (), ROLLUP (b), (a, b))",
		"SELECT a FROM t GROUP BY ALL a HAVING count(*) > 1", "SELECT a FROM t HAVING a",
		"SELECT sum(a) OVER w FROM t WINDOW w AS (), v AS (w ORDER BY a), u AS (PARTITION BY a ROWS 1 PRECEDING)",
		"SELECT a FROM t WINDOW \"W\" AS (RANGE BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW EXCLUDE TIES)",
		"WITH x AS (SELECT 1) SELECT * FROM x", "WITH x (a, \"B\") AS MATERIALIZED (SELECT 1, 2) SELECT * FROM x",
		"WITH x AS NOT MATERIALIZED (VALUES (1)), y AS (SELECT * FROM x) SELECT * FROM y",
		"WITH RECURSIVE r (n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r) SEARCH DEPTH FIRST BY n SET o SELECT * FROM r",
		"WITH RECURSIVE r (n, m) AS (SELECT 1, 2 UNION SELECT n, m FROM r) SEARCH BREADTH FIRST BY n, m SET o CYCLE n, m SET c TO 'y' DEFAULT 'n' USING p SELECT * FROM r",
		"WITH RECURSIVE r AS (SELECT 1) CYCLE a SET c USING p SELECT 1",
		// Quoting of the names of each clause.
		`SELECT * FROM "T" AS "select" ("from", "A b") TABLESAMPLE "Sys"."M" (1)`,
		`SELECT * FROM a JOIN b USING ("X", "select") AS "Q"`, `SELECT * FROM a JOIN b USING (x) AS "select"`,
		`SELECT * FROM t FOR UPDATE OF "T", "S"."u"`, `SELECT 1 INTO "S"."X y"`, `WITH "a b" ("c d") AS (SELECT 1) SELECT 1`,
		`WITH RECURSIVE r (n) AS (SELECT 1) SEARCH DEPTH FIRST BY "N" SET "O" CYCLE "N" SET "C" USING "P" SELECT 1`,
		`SELECT * FROM f(1) AS "X" ("A" "Int", b "S"."T"[] COLLATE "pg_catalog"."C")`, `SELECT * FROM (SELECT 1) AS "user"`,
		`SELECT sum(a) OVER "W" FROM t WINDOW "W" AS (), "x y" AS ("W" ORDER BY a), "select" AS ()`,
		`SELECT a AS "A", b AS "b c", c AS "user" FROM "S"."T" "X"`,
	}
	genSubqueryContexts = []string{
		"SELECT (Q)", "SELECT EXISTS (Q)", "SELECT NOT EXISTS (Q)", "SELECT a IN (Q)", "SELECT a NOT IN (Q)",
		"SELECT a = ANY (Q)", "SELECT a < ALL (Q)", "SELECT a LIKE ANY (Q)", "SELECT ARRAY(Q)", "SELECT * FROM (Q) s",
		"SELECT * FROM LATERAL (Q) AS s (a)", "WITH c AS (Q) SELECT * FROM c", "SELECT (Q) + 1, f((Q))",
	}
)

// generatedSelects crosses the parts above.
func generatedSelects() []string {
	var out []string
	for _, x := range genFromItems {
		out = append(out, "SELECT * FROM "+x, "SELECT * FROM a, "+x)
		for _, j := range genJoins {
			out = append(out, "SELECT * FROM "+strings.NewReplacer("X", x, "Y", "z").Replace(j))
			out = append(out, "SELECT * FROM "+strings.NewReplacer("X", "z", "Y", x).Replace(j))
		}
	}
	for _, j := range genJoins {
		for _, k := range genJoins[:4] {
			inner := strings.NewReplacer("X", "b", "Y", "c").Replace(k)
			out = append(out, "SELECT * FROM "+strings.NewReplacer("X", "a", "Y", "("+inner+")").Replace(j))
			out = append(out, "SELECT * FROM "+strings.NewReplacer("X", "("+inner+")", "Y", "d").Replace(j))
		}
	}
	for _, a := range genQueries {
		for _, b := range genQueries {
			for _, op := range genSetOps[:2] {
				out = append(out, "("+a+") "+op+" ("+b+")")
			}
		}
		for _, op := range genSetOps {
			out = append(out, a+" "+op+" SELECT 9", "SELECT 9 "+op+" "+a)
		}
		for _, c := range genSubqueryContexts {
			out = append(out, strings.ReplaceAll(c, "Q", a))
		}
	}
	for _, op1 := range genSetOps {
		for _, op2 := range genSetOps {
			out = append(out, "SELECT 1 "+op1+" SELECT 2 "+op2+" SELECT 3",
				"SELECT 1 "+op1+" (SELECT 2 "+op2+" SELECT 3)", "(SELECT 1 "+op1+" SELECT 2) "+op2+" SELECT 3")
		}
	}
	for _, tail := range genTails {
		out = append(out, "SELECT a FROM t "+tail, "(SELECT 1 UNION SELECT 2) "+tail, "VALUES (1) "+tail,
			"WITH w AS (SELECT 1) SELECT * FROM w "+tail, "SELECT (SELECT a FROM t "+tail+")")
	}
	for _, c := range genSelectClauses {
		out = append(out, c, c+" UNION SELECT 1", "SELECT 1 UNION ("+c+")", "SELECT * FROM ("+c+") s")
	}
	return out
}

// liveSep is the statement put after each statement of a batch sent to
// pgoracle, numbered so that its deparse marks where each record ends.
const liveSep = "SELECT 'pgdiagram print separator %d'"

// runOracleSelects deparses the statements with pgoracle in batches and
// returns for each its deparse, or a line starting with "!ERROR" (rejected
// by PostgreSQL) or "!DEPARSE-ERROR".
func runOracleSelects(t *testing.T, path string, stmts []string) []string {
	t.Helper()
	res := make([]string, len(stmts))
	const batch = 500
	for lo := 0; lo < len(stmts); lo += batch {
		hi := min(lo+batch, len(stmts))
		if !runOracleBatch(path, stmts[lo:hi], res[lo:hi]) {
			// Some statement fails: deparse them one by one.
			for i := lo; i < hi; i++ {
				res[i] = runOracleOne(t, path, stmts[i])
			}
		}
	}
	return res
}

// runOracleBatch deparses stmts in one run into res and reports whether
// the run succeeded. The statements are joined by newlines and the
// separator, so that a trailing line comment ends before the next one.
func runOracleBatch(path string, stmts, res []string) bool {
	var in strings.Builder
	for i, s := range stmts {
		fmt.Fprintf(&in, "%s\n;\n"+liveSep+";\n", s, i)
	}
	cmd := exec.Command(path, "deparse")
	cmd.Stdin = strings.NewReader(in.String())
	b, err := cmd.Output()
	if err != nil {
		return false
	}
	out := strings.TrimSuffix(string(b), "\n")
	pos := 0
	for i := range stmts {
		mark := fmt.Sprintf(liveSep, i)
		j := strings.Index(out[pos:], mark)
		if j < 0 {
			return false
		}
		res[i] = strings.TrimSuffix(out[pos:pos+j], "; ")
		pos += j + len(mark) + len("; ")
		pos = min(pos, len(out))
	}
	return true
}

// runOracleOne deparses one statement, telling a parse error from a
// deparse error by pgoracle json.
func runOracleOne(t *testing.T, path, stmt string) string {
	t.Helper()
	cmd := exec.Command(path, "deparse")
	cmd.Stdin = strings.NewReader(stmt)
	b, err := cmd.Output()
	if err == nil {
		return strings.TrimSuffix(string(b), "\n")
	}
	cmd = exec.Command(path, "json")
	cmd.Stdin = strings.NewReader(stmt)
	if _, jerr := cmd.Output(); jerr != nil {
		return "!ERROR " + jerr.Error()
	}
	return "!DEPARSE-ERROR " + err.Error()
}

func TestPrintSelectLiveOracle(t *testing.T) {
	path := os.Getenv("PGORACLE")
	if path == "" {
		t.Skip("PGORACLE is not set")
	}
	var stmts []string
	var trees []*pgast.SelectStmt
	skipped := 0
	for _, s := range selectCorpus(t) {
		n, err := parseSelect(s)
		if err != nil {
			continue
		}
		sel := as[*pgast.SelectStmt](n)
		if outOfScope(sel) {
			skipped++
			continue
		}
		stmts = append(stmts, s)
		trees = append(trees, sel)
	}
	want := runOracleSelects(t, path, stmts)
	compared, mismatches, parseDiffs := 0, 0, 0
	for i, s := range stmts {
		got, err := printSelect(trees[i])
		w := want[i]
		switch {
		case strings.HasPrefix(w, "!ERROR"):
			parseDiffs++ // our parser accepts what PostgreSQL rejects: not the printer's matter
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
	t.Logf("live oracle: %d compared, %d mismatches, %d skipped (XML or SQL/JSON), %d rejected by PostgreSQL",
		compared, mismatches, skipped, parseDiffs)
}

// samePrintSelect compares printSelect with the former DeparseSelect on
// one tree and returns a description of the difference, or "".
func samePrintSelect(sel *pgast.SelectStmt) string {
	got, err := printSelect(sel)
	old, oldErr := DeparseSelect(sel)
	switch {
	case (err == nil) != (oldErr == nil):
		return fmt.Sprintf("print %q (%v), deparse %q (%v)", got, err, old, oldErr)
	case err == nil && got != old:
		return fmt.Sprintf("print %q, deparse %q", got, old)
	}
	return ""
}

// formerSelectDeparseBug reports whether a statement holds a construct the
// former deparser printed otherwise than libpg_query (checked by
// TestPrintSelectLiveOracle on the same corpus), besides the expression
// cases of formerDeparseBug:
//
//   - SELECT INTO, at the top or in a subquery, which the former deparser
//     failed on and libpg_query prints as INTO [TEMPORARY | UNLOGGED] name.
func formerSelectDeparseBug(sel *pgast.SelectStmt) bool {
	found := false
	pgast.Inspect(sel, func(n pgast.Node) bool {
		if s, ok := n.(*pgast.SelectStmt); ok && s != nil && s.IntoClause != nil {
			found = true
		}
		return !found
	})
	return found || formerDeparseBug(sel)
}

func TestPrintSelectMatchesDeparse(t *testing.T) {
	t.Parallel()
	compared, skipped, known := 0, 0, 0
	for _, s := range selectCorpus(t) {
		n, err := parseSelect(s)
		if err != nil {
			continue
		}
		sel := as[*pgast.SelectStmt](n)
		if outOfScope(sel) {
			skipped++
			continue
		}
		if formerSelectDeparseBug(sel) {
			known++
			continue
		}
		compared++
		if d := samePrintSelect(sel); d != "" {
			t.Errorf("%s: %s", s, d)
		}
	}
	t.Logf("former deparser: %d compared, %d skipped (XML or SQL/JSON), %d known former deparser bugs", compared, skipped, known)
}

// TestPrintSelectErrors checks that trees the parser does not build fail
// with errNotPrintable instead of printing something wrong.
func TestPrintSelectErrors(t *testing.T) {
	t.Parallel()
	one := func() []pgast.Node { return []pgast.Node{&pgast.ResTarget{Val: makeAConst(int64(1), -1)}} }
	tests := []struct {
		name string
		sel  *pgast.SelectStmt
	}{
		{"set operation without operand", &pgast.SelectStmt{Op: pgast.SetOpUnion, Larg: &pgast.SelectStmt{TargetList: one()}}},
		{"target without value", &pgast.SelectStmt{TargetList: []pgast.Node{&pgast.ResTarget{Name: "a"}}}},
		{"nil FROM item", &pgast.SelectStmt{TargetList: one(), FromClause: []pgast.Node{nil}}},
		{"typed nil FROM item", &pgast.SelectStmt{TargetList: one(), FromClause: []pgast.Node{(*pgast.RangeFunction)(nil)}}},
		{"semi join", &pgast.SelectStmt{TargetList: one(), FromClause: []pgast.Node{&pgast.JoinExpr{
			Jointype: pgast.JoinSemi, Larg: &pgast.RangeVar{Relname: "a", Inh: true}, Rarg: &pgast.RangeVar{Relname: "b", Inh: true},
		}}}},
		{"WITH TIES without count", &pgast.SelectStmt{TargetList: one(), LimitOption: pgast.LimitOptionWithTies}},
		{"simple grouping set", &pgast.SelectStmt{TargetList: one(), GroupClause: []pgast.Node{&pgast.GroupingSet{Kind: pgast.GroupingSetSimple}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got, err := printSelect(tt.sel); !errors.Is(err, errNotPrintable) {
				t.Errorf("got %q, %v; want errNotPrintable", got, err)
			}
		})
	}
}

// FuzzPrintSelectMatchesDeparse checks that the printer and the former
// deparser agree on every statement that parses to one SELECT and that the
// printer covers.
func FuzzPrintSelectMatchesDeparse(f *testing.F) {
	for _, s := range fuzzSelectSeeds {
		f.Add(s)
	}
	for _, s := range genSelectClauses {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		n, err := parseSelect(s)
		if err != nil {
			return
		}
		sel := as[*pgast.SelectStmt](n)
		if sel == nil || outOfScope(sel) || formerSelectDeparseBug(sel) {
			return
		}
		if d := samePrintSelect(sel); d != "" {
			t.Errorf("%q: %s", s, d)
		}
	})
}
