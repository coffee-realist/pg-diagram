//go:build cgo && !purego

package sqldump

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// TestSplitScanMatchesC checks the Go port against the C function it
// replaces, which only the cgo build has.
func TestSplitScanMatchesC(t *testing.T) {
	t.Parallel()
	inputs := []string{
		"", " ", ";", ";;", "SELECT 1", "SELECT 1;", "SELECT 1; SELECT 2", " SELECT 1 ;\n\n;SELECT 2;  ",
		"-- only a comment", "/* c */ SELECT 1; -- tail", "SELECT ';' ; SELECT $$ ; $$; SELECT $a$ ; $a$",
		"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql; SELECT 2",
		"SELECT (1; SELECT 2", "SELECT 1); SELECT 2; SELECT 3", "1; 2; SELECT 3;",
		"CREATE TABLE t (a int, b text DEFAULT ';'); CREATE INDEX ON t (a);",
		"SELECT \"semi;colon\" FROM x; SELECT E'it\\'s;'", "SELECT 1 /* nested /* ; */ ; */; SELECT 2",
		"SELECT 'unterminated", "SELECT $$ unterminated", "привет; SELECT 'ü;'; SELECT 1",
		"CREATE PROCEDURE p() BEGIN ATOMIC SELECT 1; SELECT 2; END; SELECT 3",
	}
	files, err := filepath.Glob("../../../testdata/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test schemas: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, string(b))
	}
	for _, in := range inputs {
		want, werr := pg_query.SplitWithScanner(in, false)
		got, gerr := splitScan(in)
		name := in
		if len(name) > 60 {
			name = name[:60] + "…"
		}
		if (werr != nil) != (gerr != nil) {
			t.Errorf("%q: C error %v, Go error %v", name, werr, gerr)
			continue
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q:\n got %q\nwant %q", name, got, want)
		}
	}
}
