package sqldump

import (
	"strings"
	"testing"
)

func TestPreprocess(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{
			name: "pg_dump copy block",
			in:   "CREATE TABLE t (id int);\nCOPY public.t (id) FROM stdin;\n1\nCREATE TABLE x (a int);\n\\.\nCREATE TABLE u (id int);\n",
			want: "CREATE TABLE t (id int);\n\n\n\n\nCREATE TABLE u (id int);\n",
		},
		{
			name: "copy with options, lower case, spread over lines",
			in:   "copy t\n  from\tSTDIN with (format csv, header);\na,b\r\n\\.\r\nCREATE TABLE u (id int);\n",
			want: "\n\n\r\n\r\nCREATE TABLE u (id int);\n",
		},
		{
			name: "copy after a comment and on a line shared with another statement",
			in:   "SELECT 1; /* note */ COPY t FROM STDIN (FORMAT csv);\n1\n\\.\nSELECT 2;\n",
			want: "SELECT 1; /* note */ \n\n\nSELECT 2;\n",
		},
		{
			name: "copy without terminator blanks the rest",
			in:   "SELECT 1;\nCOPY t FROM stdin;\n1\nCREATE TABLE u (id int);\n",
			want: "SELECT 1;\n\n\n\n",
		},
		{
			name: "copy line inside a string literal",
			in:   "COMMENT ON TABLE a IS 'usage:\nCOPY a FROM stdin;\n';\nCREATE TABLE b (id int);\n",
		},
		{
			name: "copy line inside an escape string with quotes",
			in:   "COMMENT ON TABLE a IS E'it\\'s ''x'' \\\\';\nCOMMENT ON TABLE b IS E'\\';\nCOPY a FROM stdin;\n';\nSELECT 1;\n",
		},
		{
			name: "copy line and backslash line inside dollar quotes",
			in:   "CREATE FUNCTION f() RETURNS text LANGUAGE sql AS $body$\nCOPY a FROM stdin;\n\\ not a meta-command\n$$ still inside $body$;\nCREATE TABLE after_fn (id int);\n",
		},
		{
			name: "copy line inside nested block comment",
			in:   "/* outer /* inner */\nCOPY a FROM stdin;\n*/ CREATE TABLE b (id int);\n",
		},
		{
			name: "copy line inside a line comment",
			in:   "-- COPY a FROM stdin;\nCREATE TABLE b (id int);\n",
		},
		{
			name: "copy line inside a quoted identifier",
			in:   "CREATE TABLE \"x;\nCOPY a FROM stdin;\" (id int);\nSELECT 1;\n",
		},
		{
			name: "copy from a file or to stdout",
			in:   "COPY t FROM '/tmp/x';\nCOPY (SELECT a FROM stdin) TO STDOUT;\nCOPY t TO stdout;\nSELECT 1;\n",
		},
		{
			name: "parameters and identifiers with dollars are not dollar quotes",
			in:   "PREPARE p AS SELECT $1, a$b$ FROM t;\nCOPY t FROM stdin;\n1\n\\.\nSELECT 2;\n",
			want: "PREPARE p AS SELECT $1, a$b$ FROM t;\n\n\n\nSELECT 2;\n",
		},
		{
			name: "meta-commands at line start, indented, and in the middle of a statement",
			in:   "\\restrict abc\nCREATE TABLE t (\n  \\gset x\n  id int);\n\\unrestrict abc",
			want: "\nCREATE TABLE t (\n\n  id int);\n",
		},
		{
			name: "NUL bytes become spaces",
			in:   "CREATE TABLE t (id\x00int);",
			want: "CREATE TABLE t (id int);",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := tt.want
			if want == "" {
				want = tt.in
			}
			got := preprocess([]byte(tt.in))
			if got != want {
				t.Errorf("preprocess(%q)\n got %q\nwant %q", tt.in, got, want)
			}
			if strings.Count(got, "\n") != strings.Count(tt.in, "\n") {
				t.Errorf("line count changed: %d, was %d", strings.Count(got, "\n"), strings.Count(tt.in, "\n"))
			}
		})
	}
}

func TestPreprocessKeepsStatementsAfterLiteral(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, "CREATE TABLE a (id int PRIMARY KEY);\n"+
		"COMMENT ON TABLE a IS 'usage:\nCOPY a FROM stdin;\n';\n"+
		"CREATE TABLE b (id int PRIMARY KEY, a_id int REFERENCES a);\n")
	equalSlices(t, "relations", relNames(s), []string{"public.a", "public.b"})
	equal(t, "comment", rel(t, s, "public.a").Comment, "usage:\nCOPY a FROM stdin;\n")
	equal(t, "warnings", len(warnings), 0)
}

func TestCountTokens(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in    string
		limit int
		want  int
	}{
		{"", 10, 0},
		{"SELECT 1, 2.5e3", 10, 4},
		{"SELECT 'a;b', E'it\\'s', \"x y\", $$ body $$ -- tail", 10, 8},
		{"/* a /* b */ c */ x", 10, 1},
		{"SELECT 1" + strings.Repeat(",1", 100), 10, 11},
	}
	for _, tt := range tests {
		if got := countTokens([]byte(tt.in), tt.limit); got != tt.want {
			t.Errorf("countTokens(%q, %d) = %d, want %d", tt.in, tt.limit, got, tt.want)
		}
	}
}
