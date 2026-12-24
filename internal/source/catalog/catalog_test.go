package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func TestParseShop(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "shop.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s.Relations); got != 55 {
		t.Errorf("relations = %d, want 55", got)
	}
	users := s.Relation(schema.Name{Schema: "auth", Name: "users"})
	if users == nil {
		t.Fatal("auth.users missing")
	}
	if users.Columns[0].Generated != "identity" || !users.Columns[0].NotNull {
		t.Errorf("users.id = %+v, want a NOT NULL identity column", users.Columns[0])
	}
	if len(users.Indexes) != 1 || users.Indexes[0].Columns[0] != "lower(email)" {
		t.Errorf("users indexes = %+v", users.Indexes)
	}
	mv := s.Relation(schema.Name{Schema: "billing", Name: "monthly_revenue"})
	if mv == nil || mv.Kind != schema.KindMaterializedView || len(mv.DependsOn) != 2 {
		t.Errorf("monthly_revenue = %+v", mv)
	}
	for i := 1; i < len(s.Relations); i++ {
		a, b := s.Relations[i-1].Name, s.Relations[i].Name
		if a.Schema > b.Schema || a.Schema == b.Schema && a.Name >= b.Name {
			t.Fatalf("relations not sorted: %s before %s", a, b)
		}
	}
}

// TestRoundTrip checks that the JSON written from a model reads back equal.
func TestRoundTrip(t *testing.T) {
	t.Parallel()
	parent := schema.Name{Schema: "s", Name: "p"}
	in := &schema.Schema{
		Relations: []*schema.Relation{{
			Name: parent, Kind: schema.KindPartitionedTable,
			Columns:    []schema.Column{{Name: "id", Type: "integer", NotNull: true, Generated: "identity"}},
			PrimaryKey: []string{"id"},
		}, {
			Name: schema.Name{Schema: "s", Name: "c"}, Kind: schema.KindTable, PartitionOf: &parent,
			Columns: []schema.Column{{Name: "id", Type: "integer"}, {Name: "p_id", Type: "integer"}},
			ForeignKeys: []schema.ForeignKey{{Name: "fk", Columns: []string{"p_id"}, RefTable: parent,
				RefColumns: []string{"id"}, OnDelete: "CASCADE"}},
			Indexes: []schema.Index{{Name: "ix", Method: "btree", Columns: []string{"lower(x)"}, Include: []string{"id"}, Predicate: "x"}},
		}},
		Enums: map[string][]string{"s.e": {"a", "b"}},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	// Parse sorts relations, so compare after the same order.
	in.Relations[0], in.Relations[1] = in.Relations[1], in.Relations[0]
	b, _ = json.Marshal(in)
	if string(b) != string(b2) {
		t.Errorf("round trip changed the document:\n in:  %s\n out: %s", b, b2)
	}
}

func TestParseNormalizes(t *testing.T) {
	t.Parallel()
	// Types as format_type prints them, and a foreign key whose referenced
	// key is unknown, as a SQL dump records "REFERENCES t" when t has no
	// primary key.
	doc := `{"relations":[{"name":{"schema":"public","name":"p"},"kind":"table","columns":[
		{"name":"m","type":"\"Mood\""},{"name":"ms","type":"\"Mood\"[]"},
		{"name":"st","type":"\"Billing\".\"Sta\"\"te\""},{"name":"c","type":"\"char\""},
		{"name":"v","type":"character varying(3)"}],
		"foreignKeys":[{"name":"f","columns":["m"],"refTable":{"schema":"public","name":"u"},"refColumns":[]}]}],
		"enums":{"public.Mood":["sad"],"Billing.Sta\"te":["open"]}}`
	s, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	cols := s.Relations[0].Columns
	want := []string{"Mood", "Mood[]", `Billing.Sta"te`, `"char"`, "character varying(3)"}
	for i, c := range cols {
		if c.Type != want[i] {
			t.Errorf("column %s: type %q, want %q", c.Name, c.Type, want[i])
		}
	}
	for _, c := range cols[:3] {
		if s.EnumLabels(c.Type) == nil {
			t.Errorf("EnumLabels(%q) = nil", c.Type)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	t.Parallel()
	const okRel = `{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a","type":"int"}]}`
	tests := []struct {
		name, doc, wantErr string
	}{
		{"not json", `{`, "decode"},
		{"trailing data", `{"relations":[]} {}`, "after the JSON document"},
		{"no relations", `{"tables":[]}`, "no \"relations\""},
		{"null relation", `{"relations":[null]}`, "is null"},
		{"empty name", `{"relations":[{"name":{"schema":"s","name":""},"kind":"table"}]}`, "incomplete name"},
		{"missing kind", `{"relations":[{"name":{"schema":"s","name":"t"}}]}`, "missing kind"},
		{"unknown kind", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"index"}]}`, "unknown relation kind"},
		{"duplicate", `{"relations":[` + okRel + `,` + okRel + `]}`, "appears twice"},
		{"unnamed column", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":""}]}]}`, "no name"},
		{"bad primary key", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],"primaryKey":["b"]}]}`, "primary key column"},
		{"fk arity", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],
			"foreignKeys":[{"name":"f","columns":["a"],"refTable":{"schema":"s","name":"u"},"refColumns":["x","y"]}]}]}`, "1 columns refer to 2"},
		{"fk without columns", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],
			"foreignKeys":[{"name":"f","columns":[],"refTable":{"schema":"s","name":"u"},"refColumns":[]}]}]}`, "0 columns refer to 0"},
		{"fk ref table", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],
			"foreignKeys":[{"name":"f","columns":["a"],"refTable":{"schema":"","name":"u"},"refColumns":["id"]}]}]}`, "incomplete name"},
		{"fk column", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],
			"foreignKeys":[{"name":"f","columns":["b"],"refTable":{"schema":"s","name":"u"},"refColumns":["id"]}]}]}`, "column \"b\" does not exist"},
		{"unnamed fk", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}],
			"foreignKeys":[{"columns":["a"],"refTable":{"schema":"s","name":"u"},"refColumns":["id"]}]}]}`, "without a name"},
		{"bad dependency", `{"relations":[{"name":{"schema":"s","name":"v"},"kind":"view","dependsOn":[{"name":"t"}]}]}`, "dependency"},
		{"bad partition parent", `{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","partitionOf":{"schema":"s"}}]}`, "partition parent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(tt.doc))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestQueryEmbedded(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"pg_catalog", "format_type", "pg_get_indexdef", "pg_rewrite", "json_build_object"} {
		if !strings.Contains(Query, want) {
			t.Errorf("Query lacks %q", want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"relations":[]}`))
	f.Add([]byte(`{"relations":[{"name":{"schema":"s","name":"t"},"kind":"table","columns":[{"name":"a"}]}]}`))
	f.Add([]byte(`{"relations":[{"name":{"schema":"s","name":"t"},"kind":"view","dependsOn":[{"schema":"s","name":"t"}]}],"enums":{"a":["b"]}}`))
	f.Fuzz(func(t *testing.T, src []byte) {
		s, err := Parse(src)
		if err != nil {
			return
		}
		if _, err := json.Marshal(s); err != nil {
			t.Fatalf("valid document does not marshal: %v", err)
		}
	})
}
