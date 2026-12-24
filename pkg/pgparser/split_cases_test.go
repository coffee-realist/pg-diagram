package pgparser

// The expectations are the output of libpg_query's pg_query_split_with_scanner
// for each input, printed by tools/pgoracle split.

var splitCases = []struct {
	in   string
	want []string
}{
	{"", nil},
	{" ", nil},
	{";", nil},
	{";;", nil},
	{"SELECT 1", []string{"SELECT 1"}},
	{"SELECT 1;", []string{"SELECT 1"}},
	{"SELECT 1; SELECT 2", []string{"SELECT 1", " SELECT 2"}},
	{" SELECT 1 ;\n\n;SELECT 2;  ", []string{" SELECT 1 ", "SELECT 2"}},
	{"-- only a comment", nil},
	{"/* c */ SELECT 1; -- tail", []string{"/* c */ SELECT 1"}},
	{"SELECT ';' ; SELECT $$ ; $$; SELECT $a$ ; $a$", []string{"SELECT ';' ", " SELECT $$ ; $$", " SELECT $a$ ; $a$"}},
	{"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql; SELECT 2", []string{"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql", " SELECT 2"}},
	{"SELECT (1; SELECT 2", nil},
	{"SELECT 1); SELECT 2; SELECT 3", nil},
	{"1; 2; SELECT 3;", []string{" SELECT 3"}},
	{"x; y; SELECT z", []string{" SELECT z"}},
	{"CREATE TABLE t (a int, b text DEFAULT ';'); CREATE INDEX ON t (a);", []string{"CREATE TABLE t (a int, b text DEFAULT ';')", " CREATE INDEX ON t (a)"}},
	{"SELECT \"semi;colon\" FROM x; SELECT E'it\\'s;'", []string{"SELECT \"semi;colon\" FROM x", " SELECT E'it\\'s;'"}},
	{"SELECT 1 /* nested /* ; */ ; */; SELECT 2", []string{"SELECT 1 /* nested /* ; */ ; */", " SELECT 2"}},
	{"привет; SELECT 'ü;'; SELECT 1", []string{" SELECT 'ü;'", " SELECT 1"}},
	{"CREATE PROCEDURE p() BEGIN ATOMIC SELECT 1; SELECT 2; END; SELECT 3", []string{"CREATE PROCEDURE p() BEGIN ATOMIC SELECT 1", " SELECT 2", " END", " SELECT 3"}},
	{"abort; vacuum", []string{"abort", " vacuum"}},
	{"SELECT U&'\\0041;'; SELECT 2", []string{"SELECT U&'\\0041;'", " SELECT 2"}},
	{"SELECT B'01;'", []string{"SELECT B'01;'"}},
	{"SELECT 1 -- ; \n; SELECT 2", []string{"SELECT 1 -- ; \n", " SELECT 2"}},
}

// splitErrors fail in the C scanner.
var splitErrors = []string{
	"SELECT 'unterminated",
	"SELECT $$ unterminated",
	"SELECT 1 /* open",
	"SELECT \"open",
}
