package sqldump

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func parse(t *testing.T, sql string) (*schema.Schema, []string) {
	t.Helper()
	var warnings []string
	s, err := Parse(context.Background(), []byte(sql), Options{Warn: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return s, warnings
}

func rel(t *testing.T, s *schema.Schema, name string) *schema.Relation {
	t.Helper()
	schemaName, relName, ok := strings.Cut(name, ".")
	if !ok {
		t.Fatalf("test bug: %q is not qualified", name)
	}
	r := s.Relation(schema.Name{Schema: schemaName, Name: relName})
	if r == nil {
		t.Fatalf("relation %s not found; have %v", name, relNames(s))
	}
	return r
}

func col(t *testing.T, r *schema.Relation, name string) schema.Column {
	t.Helper()
	i := r.Column(name)
	if i < 0 {
		t.Fatalf("%s: column %s not found", r.Name, name)
	}
	return r.Columns[i]
}

func relNames(s *schema.Schema) []string {
	out := make([]string, len(s.Relations))
	for i, r := range s.Relations {
		out[i] = r.Name.String()
	}
	return out
}

func colNames(r *schema.Relation) []string {
	out := make([]string, len(r.Columns))
	for i, c := range r.Columns {
		out[i] = c.Name
	}
	return out
}

func fkString(fk schema.ForeignKey) string {
	s := fmt.Sprintf("%s: (%s) -> %s (%s)", fk.Name, strings.Join(fk.Columns, ", "), fk.RefTable,
		strings.Join(fk.RefColumns, ", "))
	if fk.OnDelete != "" {
		s += " ON DELETE " + fk.OnDelete
	}
	if fk.OnUpdate != "" {
		s += " ON UPDATE " + fk.OnUpdate
	}
	return s
}

func fkStrings(r *schema.Relation) []string {
	out := make([]string, len(r.ForeignKeys))
	for i, fk := range r.ForeignKeys {
		out[i] = fkString(fk)
	}
	return out
}

func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func equalSlices(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s =\n  %q\nwant\n  %q", what, got, want)
	}
}

func TestTypes(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TYPE other.mood AS ENUM ('a');
		CREATE TABLE t (
			a int4, b int8, c int2, d varchar(10), e char(3), f bpchar, g bool,
			h float8, i float4, j timestamptz, k timestamp, l timetz, m numeric(10,2),
			n text[], o int[][], p public.mytype, q pg_catalog.int4, r other.mood,
			s timestamp(3) with time zone, u interval day to second(3), v "char",
			w decimal, x double precision, y time(6), z varchar, aa bit varying(5),
			bb character varying(20)[], cc integer, dd char, ee interval, ff interval(2),
			gg jsonb, hh real, ii boolean, jj smallint, kk bigint, ll interval year to month,
			mm float, nn character, oo timestamp(0) without time zone, pp bigint[],
			qq pg_catalog."char", rr "char"[], ss pg_catalog.bpchar(2)
		);`)
	want := map[string]string{
		"a": "integer", "b": "bigint", "c": "smallint", "d": "character varying(10)",
		"e": "character(3)", "f": "character", "g": "boolean", "h": "double precision",
		"i": "real", "j": "timestamp with time zone", "k": "timestamp without time zone",
		"l": "time with time zone", "m": "numeric(10,2)", "n": "text[]", "o": "integer[]",
		"p": "mytype", "q": "integer", "r": "other.mood",
		"s": "timestamp(3) with time zone", "u": "interval day to second(3)", "v": `"char"`,
		"w": "numeric", "x": "double precision", "y": "time(6) without time zone",
		"z": "character varying", "aa": "bit varying(5)", "bb": "character varying(20)[]",
		"cc": "integer", "dd": "character(1)", "ee": "interval", "ff": "interval(2)",
		"gg": "jsonb", "hh": "real", "ii": "boolean", "jj": "smallint", "kk": "bigint",
		"ll": "interval year to month", "mm": "double precision", "nn": "character(1)",
		"oo": "timestamp(0) without time zone", "pp": "bigint[]",
		"qq": `"char"`, "rr": `"char"[]`, "ss": "character(2)",
	}
	r := rel(t, s, "public.t")
	for _, c := range r.Columns {
		if c.Type != want[c.Name] {
			t.Errorf("column %s: type %q, want %q", c.Name, c.Type, want[c.Name])
		}
	}
	equal(t, "columns", len(r.Columns), len(want))
}

func TestCreateTable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		sql   string
		check func(t *testing.T, s *schema.Schema)
	}{
		{
			name: "columns, not null, defaults, identity, generated",
			sql: `CREATE TABLE public.t (
				id bigint GENERATED ALWAYS AS IDENTITY,
				code text NOT NULL DEFAULT upper('x'),
				n int NULL,
				total numeric GENERATED ALWAYS AS (n * 2) STORED,
				seq serial,
				big bigserial
			);`,
			check: func(t *testing.T, s *schema.Schema) {
				r := rel(t, s, "public.t")
				equalSlices(t, "columns", colNames(r), []string{"id", "code", "n", "total", "seq", "big"})
				id := col(t, r, "id")
				equal(t, "id.Generated", id.Generated, "identity")
				equal(t, "id.NotNull", id.NotNull, true)
				code := col(t, r, "code")
				equal(t, "code.NotNull", code.NotNull, true)
				equal(t, "code.Default", code.Default, "upper('x')")
				equal(t, "n.NotNull", col(t, r, "n").NotNull, false)
				equal(t, "total.Generated", col(t, r, "total").Generated, "n * 2")
				seq := col(t, r, "seq")
				equal(t, "seq.Type", seq.Type, "integer")
				equal(t, "seq.Default", seq.Default, "nextval('t_seq_seq'::regclass)")
				equal(t, "seq.NotNull", seq.NotNull, true)
				equal(t, "big.Type", col(t, r, "big").Type, "bigint")
			},
		},
		{
			name: "inline keys and references",
			sql: `CREATE TABLE p (id int PRIMARY KEY, code text UNIQUE);
				CREATE TABLE c (
					id int CONSTRAINT c_pk PRIMARY KEY,
					p_id int REFERENCES p ON DELETE CASCADE ON UPDATE SET NULL,
					p_code text CONSTRAINT c_code_fk REFERENCES p (code) ON DELETE SET DEFAULT,
					q int REFERENCES p (id) ON DELETE RESTRICT
				);`,
			check: func(t *testing.T, s *schema.Schema) {
				p := rel(t, s, "public.p")
				equalSlices(t, "p.PrimaryKey", p.PrimaryKey, []string{"id"})
				equal(t, "p.id NotNull", col(t, p, "id").NotNull, true)
				equal(t, "p.Uniques", fmt.Sprint(p.Uniques), "[{p_code_key [code]}]")
				c := rel(t, s, "public.c")
				equalSlices(t, "c.ForeignKeys", fkStrings(c), []string{
					"c_p_id_fkey: (p_id) -> public.p (id) ON DELETE CASCADE ON UPDATE SET NULL",
					"c_code_fk: (p_code) -> public.p (code) ON DELETE SET DEFAULT",
					"c_q_fkey: (q) -> public.p (id) ON DELETE RESTRICT",
				})
			},
		},
		{
			name: "table constraints, composite keys",
			sql: `CREATE TABLE a (x int, y int, z int, PRIMARY KEY (x, y), CONSTRAINT a_z UNIQUE (z, y));
				CREATE TABLE b (x int, y int, CHECK (x > 0),
					CONSTRAINT b_a_fkey FOREIGN KEY (x, y) REFERENCES a (x, y) MATCH FULL);`,
			check: func(t *testing.T, s *schema.Schema) {
				a := rel(t, s, "public.a")
				equalSlices(t, "a.PrimaryKey", a.PrimaryKey, []string{"x", "y"})
				equal(t, "a.Uniques", fmt.Sprint(a.Uniques), "[{a_z [z y]}]")
				equal(t, "a.x NotNull", col(t, a, "x").NotNull, true)
				equalSlices(t, "b.ForeignKeys", fkStrings(rel(t, s, "public.b")),
					[]string{"b_a_fkey: (x, y) -> public.a (x, y)"})
			},
		},
		{
			name: "references without columns resolve to a primary key added later",
			sql: `CREATE TABLE child (id int, parent_id int REFERENCES parent, pair_a int, pair_b int);
				CREATE TABLE parent (id int, k int);
				ALTER TABLE child ADD CONSTRAINT pair_fk FOREIGN KEY (pair_a, pair_b) REFERENCES pair;
				CREATE TABLE pair (a int, b int);
				ALTER TABLE ONLY public.parent ADD CONSTRAINT parent_pkey PRIMARY KEY (id);
				ALTER TABLE ONLY public.pair ADD CONSTRAINT pair_pkey PRIMARY KEY (a, b);`,
			check: func(t *testing.T, s *schema.Schema) {
				equalSlices(t, "child.ForeignKeys", fkStrings(rel(t, s, "public.child")), []string{
					"child_parent_id_fkey: (parent_id) -> public.parent (id)",
					"pair_fk: (pair_a, pair_b) -> public.pair (a, b)",
				})
			},
		},
		{
			name: "partition by and partition of",
			sql: `CREATE TABLE m (id int NOT NULL, at date NOT NULL, v text) PARTITION BY RANGE (at);
				CREATE TABLE m_1 PARTITION OF m (v DEFAULT 'x') FOR VALUES FROM ('2020-01-01') TO ('2021-01-01');
				CREATE TABLE m_d PARTITION OF m DEFAULT PARTITION BY LIST (v);`,
			check: func(t *testing.T, s *schema.Schema) {
				equal(t, "m.Kind", rel(t, s, "public.m").Kind, schema.KindPartitionedTable)
				p := rel(t, s, "public.m_1")
				equal(t, "m_1.Kind", p.Kind, schema.KindTable)
				equal(t, "m_1.PartitionOf", fmt.Sprint(p.PartitionOf), "public.m")
				equalSlices(t, "m_1 columns", colNames(p), []string{"id", "at", "v"})
				equal(t, "m_1.v default", col(t, p, "v").Default, "'x'")
				equal(t, "m_1.id NotNull", col(t, p, "id").NotNull, true)
				equal(t, "m_d.Kind", rel(t, s, "public.m_d").Kind, schema.KindPartitionedTable)
			},
		},
		{
			name: "inherits",
			sql: `CREATE TABLE base (id int GENERATED ALWAYS AS IDENTITY, at timestamptz);
				CREATE TABLE extra (note text);
				CREATE TABLE child (x int, at timestamptz NOT NULL) INHERITS (base, extra);`,
			check: func(t *testing.T, s *schema.Schema) {
				c := rel(t, s, "public.child")
				equal(t, "Inherits", fmt.Sprint(c.Inherits), "[public.base public.extra]")
				equal(t, "PartitionOf", c.PartitionOf == nil, true)
				equalSlices(t, "columns", colNames(c), []string{"id", "at", "note", "x"})
				equal(t, "id.Generated", col(t, c, "id").Generated, "")
				equal(t, "at.NotNull", col(t, c, "at").NotNull, true)
			},
		},
		{
			name: "if not exists, unlogged, temporary, like",
			sql: `CREATE UNLOGGED TABLE IF NOT EXISTS u (a int);
				CREATE TABLE IF NOT EXISTS u (b int);
				CREATE TABLE l (LIKE u, c text);
				CREATE TEMP TABLE u (t int PRIMARY KEY);
				CREATE TEMPORARY TABLE tmp (id int PRIMARY KEY);
				CREATE TABLE ref (tmp_id int REFERENCES tmp, u_id int REFERENCES u);
				CREATE TEMP VIEW tv AS SELECT * FROM u;`,
			check: func(t *testing.T, s *schema.Schema) {
				equalSlices(t, "relations", relNames(s), []string{
					"pg_temp.tmp", "pg_temp.tv", "pg_temp.u", "public.l", "public.ref", "public.u"})
				equalSlices(t, "u columns", colNames(rel(t, s, "public.u")), []string{"a"})
				equalSlices(t, "temp u columns", colNames(rel(t, s, "pg_temp.u")), []string{"t"})
				equalSlices(t, "l columns", colNames(rel(t, s, "public.l")), []string{"a", "c"})
				// Unqualified names find temporary relations first, as in PostgreSQL.
				equalSlices(t, "ref foreign keys", fkStrings(rel(t, s, "public.ref")), []string{
					"ref_tmp_id_fkey: (tmp_id) -> pg_temp.tmp (id)", "ref_u_id_fkey: (u_id) -> pg_temp.u (t)"})
				equal(t, "tv.DependsOn", fmt.Sprint(rel(t, s, "pg_temp.tv").DependsOn), "[pg_temp.u]")
			},
		},
		{
			name: "foreign table",
			sql: `CREATE FOREIGN TABLE remote.items (id int NOT NULL, name text) SERVER s OPTIONS (table_name 'items');
				COMMENT ON FOREIGN TABLE remote.items IS 'far away';`,
			check: func(t *testing.T, s *schema.Schema) {
				r := rel(t, s, "remote.items")
				equal(t, "Kind", r.Kind, schema.KindForeignTable)
				equal(t, "Comment", r.Comment, "far away")
				equalSlices(t, "columns", colNames(r), []string{"id", "name"})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, warnings := parse(t, tt.sql)
			if len(warnings) > 0 {
				t.Errorf("warnings: %q", warnings)
			}
			tt.check(t, s)
		})
	}
}

func TestAlterTable(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, `
		SELECT pg_catalog.set_config('search_path', '', false);
		CREATE TABLE public.p (id integer NOT NULL, code text);
		CREATE TABLE public.c (id integer NOT NULL, p_id integer, code text);
		CREATE TABLE public.part (id integer NOT NULL);
		CREATE TABLE public.part_1 (id integer NOT NULL);
		ALTER TABLE public.p ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
			SEQUENCE NAME public.p_id_seq START WITH 1 INCREMENT BY 1 NO MINVALUE NO MAXVALUE CACHE 1);
		ALTER TABLE ONLY public.p ADD CONSTRAINT p_pkey PRIMARY KEY (id);
		ALTER TABLE ONLY public.p ADD CONSTRAINT p_code_key UNIQUE (code);
		ALTER TABLE ONLY public.c ADD CONSTRAINT c_pkey PRIMARY KEY (id);
		ALTER TABLE public.c ADD CONSTRAINT c_p_fkey FOREIGN KEY (p_id) REFERENCES public.p(id) ON DELETE CASCADE NOT VALID;
		ALTER TABLE public.c ADD COLUMN extra text DEFAULT 'e';
		ALTER TABLE ONLY public.c ALTER COLUMN code SET DEFAULT 'none'::text;
		ALTER TABLE public.c ALTER COLUMN code SET NOT NULL;
		ALTER TABLE public.c ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN p_id SET NOT NULL;
		ALTER TABLE ONLY public.part ATTACH PARTITION public.part_1 FOR VALUES IN (1);
		ALTER TABLE public.missing ADD COLUMN x int;
		ALTER TABLE public.c OWNER TO someone;
	`)
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings)
	}
	p := rel(t, s, "public.p")
	equal(t, "p.id Generated", col(t, p, "id").Generated, "identity")
	equalSlices(t, "p.PrimaryKey", p.PrimaryKey, []string{"id"})
	equal(t, "p.Uniques", fmt.Sprint(p.Uniques), "[{p_code_key [code]}]")
	c := rel(t, s, "public.c")
	equalSlices(t, "c.ForeignKeys", fkStrings(c), []string{"c_p_fkey: (p_id) -> public.p (id) ON DELETE CASCADE"})
	equalSlices(t, "c columns", colNames(c), []string{"id", "p_id", "code", "extra"})
	equal(t, "c.code Default", col(t, c, "code").Default, "'none'::text")
	equal(t, "c.code NotNull", col(t, c, "code").NotNull, true)
	equal(t, "c.extra Default", col(t, c, "extra").Default, "")
	equal(t, "c.p_id NotNull", col(t, c, "p_id").NotNull, true)
	equal(t, "part.Kind", rel(t, s, "public.part").Kind, schema.KindPartitionedTable)
	equal(t, "part_1.PartitionOf", fmt.Sprint(rel(t, s, "public.part_1").PartitionOf), "public.part")
}

func TestCreateIndex(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TABLE public.t (id int, email text, data jsonb, deleted_at timestamptz, a int, b int);
		CREATE UNIQUE INDEX t_email_key ON ONLY public.t USING btree (lower(email)) INCLUDE (id) WHERE (deleted_at IS NULL);
		CREATE INDEX t_data_idx ON public.t USING gin (data jsonb_path_ops);
		CREATE INDEX IF NOT EXISTS t_ab_idx ON t (a DESC NULLS LAST, b);
		CREATE INDEX IF NOT EXISTS t_ab_idx ON t (a);
		CREATE INDEX ON t (a, (a + b));
		CREATE INDEX CONCURRENTLY t_hash ON t USING hash (email);
	`)
	r := rel(t, s, "public.t")
	var got []string
	for _, ix := range r.Indexes {
		got = append(got, ix.Name+": "+ix.Definition())
	}
	equalSlices(t, "indexes", got, []string{
		"t_email_key: UNIQUE btree (lower(email)) INCLUDE (id) WHERE deleted_at IS NULL",
		"t_data_idx: gin (data)",
		"t_ab_idx: btree (a, b)",
		"t_a_expr_idx: btree (a, a + b)",
		"t_hash: hash (email)",
	})
}

