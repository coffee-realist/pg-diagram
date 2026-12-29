package schema

import (
	"slices"
	"strings"
	"testing"
)

func pub(name string) Name { return Name{Schema: "public", Name: name} }

// base is a small schema: users, and orders referring to it.
func base() *Schema {
	return &Schema{
		Relations: []*Relation{
			{Name: pub("orders"), Kind: KindTable, Columns: []Column{
				{Name: "id", Type: "bigint", NotNull: true},
				{Name: "user_id", Type: "bigint"},
				{Name: "note", Type: "text"},
			}, PrimaryKey: []string{"id"},
				ForeignKeys: []ForeignKey{{Name: "orders_user_id_fkey", Columns: []string{"user_id"}, RefTable: pub("users"), RefColumns: []string{"id"}}},
				Indexes:     []Index{{Name: "orders_user_idx", Method: "btree", Columns: []string{"user_id"}}}},
			{Name: pub("users"), Kind: KindTable, Columns: []Column{
				{Name: "id", Type: "bigint", NotNull: true},
				{Name: "email", Type: "text"},
			}, PrimaryKey: []string{"id"}},
		},
		Enums: map[string][]string{"public.mood": {"ok"}},
	}
}

func diffStrings(old, new *Schema, renames []Rename) []string {
	var out []string
	for _, c := range Diff(old, new, renames) {
		out = append(out, c.String())
	}
	return out
}

func TestDiff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		edit    func(s *Schema)
		renames []Rename
		want    []string
	}{
		{"nothing", func(*Schema) {}, nil, nil},
		{"columns and keys", func(s *Schema) {
			o := s.Relation(pub("orders"))
			o.Columns[1].NotNull = true
			o.Columns[1].Type = "integer"
			o.Columns = append(o.Columns[:2], Column{Name: "total", Type: "numeric"})
			o.Uniques = []Unique{{Name: "orders_total_key", Columns: []string{"total"}}}
			o.Indexes[0].Name = "orders_by_user"
		}, nil, []string{
			"alter column public.orders.user_id: bigint → integer, not null",
			"add column public.orders.total: numeric",
			"drop column public.orders.note",
			"add unique public.orders.orders_total_key: (total)",
			"rename index public.orders.orders_user_idx → orders_by_user",
		}},
		{"relations come and go", func(s *Schema) {
			s.Relations = s.Relations[:1]
			s.Relations[0].ForeignKeys = nil
			s.Relations = append(s.Relations, &Relation{Name: pub("v"), Kind: KindView, Columns: []Column{}})
		}, nil, []string{
			"drop foreignKey public.orders.orders_user_id_fkey: (user_id) → users(id)",
			"add relation public.v: view",
			"drop relation public.users: table",
		}},
		{"renames change nothing else", func(s *Schema) {
			u := s.Relation(pub("users"))
			u.Name = pub("customers")
			u.Columns[0].Name = "customer_id"
			u.PrimaryKey = []string{"customer_id"}
			o := s.Relation(pub("orders"))
			o.Columns[1].Name = "customer_id"
			o.ForeignKeys[0].Columns = []string{"customer_id"}
			o.ForeignKeys[0].RefTable = pub("customers")
			o.ForeignKeys[0].RefColumns = []string{"customer_id"}
			o.Indexes[0].Columns = []string{"customer_id"}
		}, []Rename{
			{Relation: pub("customers"), OldRelation: pub("users")},
			{Relation: pub("customers"), Column: "customer_id", OldColumn: "id"},
			{Relation: pub("orders"), Column: "customer_id", OldColumn: "user_id"},
		}, []string{
			"rename column public.orders.user_id → customer_id",
			"rename relation public.users → public.customers",
			"rename column public.customers.id → customer_id",
		}},
		{"without renames a rename is a drop and an add", func(s *Schema) {
			s.Relation(pub("users")).Name = pub("customers")
			s.Relation(pub("orders")).ForeignKeys[0].RefTable = pub("customers")
		}, nil, []string{
			"alter foreignKey public.orders.orders_user_id_fkey: (user_id) → customers(id)",
			"add relation public.customers: table",
			"drop relation public.users: table",
		}},
		{"chained renames", func(s *Schema) {
			s.Relation(pub("users")).Name = pub("people")
			s.Relation(pub("orders")).ForeignKeys[0].RefTable = pub("people")
		}, []Rename{
			{Relation: pub("customers"), OldRelation: pub("users")},
			{Relation: pub("people"), OldRelation: pub("customers")},
		}, []string{"rename relation public.users → public.people"}},
		{"renamed away and replaced", func(s *Schema) {
			o := s.Relation(pub("orders"))
			o.Columns[2].Name = "comment"
			o.Columns = append(o.Columns, Column{Name: "note", Type: "jsonb"})
		}, []Rename{{Relation: pub("orders"), Column: "comment", OldColumn: "note"}}, []string{
			"rename column public.orders.note → comment",
			"add column public.orders.note: jsonb",
		}},
		{"enums", func(s *Schema) {
			s.Enums = map[string][]string{"public.mood": {"ok", "bad"}, "public.size": {"s"}}
		}, nil, []string{
			"alter type public.mood: 'ok' | 'bad'",
			"add type public.size: 's'",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			old := base()
			s := base()
			tt.edit(s)
			got := diffStrings(old, s, tt.renames)
			if !slices.Equal(got, tt.want) {
				t.Errorf("Diff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestDiffFromEmpty(t *testing.T) {
	t.Parallel()
	got := diffStrings(&Schema{}, base(), nil)
	want := []string{"add relation public.orders: table", "add relation public.users: table", "add type public.mood: 'ok'"}
	if !slices.Equal(got, want) {
		t.Errorf("Diff from empty = %q, want %q", got, want)
	}
}

func TestCloneMigrations(t *testing.T) {
	t.Parallel()
	s := base()
	s.Migrations = []Migration{{Version: "1", Name: "a", File: "1_a.sql", Changes: []Change{{Op: OpAdd, Object: ObjRelation, Relation: pub("users")}}}}
	c := s.Clone()
	c.Migrations[0].Changes[0].Op = OpDrop
	if s.Migrations[0].Changes[0].Op != OpAdd {
		t.Error("Clone shares the changes of migrations")
	}
}
