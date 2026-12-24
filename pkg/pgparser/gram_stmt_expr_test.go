package pgparser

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
	{"select_into", "SELECT * INTO TEMP TABLE s.t FROM x"},
	{"select_into_named_temp", "SELECT 1 INTO temp"},
	{"select_paren_values", "SELECT (values) FROM t"},
	// Syntax errors are reported at the token where bison found no rule to
	// go on with, often after a word that started a construct.
	{"err_from_join_keyword", "SELECT * FROM JOIN b ON true"},
	{"err_from_subscript", "SELECT * FROM t[1] x"},
	{"err_from_col_name_keyword", "SELECT * FROM VALUES (1)"},
	{"err_from_paren_values", "SELECT * FROM (VALUES VALUES (1)) t"},
	{"err_cross", "SELECT * FROM a CROSS b"},
	{"err_lateral_join", "SELECT * FROM t, LATERAL (t.a)"},
	{"err_count_star", "SELECT count(* > 1"},
	{"err_const_type_inside", "SELECT time(2 2) '10:00'"},
	{"err_const_type_end", "SELECT numeric(10,2)"},
	{"err_const_type_varying", "SELECT character varying + 1"},
	{"err_any_row", "SELECT x = ANY (1, 2)"},
	{"err_not_like_all", "SELECT x NOT LIKE ALL"},
	{"err_default_any", "CREATE TABLE t (a int DEFAULT 1 = ANY (x))"},
	{"err_at_time", "SELECT (now() AT TIME 'utc')"},
	{"err_at", "SELECT (now() AT ZONE 'utc')"},
	{"err_similar", "SELECT (x similar 'a')"},
	{"err_within", "SELECT mode() WITHIN (ORDER BY x)"},
	{"err_filter", "SELECT count(*) FILTER WHERE x"},
	{"err_nullif", "SELECT nullif(a, b, c)"},
	{"err_frame_between", "SELECT sum(x) OVER (ROWS BETWEEN BETWEEN 1 PRECEDING AND CURRENT ROW)"},
	{"err_frame_between_column", "SELECT sum(x) OVER (RANGE BETWEEN ::interval PRECEDING AND CURRENT ROW)"},
	{"err_exclude", "SELECT sum(x) OVER (ROWS CURRENT ROW EXCLUDE NO )"},
	{"err_nulls_la", "SELECT f(x) NULLS FIRST"},
	{"err_without_la", "SELECT 'x'::without time zone"},
	{"err_for_key", "SELECT a FROM t FOR KEY UPDATE"},
	{"err_skip", "SELECT a FROM t FOR SHARE SKIP"},
	{"err_fetch_with", "SELECT a FROM t FETCH FIRST 3 ROWS WITH"},
	{"err_limit_comma", "SELECT a FROM t LIMIT 1, 2"},
	{"err_limit_comma_end", "SELECT a FROM t LIMIT 1,"},
	{"err_cte_not", "WITH y AS NOT (SELECT 2) SELECT 1"},
	{"err_into", "SELECT INTO"},
	{"err_numeric_junk", "SELECT 1text::varchar"},
	{"err_real_junk", "SELECT 1e+x"},
}

// TestGramStatementExpr compares the trees of statements with expressions
// with libpg_query's.
func TestGramStatementExpr(t *testing.T) {
	t.Parallel()
	runStmtCases(t, "stmt_expr", stmtExprCases)
}
