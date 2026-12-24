package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/source/catalog"
	"github.com/coffee-realist/pg-diagram/internal/source/sqldump"
)

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLoad(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		input   string
		want    string // first relation
		wantErr bool
	}{
		{name: "sql", input: "CREATE TABLE t (id int);", want: "public.t"},
		{name: "json", input: ` {"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[]}]}`, want: "s.t"},
		{name: "json after byte order mark", input: "\xef\xbb\xbf\n{\"relations\":[{\"name\":{\"schema\":\"s\",\"name\":\"u\"},\"kind\":\"view\"}]}", want: "s.u"},
		{name: "bad json", input: `{"relations": [`, wantErr: true},
		{name: "no statements", input: "-- nothing here\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, err := Load(context.Background(), strings.NewReader(tt.input), Options{})
			if tt.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Relations[0].Name.String(); got != tt.want {
				t.Errorf("first relation = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestLoadTooLarge(t *testing.T) {
	t.Parallel()
	_, err := load(context.Background(), strings.NewReader(strings.Repeat("x", 101)), Options{}, 100)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if _, err := load(context.Background(), strings.NewReader("CREATE TABLE t ();"), Options{}, 100); err != nil {
		t.Fatalf("input under the limit: %v", err)
	}
}

func TestLoadReadError(t *testing.T) {
	t.Parallel()
	_, err := Load(context.Background(), iotest.ErrReader(errors.New("boom")), Options{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want the read error", err)
	}
}

func TestLoadFile(t *testing.T) {
	t.Parallel()
	s, err := LoadFile(context.Background(), filepath.Join("..", "..", "testdata", "shop.json"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Relations) == 0 {
		t.Fatal("no relations")
	}
	missing := filepath.Join(t.TempDir(), "missing.sql")
	_, err = LoadFile(context.Background(), missing, Options{})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
	if n := strings.Count(err.Error(), missing); n != 1 {
		t.Errorf("err = %v: path appears %d times, want once", err, n)
	}
	empty := filepath.Join(t.TempDir(), "empty.sql")
	if err := os.WriteFile(empty, []byte("-- nothing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadFile(context.Background(), empty, Options{})
	if !errors.Is(err, sqldump.ErrNoStatements) {
		t.Fatalf("err = %v, want ErrNoStatements", err)
	}
	if n := strings.Count(err.Error(), empty); n != 1 {
		t.Errorf("err = %v: path appears %d times, want once", err, n)
	}
}

// TestDumpJSONRoundTrip checks that what inspect --json prints for a SQL
// dump loads again, including foreign keys whose referenced key is unknown.
func TestDumpJSONRoundTrip(t *testing.T) {
	t.Parallel()
	fromSQL, err := Load(context.Background(), strings.NewReader(`
		CREATE TABLE nopk (id int);
		CREATE TABLE orders (id int PRIMARY KEY, user_id int REFERENCES accounts, n int REFERENCES nopk);`),
		Options{Warn: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := json.Marshal(fromSQL)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := Load(context.Background(), bytes.NewReader(doc), Options{})
	if err != nil {
		t.Fatalf("loading the JSON of a SQL dump: %v\n%s", err, doc)
	}
	orders := fromJSON.Relation(schema.Name{Schema: "public", Name: "orders"})
	if orders == nil {
		t.Fatalf("relation public.orders lost: %v", names(fromJSON))
	}
	if got := foreignKeys(orders); !slices.Equal(got, foreignKeys(fromSQL.Relation(orders.Name))) || len(got) != 2 {
		t.Errorf("foreign keys = %q, want the two of the SQL dump", got)
	}
}

// TestDumpAndCatalogAgree checks that the SQL dump and the catalog query of
// the same database give the same model where both sources carry the same
// facts. Types and defaults are compared only where the dump spells them
// the way format_type and pg_get_expr do; views get column types only for
// plain column references.
func TestDumpAndCatalogAgree(t *testing.T) {
	t.Parallel()
	var warnings []string
	fromSQL, err := sqldump.Parse(context.Background(), testdata(t, "shop.sql"),
		sqldump.Options{Warn: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings on a pg_dump file: %q", warnings)
	}
	fromJSON, err := catalog.Parse(testdata(t, "shop.json"))
	if err != nil {
		t.Fatal(err)
	}

	if got, want := names(fromSQL), names(fromJSON); !slices.Equal(got, want) {
		t.Fatalf("relations differ:\n sql:  %v\n json: %v", got, want)
	}
	for i, a := range fromSQL.Relations {
		b := fromJSON.Relations[i]
		t.Run(a.Name.String(), func(t *testing.T) {
			compareRelations(t, a, b)
		})
	}
	if fmt.Sprint(fromSQL.Enums) != fmt.Sprint(fromJSON.Enums) {
		t.Errorf("enums differ:\n sql:  %v\n json: %v", fromSQL.Enums, fromJSON.Enums)
	}
}

func compareRelations(t *testing.T, a, b *schema.Relation) {
	t.Helper()
	if a.Kind != b.Kind {
		t.Errorf("kind: sql %v, json %v", a.Kind, b.Kind)
	}
	if a.Comment != b.Comment {
		t.Errorf("comment: sql %q, json %q", a.Comment, b.Comment)
	}
	if got, want := columnNames(a), columnNames(b); !slices.Equal(got, want) {
		t.Fatalf("columns: sql %v, json %v", got, want)
	}
	for j := range a.Columns {
		ca, cb := a.Columns[j], b.Columns[j]
		if ca.Comment != cb.Comment {
			t.Errorf("column %s comment: sql %q, json %q", ca.Name, ca.Comment, cb.Comment)
		}
		if a.Kind.IsView() {
			// The dump has no types for computed view columns.
			if ca.Type != "" && ca.Type != cb.Type {
				t.Errorf("view column %s type: sql %q, json %q", ca.Name, ca.Type, cb.Type)
			}
			continue
		}
		if ca.Type != cb.Type {
			t.Errorf("column %s type: sql %q, json %q", ca.Name, ca.Type, cb.Type)
		}
		if ca.NotNull != cb.NotNull {
			t.Errorf("column %s not null: sql %v, json %v", ca.Name, ca.NotNull, cb.NotNull)
		}
		if (ca.Default == "") != (cb.Default == "") {
			t.Errorf("column %s default: sql %q, json %q", ca.Name, ca.Default, cb.Default)
		}
		if (ca.Generated == "identity") != (cb.Generated == "identity") || (ca.Generated == "") != (cb.Generated == "") {
			t.Errorf("column %s generated: sql %q, json %q", ca.Name, ca.Generated, cb.Generated)
		}
	}
	if !slices.Equal(a.PrimaryKey, b.PrimaryKey) {
		t.Errorf("primary key: sql %v, json %v", a.PrimaryKey, b.PrimaryKey)
	}
	if got, want := uniques(a), uniques(b); !slices.Equal(got, want) {
		t.Errorf("uniques: sql %v, json %v", got, want)
	}
	if got, want := foreignKeys(a), foreignKeys(b); !slices.Equal(got, want) {
		t.Errorf("foreign keys:\n sql:  %v\n json: %v", got, want)
	}
	if got, want := indexes(a), indexes(b); !slices.Equal(got, want) {
		t.Errorf("indexes:\n sql:  %v\n json: %v", got, want)
	}
	if fmt.Sprint(a.DependsOn) != fmt.Sprint(b.DependsOn) {
		t.Errorf("depends on: sql %v, json %v", a.DependsOn, b.DependsOn)
	}
	if fmt.Sprint(a.PartitionOf) != fmt.Sprint(b.PartitionOf) && (a.PartitionOf == nil || b.PartitionOf == nil || *a.PartitionOf != *b.PartitionOf) {
		t.Errorf("partition of: sql %v, json %v", a.PartitionOf, b.PartitionOf)
	}
	if fmt.Sprint(a.Inherits) != fmt.Sprint(b.Inherits) {
		t.Errorf("inherits: sql %v, json %v", a.Inherits, b.Inherits)
	}
}

func names(s *schema.Schema) []string {
	out := make([]string, len(s.Relations))
	for i, r := range s.Relations {
		out[i] = r.Name.String()
	}
	return out
}

func columnNames(r *schema.Relation) []string {
	out := make([]string, len(r.Columns))
	for i, c := range r.Columns {
		out[i] = c.Name
	}
	return out
}

func uniques(r *schema.Relation) []string {
	var out []string
	for _, u := range r.Uniques {
		out = append(out, u.Name+"("+strings.Join(u.Columns, ",")+")")
	}
	slices.Sort(out)
	return out
}

func foreignKeys(r *schema.Relation) []string {
	var out []string
	for _, fk := range r.ForeignKeys {
		out = append(out, fmt.Sprintf("%s(%s)->%s(%s) del=%q upd=%q", fk.Name,
			strings.Join(fk.Columns, ","), fk.RefTable, strings.Join(fk.RefColumns, ","), fk.OnDelete, fk.OnUpdate))
	}
	slices.Sort(out)
	return out
}

// indexes compares name, uniqueness, method, key count, INCLUDE columns
// and the presence of a predicate; key expressions and predicates are
// spelled differently by the deparser and pg_get_indexdef.
func indexes(r *schema.Relation) []string {
	var out []string
	for _, ix := range r.Indexes {
		out = append(out, fmt.Sprintf("%s unique=%v %s keys=%d include=%v where=%v", ix.Name,
			ix.Unique, ix.Method, len(ix.Columns), ix.Include, ix.Predicate != ""))
	}
	slices.Sort(out)
	return out
}