func TestCreateIndexNames(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, `
		CREATE TABLE orders (id int, user_id int, x int);
		CREATE INDEX ON orders (user_id);
		CREATE INDEX ON orders (user_id) WHERE x > 0;
		CREATE INDEX orders_user_id_idx2 ON orders (x);
		CREATE INDEX ON orders USING hash (user_id);
		CREATE INDEX orders_user_id_idx ON orders (id);
		CREATE INDEX IF NOT EXISTS orders_user_id_idx ON orders (id);
		CREATE INDEX orders ON orders (id);`)
	var got []string
	for _, ix := range rel(t, s, "public.orders").Indexes {
		got = append(got, ix.Name+": "+ix.Definition())
	}
	equalSlices(t, "indexes", got, []string{
		"orders_user_id_idx: btree (user_id)",
		"orders_user_id_idx1: btree (user_id) WHERE x > 0",
		"orders_user_id_idx2: btree (x)",
		"orders_user_id_idx3: hash (user_id)",
	})
	equalSlices(t, "warnings", warnings, []string{
		"line 7: index public.orders_user_id_idx: name already in use; statement skipped",
		"line 9: index public.orders: name already in use; statement skipped",
	})
}

func TestViews(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, `
		CREATE SCHEMA app;
		CREATE TABLE app.users (id bigint PRIMARY KEY, email text, org_id int);
		CREATE TABLE app.orgs (id int PRIMARY KEY, name varchar(50));
		CREATE TABLE app.orders (id bigint, user_id bigint, total numeric(10,2));
		SET search_path = app;
		CREATE VIEW v_join AS
			SELECT u.id, u.email AS mail, o.name, count(*) AS n, u.id::text, 1 + 1, now(),
			       CASE WHEN true THEN 1 END, coalesce(o.name, 'x'), app.users.org_id
			FROM users u JOIN orgs o ON o.id = u.org_id, app.users
			GROUP BY 1, 2, 3;
		CREATE VIEW v_cols (a, b) AS SELECT id, email, org_id FROM users;
		CREATE VIEW v_star AS SELECT * FROM orgs;
		CREATE VIEW v_cte AS
			WITH users AS (SELECT id, total FROM orders), big AS (SELECT * FROM users WHERE total > 100)
			SELECT b.id, b.total FROM big b
			WHERE EXISTS (SELECT 1 FROM app.orgs WHERE id = 1);
		CREATE VIEW v_sub AS
			SELECT s.id, s.email, (SELECT max(total) FROM orders o WHERE o.user_id = s.id) AS top
			FROM (SELECT id, email FROM users) s
			UNION ALL SELECT id, name, NULL FROM orgs;
		CREATE OR REPLACE VIEW v_star AS SELECT id FROM orgs;
		CREATE MATERIALIZED VIEW mv (k, cnt) AS SELECT org_id, count(*) FROM users GROUP BY org_id WITH NO DATA;
		CREATE VIEW v_values AS VALUES (1, 'a');
		COMMENT ON VIEW v_join IS 'joined';
		COMMENT ON MATERIALIZED VIEW app.mv IS 'counts';
		COMMENT ON COLUMN v_join.mail IS 'address';
	`)
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings)
	}
	type colWant struct{ name, typ string }
	tests := []struct {
		rel  string
		kind schema.Kind
		cols []colWant
		deps string
	}{
		{"app.v_join", schema.KindView, []colWant{
			{"id", "bigint"}, {"mail", "text"}, {"name", "character varying(50)"}, {"n", ""}, {"id", "text"},
			{"?column?", ""}, {"now", ""}, {"case", ""}, {"coalesce", ""}, {"org_id", "integer"},
		}, "[app.orgs app.users]"},
		{"app.v_cols", schema.KindView, []colWant{{"a", "bigint"}, {"b", "text"}, {"org_id", "integer"}}, "[app.users]"},
		{"app.v_star", schema.KindView, []colWant{{"id", "integer"}}, "[app.orgs]"},
		{"app.v_cte", schema.KindView, []colWant{{"id", "bigint"}, {"total", "numeric(10,2)"}}, "[app.orders app.orgs]"},
		{"app.v_sub", schema.KindView, []colWant{{"id", "bigint"}, {"email", "text"}, {"top", ""}},
			"[app.orders app.orgs app.users]"},
		{"app.mv", schema.KindMaterializedView, []colWant{{"k", "integer"}, {"cnt", ""}}, "[app.users]"},
		{"app.v_values", schema.KindView, []colWant{{"column1", ""}, {"column2", ""}}, "[]"},
	}
	for _, tt := range tests {
		r := rel(t, s, tt.rel)
		equal(t, tt.rel+" kind", r.Kind, tt.kind)
		var got []colWant
		for _, c := range r.Columns {
			got = append(got, colWant{c.Name, c.Type})
		}
		equal(t, tt.rel+" columns", fmt.Sprint(got), fmt.Sprint(tt.cols))
		equal(t, tt.rel+" deps", fmt.Sprint(r.DependsOn), tt.deps)
	}
	v := rel(t, s, "app.v_join")
	equal(t, "v_join comment", v.Comment, "joined")
	equal(t, "v_join.mail comment", col(t, v, "mail").Comment, "address")
	equal(t, "mv comment", rel(t, s, "app.mv").Comment, "counts")
}

