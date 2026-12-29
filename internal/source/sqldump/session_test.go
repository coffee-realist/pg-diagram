package sqldump

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// base is a small schema the migration tests start from: a parent with a
// primary key, unique and index, a child referencing it, a view over both
// and an enum.
const base = `
	CREATE TYPE mood AS ENUM ('sad', 'ok');
	CREATE TABLE p (id int CONSTRAINT p_pk PRIMARY KEY, code text CONSTRAINT p_code_key UNIQUE, m mood, n int CHECK (n > 0));
	CREATE INDEX p_m_idx ON p (m) INCLUDE (code);
	CREATE INDEX p_lower_idx ON p (lower(code));
	CREATE TABLE c (id int PRIMARY KEY, p_id int CONSTRAINT c_p_fk REFERENCES p (id), p_code text REFERENCES p (code), q_id int REFERENCES p);
	CREATE VIEW v AS SELECT p.id, c.id AS cid FROM p JOIN c ON c.p_id = p.id;
	CREATE VIEW vv AS SELECT * FROM v;
`

func indexNames(r *schema.Relation) []string {
	out := []string{}
	for _, ix := range r.Indexes {
		out = append(out, ix.Name+fmt.Sprint(ix.Columns, ix.Include))
	}
	return out
}

func TestDropRelations(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE gone (id int);
		CREATE TABLE parted (id int) PARTITION BY LIST (id);
		CREATE TABLE parted_1 PARTITION OF parted FOR VALUES IN (1);
		CREATE TABLE kid () INHERITS (parted_1);
		CREATE MATERIALIZED VIEW mv AS SELECT 1 AS one;
		CREATE FOREIGN TABLE ft (a int) SERVER srv;
		DROP TABLE p CASCADE;
		DROP TABLE IF EXISTS nope, gone;
		DROP TABLE parted;
		DROP MATERIALIZED VIEW mv;
		DROP FOREIGN TABLE IF EXISTS ft;
		DROP VIEW c;
		DROP TABLE missing;
		CREATE TABLE p (x int);
	`)
	equalSlices(t, "relations", relNames(s), []string{"public.c", "public.p"})
	c := rel(t, s, "public.c")
	equalSlices(t, "c foreign keys", fkStrings(c), []string{})
	equalSlices(t, "p columns", colNames(rel(t, s, "public.p")), []string{"x"})
	equalSlices(t, "warnings", warnings, []string{
		"line 21: public.c is a table; not dropped",
		"line 22: relation public.missing does not exist; ignored",
	})
}

func TestDropIndexTypeSchema(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE crm.a (id int, m public.mood);
		CREATE INDEX a_idx ON crm.a (id);
		CREATE TYPE crm.kind AS ENUM ('x');
		CREATE TABLE b (a_id int REFERENCES crm.a (id), k crm.kind, m mood[]);
		CREATE VIEW crm.av AS SELECT * FROM b;
		DROP INDEX p_m_idx, IF_GONE;
		DROP INDEX CONCURRENTLY IF EXISTS crm.a_idx, nope;
		DROP TYPE IF EXISTS mood, unknown_type CASCADE;
		DROP SCHEMA crm CASCADE;
		DROP SCHEMA never_seen;
		CREATE INDEX p_m_idx ON p (code);
	`)
	p := rel(t, s, "public.p")
	equalSlices(t, "p indexes", indexNames(p), []string{"p_lower_idx[lower(code)] []", "p_m_idx[code] []"})
	equalSlices(t, "p columns", colNames(p), []string{"id", "code", "n"})
	b := rel(t, s, "public.b")
	equalSlices(t, "b columns", colNames(b), []string{"a_id"})
	equalSlices(t, "b foreign keys", fkStrings(b), []string{})
	equalSlices(t, "relations", relNames(s), []string{"public.b", "public.c", "public.p", "public.v", "public.vv"})
	if len(s.Enums) != 0 {
		t.Errorf("enums %v, want none", s.Enums)
	}
	equalSlices(t, "warnings", warnings, []string{"line 15: index if_gone does not exist; ignored"})
}

