package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"testing"
)

// sample is a small schema:
//
//	core.orgs <- core.users <- app.orders <- app.items -> app.products
//	app.events (partitioned) with app.events_1, app.events_2; app.items -> app.events_1
//	app.order_totals (view over orders, items); app.lonely; app.mv (matview over events_1)
func sample() *Schema {
	n := func(s, r string) Name { return Name{Schema: s, Name: r} }
	fk := func(name string, ref Name) ForeignKey {
		return ForeignKey{Name: name, Columns: []string{"x"}, RefTable: ref, RefColumns: []string{"id"}}
	}
	parent := n("app", "events")
	return &Schema{
		Relations: []*Relation{
			{Name: n("app", "events"), Kind: KindPartitionedTable},
			{Name: n("app", "events_1"), Kind: KindTable, PartitionOf: &parent},
			{Name: n("app", "events_2"), Kind: KindTable, PartitionOf: &parent},
			{Name: n("app", "items"), Kind: KindTable, ForeignKeys: []ForeignKey{
				fk("items_order", n("app", "orders")), fk("items_product", n("app", "products")),
				fk("items_event", n("app", "events_1")),
			}},
			{Name: n("app", "lonely"), Kind: KindTable},
			{Name: n("app", "mv"), Kind: KindMaterializedView, DependsOn: []Name{n("app", "events_1"), n("app", "events_2")}},
			{Name: n("app", "order_totals"), Kind: KindView, DependsOn: []Name{n("app", "items"), n("app", "orders")}},
			{Name: n("app", "orders"), Kind: KindTable, ForeignKeys: []ForeignKey{fk("orders_user", n("core", "users"))}},
			{Name: n("app", "products"), Kind: KindTable},
			{Name: n("core", "orgs"), Kind: KindTable, Columns: []Column{{Name: "id"}}},
			{Name: n("core", "users"), Kind: KindTable, ForeignKeys: []ForeignKey{fk("users_org", n("core", "orgs"))}},
		},
		Enums: map[string][]string{"app.e": {"a"}},
	}
}

func names(s *Schema) []string {
	out := make([]string, len(s.Relations))
	for i, r := range s.Relations {
		out[i] = r.Name.String()
	}
	return out
}

func TestApply(t *testing.T) {
	t.Parallel()
	all := []string{"app.events", "app.events_1", "app.events_2", "app.items", "app.lonely", "app.mv",
		"app.order_totals", "app.orders", "app.products", "core.orgs", "core.users"}
	tables := []string{"app.events", "app.events_1", "app.events_2", "app.items", "app.lonely",
		"app.orders", "app.products", "core.orgs", "core.users"}
	tests := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"zero value drops views", Filter{}, tables},
		{"views", Filter{Views: true}, all},
		{"schemas", Filter{Schemas: []string{"core"}}, []string{"core.orgs", "core.users"}},
		{"schema glob", Filter{Schemas: []string{"c*"}, Views: true}, []string{"core.orgs", "core.users"}},
		{"include bare name", Filter{Include: []string{"order*"}, Views: true}, []string{"app.order_totals", "app.orders"}},
		{"include qualified", Filter{Include: []string{"core.*", "app.lonely"}}, []string{"app.lonely", "core.orgs", "core.users"}},
		{"exclude", Filter{Exclude: []string{"events*", "app.lonely", "core.*"}}, []string{"app.items", "app.orders", "app.products"}},
		{"include and exclude", Filter{Include: []string{"app.*"}, Exclude: []string{"events_?"}},
			[]string{"app.events", "app.items", "app.lonely", "app.orders", "app.products"}},
		{"focus depth 0", Filter{Focus: []string{"orders"}}, []string{"app.orders"}},
		{"focus depth 1", Filter{Focus: []string{"orders"}, Depth: 1}, []string{"app.items", "app.orders", "core.users"}},
		{"focus depth 1 with views", Filter{Focus: []string{"orders"}, Depth: 1, Views: true},
			[]string{"app.items", "app.order_totals", "app.orders", "core.users"}},
		{"focus depth 2", Filter{Focus: []string{"app.orders"}, Depth: 2},
			[]string{"app.events_1", "app.items", "app.orders", "app.products", "core.orgs", "core.users"}},
		{"focus follows view dependencies", Filter{Focus: []string{"mv"}, Depth: 1, Views: true},
			[]string{"app.events_1", "app.events_2", "app.mv"}},
		{"collapse partitions", Filter{CollapsePartitions: true, Views: true},
			[]string{"app.events", "app.items", "app.lonely", "app.mv", "app.order_totals", "app.orders",
				"app.products", "core.orgs", "core.users"}},
		{"collapse partitions then focus", Filter{CollapsePartitions: true, Focus: []string{"events"}, Depth: 1},
			[]string{"app.events", "app.items"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := sample().Apply(tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(names(got), tt.want) {
				t.Errorf("relations =\n  %v\nwant\n  %v", names(got), tt.want)
			}
		})
	}
}