func TestCreateTableAsKeepsFirstDefinition(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, `
		CREATE TABLE users (id int);
		CREATE VIEW v AS SELECT * FROM users;
		CREATE TABLE v AS SELECT 1 AS one;
		CREATE TABLE copy AS SELECT * FROM users;`)
	v := rel(t, s, "public.v")
	equal(t, "v.Kind", v.Kind, schema.KindView)
	equal(t, "v.DependsOn", fmt.Sprint(v.DependsOn), "[public.users]")
	equalSlices(t, "v columns", colNames(v), []string{"id"})
	equal(t, "copy.DependsOn", len(rel(t, s, "public.copy").DependsOn), 0)
	equalSlices(t, "warnings", warnings, []string{
		"line 4: relation public.v defined twice; keeping the first definition"})
}

func TestStarExpansion(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TABLE a (x int, y text);
		CREATE TABLE b (z date);
		CREATE VIEW v AS SELECT a.*, b.* FROM a, b;
		CREATE VIEW w AS SELECT * FROM a CROSS JOIN b;`)
	for _, name := range []string{"public.v", "public.w"} {
		r := rel(t, s, name)
		equalSlices(t, name+" columns", colNames(r), []string{"x", "y", "z"})
		equal(t, name+" z type", col(t, r, "z").Type, "date")
	}
}

func TestCommentsAndEnums(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TYPE mood AS ENUM ('sad', 'ok', 'happy');
		CREATE TYPE shop.state AS ENUM ();
		CREATE TYPE pair AS (a int, b int);
		CREATE TABLE people (name text, current_mood mood, st shop.state);
		COMMENT ON TABLE people IS 'Everyone.';
		COMMENT ON COLUMN public.people.name IS 'Full name.';
		COMMENT ON COLUMN people.missing IS 'ignored';
		COMMENT ON TABLE nowhere IS 'ignored';
		COMMENT ON FUNCTION f() IS 'ignored';`)
	equal(t, "enums", fmt.Sprint(s.Enums), "map[public.mood:[sad ok happy] shop.state:[]]")
	r := rel(t, s, "public.people")
	equal(t, "comment", r.Comment, "Everyone.")
	equal(t, "name comment", col(t, r, "name").Comment, "Full name.")
	equal(t, "mood type", col(t, r, "current_mood").Type, "mood")
	equal(t, "state type", col(t, r, "st").Type, "shop.state")
}

