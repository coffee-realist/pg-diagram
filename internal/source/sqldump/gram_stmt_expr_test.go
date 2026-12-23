package sqldump

import "testing"

// stmtExprCases are statements with expressions and queries: their trees
// depend on the expression parser too.
var stmtExprCases = []astCase{
	{"default_const", "CREATE TABLE t (a int DEFAULT 0, b text DEFAULT 'x'::text, c timestamptz DEFAULT now() NOT NULL)"},
	{"default_nextval", "CREATE TABLE t (id integer DEFAULT nextval('public.t_id_seq'::regclass) NOT NULL)"},
	{"default_negative", "CREATE TABLE t (a numeric(5,2) DEFAULT -1.5, b int DEFAULT +1)"},
	{"default_status", "CREATE TABLE crm.accounts (id integer NOT NULL, status crm.status DEFAULT 'lead'::crm.status, mail crm.email, updated_at timestamp with time zone)"},
	{"check_col", "CREATE TABLE t (a int CHECK (a > 0) NO INHERIT, b int CONSTRAINT b_pos CHECK (b >= 0))"},
	{"check_table", "CREATE TABLE t (a int, b int, CONSTRAINT ab CHECK (a < b) NOT VALID, CHECK (a IS NOT NULL) NO INHERIT)"},
	{"generated_stored", "CREATE TABLE t (a int, b int GENERATED ALWAYS AS (a * 2) STORED)"},
	{"partition_list", "CREATE TABLE t PARTITION OF u FOR VALUES IN ('a', 'b')"},
	{"partition_range", "CREATE TABLE t PARTITION OF u FOR VALUES FROM (MINVALUE) TO (100)"},
	{"partition_range2", "CREATE TABLE t PARTITION OF u FOR VALUES FROM ('2024-01-01') TO ('2025-01-01')"},
	{"partition_by_expr", "CREATE TABLE t (a int, b text) PARTITION BY RANGE ((a + 1), lower(b))"},
	{"partition_cols_default", "CREATE TABLE t PARTITION OF u (b WITH OPTIONS DEFAULT 0) DEFAULT"},
	{"exclude_where", "CREATE TABLE t (a int, EXCLUDE USING gist (a WITH =) WHERE (a > 0))"},
	{"index_expr", "CREATE INDEX i ON t (lower(name), (a + b) DESC)"},
	{"index_expr_collate", `CREATE INDEX i ON t (lower(name) COLLATE "C" text_pattern_ops)`},
	{"index_where", "CREATE UNIQUE INDEX i ON t USING btree (a) WHERE (deleted_at IS NULL)"},
	{"alter_set_default", "ALTER TABLE ONLY public.t ALTER COLUMN id SET DEFAULT nextval('public.t_id_seq'::regclass)"},
	{"alter_type_using", "ALTER TABLE t ALTER COLUMN c TYPE integer USING c::integer"},
	{"alter_set_expression", "ALTER TABLE t ALTER COLUMN c SET EXPRESSION AS (a + 1)"},
	{"alter_attach_range", "ALTER TABLE ONLY p ATTACH PARTITION c FOR VALUES FROM (1) TO (10)"},
	{"alter_add_check", "ALTER TABLE t ADD CONSTRAINT c CHECK ((a > 0)) NOT VALID"},
	{"view", "CREATE VIEW public.v AS\n SELECT id, name FROM public.t"},
	{"view_columns", "CREATE OR REPLACE TEMP VIEW v (a, b) WITH (security_barrier) AS SELECT 1, 2 WITH LOCAL CHECK OPTION"},
	{"view_check", "CREATE VIEW v AS SELECT * FROM t WITH CHECK OPTION"},
	{"view_recursive", "CREATE RECURSIVE VIEW v (n) AS VALUES (1) UNION ALL SELECT n + 1 FROM v WHERE n < 10"},
	{"matview", "CREATE MATERIALIZED VIEW public.mv AS\n SELECT id FROM public.t\n  WITH NO DATA"},
	{"matview_opts", "CREATE UNLOGGED MATERIALIZED VIEW IF NOT EXISTS mv (a) USING heap WITH (fillfactor=70) TABLESPACE ts AS SELECT 1 WITH DATA"},
	{"ctas", "CREATE TABLE t AS SELECT 1 AS a"},
	{"ctas_columns", "CREATE TEMP TABLE IF NOT EXISTS t (a, b) WITH (fillfactor=70) ON COMMIT DROP AS SELECT 1, 2 WITH NO DATA"},
	{"select_set_config", "SELECT pg_catalog.set_config('search_path', '', false)"},
	{"values", "VALUES (1, 'a')"},
	{"err_view", "CREATE VIEW broken_view AS SELECT FROM WHERE"},
}

// TestGramStatementExpr compares the trees of statements with expressions
// with libpg_query's, once the expression parser is there.
func TestGramStatementExpr(t *testing.T) {
	t.Parallel()
	if exprParserIsStub() && !*updateAST {
		t.Skip("the expression parser is a stub")
	}
	runStmtCases(t, "stmt_expr", stmtExprCases)
}

// exprParserIsStub reports whether gram_expr.go is still the stub, whose
// SELECT has no target list.
func exprParserIsStub() bool {
	toks, err := tokenize("SELECT 1")
	if err != nil {
		return true
	}
	g := &gram{src: "SELECT 1", toks: toks}
	n, perr := g.selectStmt()
	return perr != nil || len(n.GetSelectStmt().GetTargetList()) == 0
}
