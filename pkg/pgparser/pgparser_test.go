package pgparser_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
	"github.com/coffee-realist/pg-diagram/pkg/pgparser"
)

// TestParseStatementBounds checks RawStmt locations and lengths as gram.y's
// stmtmulti sets them: the first statement starts at 0, later ones right
// after the previous semicolon; the length runs to the next semicolon and
// is 0 for a last statement without one.
func TestParseStatementBounds(t *testing.T) {
	src := "  SELECT 1;; CREATE TABLE t (a int);\nGRANT ALL ON t TO u; SELECT 2"
	res, err := pgparser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range res.GetStmts() {
		got = append(got, fmt.Sprintf("%d+%d", s.GetStmtLocation(), s.GetStmtLen()))
	}
	// GRANT is skipped and has no RawStmt.
	if want := "0+10 12+23 57+0"; strings.Join(got, " ") != want {
		t.Errorf("bounds %s, want %s", strings.Join(got, " "), want)
	}
	if res.GetVersion() != pgparser.PostgresVersion {
		t.Errorf("version %d", res.GetVersion())
	}
}

func TestParseSyntaxError(t *testing.T) {
	_, err := pgparser.Parse("CREATE TABLE t (a int,)")
	var se *pgparser.SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("error %v, want a *SyntaxError", err)
	}
	if se.Msg != `syntax error at or near ")"` || se.Pos != 22 {
		t.Errorf("error %q at %d", se.Msg, se.Pos)
	}
}

func Example() {
	res, err := pgparser.Parse(`CREATE TABLE orders (id bigint PRIMARY KEY, total numeric DEFAULT 0 CHECK (total >= 0))`)
	if err != nil {
		panic(err)
	}
	pgast.Inspect(res, func(n pgast.Node) bool {
		if c, ok := n.(*pgast.Constraint); ok && c.GetRawExpr() != nil {
			expr, _ := pgparser.Deparse(c.GetRawExpr())
			fmt.Println(c.GetContype(), expr)
		}
		return true
	})
	// Output:
	// CONSTR_DEFAULT 0
	// CONSTR_CHECK total >= 0
}