func TestApplyCollapseRedirects(t *testing.T) {
	t.Parallel()
	got, err := sample().Apply(Filter{CollapsePartitions: true, Views: true})
	if err != nil {
		t.Fatal(err)
	}
	items := got.Relation(Name{Schema: "app", Name: "items"})
	if ref := items.ForeignKeys[2].RefTable.String(); ref != "app.events" {
		t.Errorf("FK to a partition now points at %s, want app.events", ref)
	}
	mv := got.Relation(Name{Schema: "app", Name: "mv"})
	if fmt.Sprint(mv.DependsOn) != "[app.events]" {
		t.Errorf("mv depends on %v, want [app.events]", mv.DependsOn)
	}
}

func TestApplyKeepsDanglingReferences(t *testing.T) {
	t.Parallel()
	got, err := sample().Apply(Filter{Schemas: []string{"app"}})
	if err != nil {
		t.Fatal(err)
	}
	orders := got.Relation(Name{Schema: "app", Name: "orders"})
	if len(orders.ForeignKeys) != 1 || orders.ForeignKeys[0].RefTable.String() != "core.users" {
		t.Errorf("orders FKs = %+v, want the FK to the dropped core.users", orders.ForeignKeys)
	}
}

func TestApplyDeepCopy(t *testing.T) {
	t.Parallel()
	src := sample()
	got, err := src.Apply(Filter{Views: true})
	if err != nil {
		t.Fatal(err)
	}
	got.Relations[3].ForeignKeys[0].Columns[0] = "changed"
	got.Relations[1].PartitionOf.Name = "changed"
	got.Relations[5].DependsOn[0].Name = "changed"
	got.Relation(Name{Schema: "core", Name: "orgs"}).Columns[0].Name = "changed"
	got.Enums["app.e"][0] = "changed"
	before, err := json.Marshal(sample())
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("changing the result changed the source:\n before: %s\n after:  %s", before, after)
	}
}

func TestApplyErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		filter Filter
		target error
	}{
		{"bad include", Filter{Include: []string{"[a"}}, path.ErrBadPattern},
		{"bad exclude", Filter{Exclude: []string{"a\\"}}, path.ErrBadPattern},
		{"bad schema", Filter{Schemas: []string{"["}}, path.ErrBadPattern},
		{"bad focus", Filter{Focus: []string{"[x-"}}, path.ErrBadPattern},
		{"focus without match", Filter{Focus: []string{"nothing"}}, ErrFocusNoMatch},
		{"focus on a dropped view", Filter{Focus: []string{"mv"}}, ErrFocusNoMatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := sample().Apply(tt.filter); !errors.Is(err, tt.target) {
				t.Fatalf("err = %v, want %v", err, tt.target)
			}
		})
	}
	if _, err := sample().Apply(Filter{Depth: -1}); err == nil {
		t.Error("negative depth: want an error")
	}
}

func TestMatchName(t *testing.T) {
	t.Parallel()
	n := Name{Schema: "auth", Name: "users"}
	tests := []struct {
		glob string
		want bool
	}{
		{"auth.users", true}, {"users", true}, {"auth.*", true}, {"u*", true},
		{"public.users", false}, {"orgs", false},
	}
	for _, tt := range tests {
		if got, err := MatchName(tt.glob, n); err != nil || got != tt.want {
			t.Errorf("MatchName(%q) = %v, %v; want %v", tt.glob, got, err, tt.want)
		}
	}
	if _, err := MatchName("[", n); !errors.Is(err, path.ErrBadPattern) {
		t.Errorf("bad glob: err = %v", err)
	}
}