func TestRenameRelation(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE parted (id int) PARTITION BY LIST (id);
		CREATE TABLE parted_1 PARTITION OF parted FOR VALUES IN (1);
		CREATE TABLE kid () INHERITS (p);
		ALTER TABLE p RENAME TO r;
		ALTER TABLE parted RENAME TO whole;
		ALTER VIEW IF EXISTS nope RENAME TO x;
		ALTER TABLE nope RENAME TO x;
		ALTER TABLE c RENAME TO r;
		ALTER TABLE c SET SCHEMA crm;
		ALTER VIEW v SET SCHEMA crm;
		ALTER INDEX p_m_idx RENAME TO r_m_idx;
		ALTER INDEX p_pk RENAME TO r_pk;
		ALTER INDEX nope RENAME TO x;
	`)
	equalSlices(t, "relations", relNames(s), []string{"crm.c", "crm.v", "public.kid", "public.parted_1", "public.r", "public.vv", "public.whole"})
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "crm.c")), []string{
		"c_p_fk: (p_id) -> public.r (id)", "c_p_code_fkey: (p_code) -> public.r (code)", "c_q_id_fkey: (q_id) -> public.r (id)",
	})
	equalSlices(t, "v depends", nameStrings(rel(t, s, "crm.v").DependsOn), []string{"crm.c", "public.r"})
	equalSlices(t, "vv depends", nameStrings(rel(t, s, "public.vv").DependsOn), []string{"crm.v"})
	equal(t, "partition of", fmt.Sprint(rel(t, s, "public.parted_1").PartitionOf), "public.whole")
	equalSlices(t, "inherits", nameStrings(rel(t, s, "public.kid").Inherits), []string{"public.r"})
	equalSlices(t, "r indexes", indexNames(rel(t, s, "public.r")), []string{"r_m_idx[m] [code]", "p_lower_idx[lower(code)] []"})
	equalSlices(t, "warnings", warnings, []string{
		"line 16: relation public.nope does not exist; ignored",
		"line 17: name public.r already in use; public.c not renamed",
		"line 22: index nope does not exist; ignored",
	})
	// The renamed primary key is dropped by its new name.
	s, warnings = parse(t, base+`ALTER INDEX p_pk RENAME TO r_pk; ALTER TABLE p DROP CONSTRAINT r_pk CASCADE;`)
	equalSlices(t, "p key", rel(t, s, "public.p").PrimaryKey, nil)
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "public.c")), []string{"c_p_code_fkey: (p_code) -> public.p (code)"})
	equalSlices(t, "warnings", warnings, nil)
}

func nameStrings(ns []schema.Name) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.String()
	}
	return out
}

func TestRenameColumnAndConstraint(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE kid () INHERITS (p);
		ALTER TABLE p RENAME COLUMN id TO pid;
		ALTER TABLE p RENAME code TO label;
		ALTER TABLE p RENAME m TO label;
		ALTER TABLE p RENAME nope TO x;
		ALTER TABLE IF EXISTS nope RENAME a TO b;
		ALTER TABLE c RENAME CONSTRAINT c_p_fk TO c_parent_fk;
		ALTER TABLE p RENAME CONSTRAINT p_code_key TO p_label_key;
		ALTER TABLE p RENAME CONSTRAINT p_n_check TO p_n_positive;
		ALTER TABLE p RENAME CONSTRAINT nope TO x;
	`)
	p := rel(t, s, "public.p")
	equalSlices(t, "p columns", colNames(p), []string{"pid", "label", "m", "n"})
	equalSlices(t, "p key", p.PrimaryKey, []string{"pid"})
	equal(t, "p uniques", fmt.Sprint(p.Uniques), "[{p_label_key [label]}]")
	equalSlices(t, "p indexes", indexNames(p), []string{"p_m_idx[m] [label]", "p_lower_idx[lower(code)] []"})
	equalSlices(t, "kid columns", colNames(rel(t, s, "public.kid")), []string{"pid", "label", "m", "n"})
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "public.c")), []string{
		"c_parent_fk: (p_id) -> public.p (pid)", "c_p_code_fkey: (p_code) -> public.p (label)", "c_q_id_fkey: (q_id) -> public.p (pid)",
	})
	equalSlices(t, "warnings", warnings, []string{
		"line 13: column label of public.p already exists; not renamed",
		"line 14: column nope of public.p does not exist; ignored",
		"line 19: constraint nope of public.p does not exist; ignored",
	})
}