func TestQuotedTypes(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TYPE "Mood" AS ENUM ('sad', 'happy');
		CREATE TYPE "Billing".status AS ENUM ('open');
		CREATE TABLE p (m "Mood", ms public."Mood"[], st "Billing".status);`)
	equal(t, "enums", fmt.Sprint(s.Enums), "map[Billing.status:[open] public.Mood:[sad happy]]")
	r := rel(t, s, "public.p")
	for colName, want := range map[string]string{"m": "Mood", "ms": "Mood[]", "st": "Billing.status"} {
		c := col(t, r, colName)
		equal(t, colName+" type", c.Type, want)
		if s.EnumLabels(c.Type) == nil {
			t.Errorf("EnumLabels(%q) = nil", c.Type)
		}
	}
}

func TestSearchPath(t *testing.T) {
	t.Parallel()
	s, _ := parse(t, `
		CREATE TABLE a (id int PRIMARY KEY);
		SET search_path = sales, public;
		CREATE TYPE status AS ENUM ('x');
		CREATE TABLE b (id int, a_id int REFERENCES a, st status);
		CREATE INDEX b_idx ON b (id);
		SET search_path TO "$user", "Odd Name";
		CREATE TABLE c (b_id int REFERENCES sales.b (id));
		RESET search_path;
		CREATE TABLE d (id int);
		SELECT pg_catalog.set_config('search_path', 'hr, public', false);
		CREATE TABLE e (id int);
		SELECT pg_catalog.set_config('search_path', '', false);
		CREATE TABLE f (id int);`)
	equalSlices(t, "relations", relNames(s),
		[]string{"Odd Name.c", "hr.e", "public.a", "public.d", "public.f", "sales.b"})
	b := rel(t, s, "sales.b")
	equalSlices(t, "b.ForeignKeys", fkStrings(b), []string{"b_a_id_fkey: (a_id) -> public.a (id)"})
	equal(t, "b.st type", col(t, b, "st").Type, "sales.status")
	equal(t, "b index", len(b.Indexes), 1)
}

func TestPreprocessAndWarnings(t *testing.T) {
	t.Parallel()
	sql := "\\restrict abc\n" + // line 1
		"CREATE TABLE t (id int);\n" + // line 2
		"COPY public.t (id) FROM stdin;\n" + // line 3
		"1\n" + // line 4
		"CREATE TABLE not_a_table (x int);\n" + // line 5: data, not SQL
		"\\.\n" + // line 6
		"\\connect other\n" + // line 7
		"CREATE TABLE u (\n" + // line 8
		"  id int,,\n" + // line 9: syntax error
		"  x int);\n" + // line 10
		"CREATE FUNCTION f() RETURNS int LANGUAGE sql AS $$ SELECT 1; CREATE TABLE inner_t (x int); $$;\n" +
		"CREATE TRIGGER trg AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION f();\n" +
		"GRANT SELECT ON t TO PUBLIC;\n" +
		"CREATE SEQUENCE s;\n" +
		"CREATE EXTENSION IF NOT EXISTS pgcrypto;\n" +
		"ALTER TABLE t OWNER TO x;\n" +
		"\\unrestrict abc\n"
	s, warnings := parse(t, sql)
	equalSlices(t, "relations", relNames(s), []string{"public.t"})
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "line 9:") {
		t.Errorf("warnings = %q, want one for line 9", warnings)
	}
}

func TestUnterminatedLiteralFallsBack(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, "CREATE TABLE a (id int);\nCREATE TABLE b (x text DEFAULT 'oops);\n")
	equalSlices(t, "relations", relNames(s), []string{"public.a"})
	if len(warnings) == 0 {
		t.Error("want a warning for the broken statement")
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		sql  string
	}{
		{"empty", ""},
		{"only comments", "-- a\n/* b */\n"},
		{"only garbage", "this is not sql; neither is this;"},
		{"meta-commands only", "\\connect db\n\\restrict x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(context.Background(), []byte(tt.sql), Options{})
			if !errors.Is(err, ErrNoStatements) {
				t.Fatalf("err = %v, want ErrNoStatements", err)
			}
		})
	}
}

func TestParseCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Parse(ctx, []byte("CREATE TABLE t (id int);"), Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestStatementLimits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, stmt, warning string
	}{
		{
			name:    "too many bytes",
			stmt:    "CREATE FUNCTION f() RETURNS int LANGUAGE sql AS $$" + strings.Repeat("x", maxStatementBytes) + "$$;",
			warning: fmt.Sprintf("line 2: statement of %d bytes skipped: too long", maxStatementBytes+52),
		},
		{
			name:    "too many tokens",
			stmt:    "CREATE VIEW v AS SELECT 1" + strings.Repeat(",1", maxStatementTokens/2) + ";",
			warning: fmt.Sprintf("line 2: statement of more than %d tokens skipped: too long", maxStatementTokens),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, warnings := parse(t, "CREATE TABLE a (id int);\n"+tt.stmt+"\nCREATE TABLE b (id int);\n")
			equalSlices(t, "relations", relNames(s), []string{"public.a", "public.b"})
			equalSlices(t, "warnings", warnings, []string{tt.warning})
		})
	}
}

func TestColumnLimit(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("CREATE TABLE wide (")
	for i := range maxColumns + 5 {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "c%d int", i)
	}
	b.WriteString(");\nCREATE TABLE copy (LIKE wide, extra int);\nCREATE VIEW v AS SELECT * FROM wide, copy;")
	s, warnings := parse(t, b.String())
	for _, name := range []string{"public.wide", "public.copy", "public.v"} {
		equal(t, name+" columns", len(rel(t, s, name).Columns), maxColumns)
	}
	// One warning per table; the view's select list is cut silently.
	if len(warnings) != 2 {
		t.Errorf("warnings = %d, want one per table: %q", len(warnings), warnings)
	}
}

func TestDeterministic(t *testing.T) {
	t.Parallel()
	sql := "CREATE TABLE z.b (x int); CREATE TABLE a.c (x int); CREATE TABLE a.b (x int); CREATE TABLE public.a (x int);"
	s, _ := parse(t, sql)
	equalSlices(t, "relations", relNames(s), []string{"a.b", "a.c", "public.a", "z.b"})
}

func readTestdata(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestShop checks the pg_dump of testdata/shop.ddl.sql against facts of the
// source DDL.
func TestShop(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, string(readTestdata(t, "shop.sql")))
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings)
	}
	kinds := map[schema.Kind]int{}
	fks, indexes := 0, 0
	for _, r := range s.Relations {
		kinds[r.Kind]++
		fks += len(r.ForeignKeys)
		indexes += len(r.Indexes)
	}
	equal(t, "relations", len(s.Relations), 55)
	equal(t, "tables", kinds[schema.KindTable], 49)
	equal(t, "partitioned tables", kinds[schema.KindPartitionedTable], 1)
	equal(t, "views", kinds[schema.KindView], 4)
	equal(t, "materialized views", kinds[schema.KindMaterializedView], 1)
	equal(t, "foreign keys", fks, 72)
	equal(t, "indexes", indexes, 18)
	equal(t, "enums", len(s.Enums), 3)

	// The reference cycle users -> addresses -> users.
	equalSlices(t, "users FKs", fkStrings(rel(t, s, "auth.users")),
		[]string{"users_default_address_id_fkey: (default_address_id) -> public.addresses (id) ON DELETE SET NULL"})
	equalSlices(t, "addresses FKs", fkStrings(rel(t, s, "public.addresses")),
		[]string{"addresses_user_id_fkey: (user_id) -> auth.users (id) ON DELETE CASCADE"})
	// Self-reference.
	equalSlices(t, "categories FKs", fkStrings(rel(t, s, "public.categories")),
		[]string{"categories_parent_id_fkey: (parent_id) -> public.categories (id) ON DELETE RESTRICT"})
	// Two references from one table to the same parent, and a composite FK.
	products := fkStrings(rel(t, s, "public.products"))
	for _, want := range []string{
		"products_created_by_fkey: (created_by) -> auth.users (id)",
		"products_updated_by_fkey: (updated_by) -> auth.users (id)",
	} {
		if !slices.Contains(products, want) {
			t.Errorf("products FKs %q lack %q", products, want)
		}
	}
	equalSlices(t, "stock_movements FKs", fkStrings(rel(t, s, "public.stock_movements")), []string{
		"stock_movements_inventory_fkey: (warehouse_id, variant_id) -> public.inventory (warehouse_id, variant_id) ON UPDATE CASCADE",
		"stock_movements_moved_by_fkey: (moved_by) -> auth.users (id)",
	})

	equal(t, "order_summary deps", fmt.Sprint(rel(t, s, "public.order_summary").DependsOn),
		"[auth.users public.addresses public.order_items public.orders]")
	equal(t, "top_products deps", fmt.Sprint(rel(t, s, "public.top_products").DependsOn),
		"[public.order_items public.product_variants public.products]")
	equal(t, "unpaid_invoices deps", fmt.Sprint(rel(t, s, "billing.unpaid_invoices").DependsOn),
		"[auth.users billing.invoices billing.payments]")

	events := rel(t, s, "public.events")
	equal(t, "events kind", events.Kind, schema.KindPartitionedTable)
	for _, p := range []string{"public.events_2025", "public.events_2026", "public.events_default"} {
		equal(t, p+" partition of", fmt.Sprint(rel(t, s, p).PartitionOf), "public.events")
	}
	equal(t, "login_audit inherits", fmt.Sprint(rel(t, s, "auth.login_audit").Inherits), "[public.audit_entries]")

	settings := rel(t, s, "public.settings")
	equal(t, "settings has no FKs", len(settings.ForeignKeys), 0)
	equal(t, "settings comment", settings.Comment, "Global key/value settings.")

	items := rel(t, s, "public.order_items")
	equal(t, "line_total generated", col(t, items, "line_total").Generated, "quantity::numeric * unit_price")
	equal(t, "order status default", col(t, rel(t, s, "public.orders"), "status").Default, "'draft'::order_status")
	equal(t, "suppliers id default", col(t, rel(t, s, "public.suppliers"), "id").Default,
		"nextval('suppliers_id_seq'::regclass)")
}

// TestLarge checks that the generated large schema parses quickly and
// without warnings.
func TestLarge(t *testing.T) {
	t.Parallel()
	src := readTestdata(t, "large.sql")
	start := time.Now()
	s, warnings := parse(t, string(src))
	elapsed := time.Since(start)
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings[:min(5, len(warnings))])
	}
	tables := 0
	for _, r := range s.Relations {
		if !r.Kind.IsView() {
			tables++
		}
	}
	if tables < 200 {
		t.Errorf("tables = %d, want at least 200", tables)
	}
	t.Logf("parsed %d relations from %d bytes in %v", len(s.Relations), len(src), elapsed)
}

func BenchmarkParseLarge(b *testing.B) {
	src := readTestdata(b, "large.sql")
	for b.Loop() {
		if _, err := Parse(context.Background(), src, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"CREATE TABLE t (id int PRIMARY KEY, p int REFERENCES t);",
		"CREATE VIEW v AS WITH x AS (SELECT 1) SELECT * FROM x, (SELECT a FROM b) s;",
		"ALTER TABLE ONLY a ATTACH PARTITION b DEFAULT; CREATE INDEX ON a ((x+1)) WHERE y;",
		"COPY t FROM stdin;\n1\n\\.\n\\connect x\nCOMMENT ON COLUMN a.b.c IS 'x';",
		"SET search_path = ''; SELECT set_config('search_path', '\"', false); CREATE TYPE e AS ENUM ('a');",
		"CREATE TABLE p (a int) PARTITION BY LIST (a); CREATE TABLE c PARTITION OF p FOR VALUES IN (1) INHERITS (p);",
		"CREATE TABLE x (a interval(99), b numeric(1,2,3), c t.u.v.w, d int[3][4]);",
		"CREATE TABLE a ('",
		"COMMENT ON TABLE a IS E'\\'\nCOPY a FROM stdin;\n'; COPY t FROM STDIN (FORMAT csv);\n1\n\\.\n",
		"CREATE FUNCTION f() AS $a$\n\\x\n$a$; /* /* */ COPY */ CREATE TEMP TABLE t (a \"char\"); CREATE INDEX ON t (a);",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		if len(src) > 1<<16 {
			return
		}
		s, err := Parse(context.Background(), src, Options{Warn: func(string) {}})
		if err != nil {
			return
		}
		for i, r := range s.Relations {
			if r.Name.Schema == "" {
				t.Fatalf("relation %d has no schema", i)
			}
			if i > 0 && compareNames(s.Relations[i-1].Name, r.Name) >= 0 {
				t.Fatalf("relations not sorted at %d", i)
			}
		}
	})
}