func TestAlterTableDrops(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE kid () INHERITS (p);
		ALTER TABLE p DROP COLUMN code, DROP COLUMN IF EXISTS nope, DROP COLUMN gone;
		ALTER TABLE p ALTER COLUMN n TYPE bigint, ALTER m SET DATA TYPE varchar(10), ALTER nope TYPE int;
		ALTER TABLE p DROP CONSTRAINT p_n_check, DROP CONSTRAINT IF EXISTS nope, DROP CONSTRAINT gone;
		ALTER TABLE missing DROP COLUMN a;
		ALTER TABLE IF EXISTS missing DROP COLUMN a;
		ALTER TABLE missing OWNER TO x;
	`)
	p := rel(t, s, "public.p")
	equalSlices(t, "p columns", colNames(p), []string{"id", "m", "n"})
	equal(t, "p uniques", len(p.Uniques), 0)
	equalSlices(t, "p indexes", indexNames(p), []string{"p_lower_idx[lower(code)] []"})
	equal(t, "n type", col(t, p, "n").Type, "bigint")
	equal(t, "m type", col(t, p, "m").Type, "character varying(10)")
	kid := rel(t, s, "public.kid")
	equalSlices(t, "kid columns", colNames(kid), []string{"id", "m", "n"})
	equal(t, "kid n type", col(t, kid, "n").Type, "bigint")
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "public.c")), []string{"c_p_fk: (p_id) -> public.p (id)", "c_q_id_fkey: (q_id) -> public.p (id)"})
	equalSlices(t, "warnings", warnings, []string{
		"line 11: column gone of public.p does not exist; ignored",
		"line 12: column nope of public.p does not exist; ignored",
		"line 13: constraint gone of public.p does not exist; ignored",
		"line 14: relation public.missing does not exist; ignored",
	})

	// Dropping a key column drops the key and the foreign keys that use it,
	// "REFERENCES p" alone included.
	s, _ = parse(t, base+`ALTER TABLE p DROP COLUMN id CASCADE; ALTER TABLE c DROP CONSTRAINT c_p_code_fkey;`)
	equalSlices(t, "p key", rel(t, s, "public.p").PrimaryKey, nil)
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "public.c")), []string{})
	s, _ = parse(t, base+`ALTER TABLE p DROP CONSTRAINT p_code_key CASCADE;`)
	equalSlices(t, "c foreign keys", fkStrings(rel(t, s, "public.c")), []string{"c_p_fk: (p_id) -> public.p (id)", "c_q_id_fkey: (q_id) -> public.p (id)"})
}

func TestAlterEnum(t *testing.T) {
	t.Parallel()
	s, warnings := parse(t, base+`
		CREATE TABLE crm.t (m public.mood[], k mood);
		ALTER TYPE mood ADD VALUE 'happy';
		ALTER TYPE mood ADD VALUE 'meh' BEFORE 'ok';
		ALTER TYPE public.mood ADD VALUE 'glad' AFTER 'sad';
		ALTER TYPE mood ADD VALUE IF NOT EXISTS 'ok';
		ALTER TYPE mood ADD VALUE 'ok';
		ALTER TYPE mood ADD VALUE 'x' AFTER 'nope';
		ALTER TYPE mood RENAME VALUE 'sad' TO 'blue';
		ALTER TYPE mood RENAME VALUE 'nope' TO 'x';
		ALTER TYPE untracked ADD VALUE 'x';
		ALTER TYPE mood RENAME TO feeling;
	`)
	equal(t, "enums", fmt.Sprint(s.Enums), "map[public.feeling:[blue glad meh ok happy]]")
	equal(t, "p.m type", col(t, rel(t, s, "public.p"), "m").Type, "feeling")
	tt := rel(t, s, "crm.t")
	equal(t, "t.m type", col(t, tt, "m").Type, "feeling[]")
	equal(t, "t.k type", col(t, tt, "k").Type, "feeling")
	equalSlices(t, "warnings", warnings, []string{
		"line 15: enum public.mood already has label ok; not added",
		"line 16: label nope of enum public.mood does not exist; ignored",
		"line 18: label nope of enum public.mood does not exist; ignored",
	})
}

func TestSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var warnings []string
	s := NewSession(Options{Warn: func(m string) { warnings = append(warnings, m) }})
	apply := func(sql string, want int) {
		t.Helper()
		n, err := s.Apply(ctx, []byte(sql))
		if err != nil || n != want {
			t.Fatalf("Apply = %d, %v; want %d statements", n, err, want)
		}
	}
	apply(`SET search_path = crm; CREATE TABLE a (id int); CREATE TABLE b (a_id int REFERENCES a);`, 3)
	first := s.Schema()
	equalSlices(t, "first relations", relNames(first), []string{"crm.a", "crm.b"})
	equalSlices(t, "first fk", fkStrings(rel(t, first, "crm.b")), []string{"b_a_id_fkey: (a_id) -> crm.a ()"})
	if s.TakeRenames() != nil {
		t.Error("renames before any rename")
	}

	// The search path is reset: unqualified names go to public again. The
	// deferred key of b resolves now that a has a primary key.
	apply(`CREATE TABLE c (id int);
		ALTER TABLE crm.a ADD PRIMARY KEY (id);
		ALTER TABLE crm.a RENAME TO a2;
		ALTER TABLE crm.a2 RENAME id TO key;
		ALTER TABLE c SET SCHEMA crm;
		this is not sql;`, 5)
	second := s.Schema()
	equalSlices(t, "second relations", relNames(second), []string{"crm.a2", "crm.b", "crm.c"})
	equalSlices(t, "second fk", fkStrings(rel(t, second, "crm.b")), []string{"b_a_id_fkey: (a_id) -> crm.a2 (key)"})
	want := []Rename{
		{Relation: schema.Name{Schema: "crm", Name: "a2"}, OldRelation: schema.Name{Schema: "crm", Name: "a"}},
		{Relation: schema.Name{Schema: "crm", Name: "a2"}, Column: "key", OldColumn: "id"},
		{Relation: schema.Name{Schema: "crm", Name: "c"}, OldRelation: schema.Name{Schema: "public", Name: "c"}},
	}
	if got := s.TakeRenames(); !slices.Equal(got, want) {
		t.Errorf("renames %+v, want %+v", got, want)
	}
	if got := s.TakeRenames(); got != nil {
		t.Errorf("renames taken twice: %+v", got)
	}

	// Earlier copies stay as they were.
	equalSlices(t, "first relations later", relNames(first), []string{"crm.a", "crm.b"})
	equalSlices(t, "first fk later", fkStrings(rel(t, first, "crm.b")), []string{"b_a_id_fkey: (a_id) -> crm.a ()"})
	second.Relations[0].Columns[0].Name = "changed"
	equal(t, "session after copy changed", col(t, rel(t, s.Schema(), "crm.a2"), "key").Type, "integer")

	// The unresolved key was reported once, with the first copy; warnings
	// name lines of the text applied.
	equalSlices(t, "warnings", warnings, []string{
		"foreign key b_a_id_fkey of crm.b: referenced table crm.a has no matching primary key",
		"line 6: statement skipped: syntax error at or near \"this\"",
	})

	if n, err := s.Apply(ctx, []byte("-- nothing")); n != 0 || err != nil {
		t.Errorf("empty Apply = %d, %v", n, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Apply(canceled, []byte("CREATE TABLE d (id int);")); err == nil {
		t.Error("Apply with a canceled context succeeded")
	}
}
