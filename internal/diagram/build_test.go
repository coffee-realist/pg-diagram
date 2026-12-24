package diagram_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func build(t *testing.T, opts diagram.Options) *diagram.Scene {
	t.Helper()
	sc, err := diagram.Build(context.Background(), diagramtest.Shop(), opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return sc
}

func boxByID(t *testing.T, sc *diagram.Scene, id string) (int, *diagram.Box) {
	t.Helper()
	for i := range sc.Boxes {
		if sc.Boxes[i].ID == id {
			return i, &sc.Boxes[i]
		}
	}
	t.Fatalf("no box %q", id)
	return 0, nil
}

func edgeByName(t *testing.T, sc *diagram.Scene, name string) *diagram.Edge {
	t.Helper()
	for i := range sc.Edges {
		if sc.Edges[i].Name == name {
			return &sc.Edges[i]
		}
	}
	t.Fatalf("no edge %q", name)
	return nil
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestBuild_Edges(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Types: true, ViewEdges: true})
	if len(sc.Boxes) != 7 {
		t.Fatalf("boxes = %d, want 7", len(sc.Boxes))
	}
	var fks, deps int
	for _, e := range sc.Edges {
		switch e.Kind {
		case diagram.EdgeFK:
			fks++
		case diagram.EdgeDep:
			deps++
			if len(e.Dash) == 0 || e.Label != nil || e.FromEnd != diagram.EndNone || e.ToEnd != diagram.EndNone {
				t.Errorf("dependency edge %s: dash %v, label %v, ends %v/%v", e.ID, e.Dash, e.Label, e.FromEnd, e.ToEnd)
			}
		}
	}
	// orders_warehouse_id_fkey points outside the schema and the view's
	// dependency stock.missing does not exist: both are skipped.
	if fks != 5 || deps != 2 {
		t.Errorf("fk edges = %d, dep edges = %d, want 5 and 2", fks, deps)
	}
	if sc.Stats.Layers == 0 || sc.Width <= 0 || sc.Height <= 0 {
		t.Errorf("empty layout: %+v %vx%v", sc.Stats, sc.Width, sc.Height)
	}
}

func TestBuild_Ports(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Types: true})
	oi, orders := boxByID(t, sc, "public.orders")
	ci, customers := boxByID(t, sc, "public.customers")
	e := edgeByName(t, sc, "orders_customer_id_fkey")
	if e.From != oi || e.To != ci {
		t.Fatalf("edge joins %d→%d, want %d→%d", e.From, e.To, oi, ci)
	}
	from, to := e.Points[0], e.Points[len(e.Points)-1]
	// customer_id is the second row of orders; id the first of customers.
	if row := orders.Rows[1]; !near(from.Y, row.Y+row.H/2) || row.Name != "customer_id" {
		t.Errorf("edge starts at y=%v, want centre of row %q (%v)", from.Y, row.Name, row.Y+row.H/2)
	}
	if row := customers.Rows[0]; !near(to.Y, row.Y+row.H/2) {
		t.Errorf("edge ends at y=%v, want centre of row id (%v)", to.Y, row.Y+row.H/2)
	}
	for _, p := range []layout.Point{from, to} {
		onSide := func(b *diagram.Box) bool { return near(p.X, b.X) || near(p.X, b.X+b.W) }
		if !onSide(orders) && !onSide(customers) {
			t.Errorf("endpoint %v is not on a box side", p)
		}
	}
}

func TestBuild_HeaderPortFallback(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Columns: diagram.ColumnsNone})
	_, orders := boxByID(t, sc, "public.orders")
	if len(orders.Rows) != 0 || orders.HasBody() {
		t.Errorf("ColumnsNone: %d rows, body %v", len(orders.Rows), orders.HasBody())
	}
	e := edgeByName(t, sc, "orders_customer_id_fkey")
	if y := e.Points[0].Y; !near(y, orders.Y+orders.HeaderH/2) {
		t.Errorf("edge starts at y=%v, want the header centre %v", y, orders.Y+orders.HeaderH/2)
	}
}

func TestBuild_ColumnsKeys(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Columns: diagram.ColumnsKeys})
	_, orders := boxByID(t, sc, "public.orders")
	var names []string
	for _, r := range orders.Rows {
		names = append(names, r.Name)
	}
	want := []string{"id", "customer_id", "coupon_code", "warehouse_id"}
	if len(names) != len(want) {
		t.Fatalf("rows = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("rows = %v, want %v", names, want)
		}
	}
	if orders.HiddenColumns != 2 || orders.More == nil || orders.More.S != "+2 more columns" {
		t.Errorf("hidden = %d, note %+v", orders.HiddenColumns, orders.More)
	}
}

func TestBuild_Labels(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mode diagram.LabelMode
		want string
	}{
		{"full", diagram.LabelsFull, "orders_customer_id_fkey: customer_id → id"},
		{"default is full", 0, "orders_customer_id_fkey: customer_id → id"},
		{"columns", diagram.LabelsColumns, "customer_id → id"},
		{"name", diagram.LabelsName, "orders_customer_id_fkey"},
		{"none", diagram.LabelsNone, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sc := build(t, diagram.Options{EdgeLabels: tt.mode})
			e := edgeByName(t, sc, "orders_customer_id_fkey")
			got := ""
			if e.Label != nil {
				got = e.Label.Text.S
				h := e.Label.Halo
				if h.W <= 0 || h.H <= 0 || h.H > sc.Theme.RowHeight {
					t.Errorf("halo %+v", h)
				}
			}
			if got != tt.want {
				t.Errorf("label = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuild_LabelTruncation(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{LabelMaxWidth: 60})
	e := edgeByName(t, sc, "orders_customer_id_fkey")
	if e.Label == nil || !e.Label.Truncated || e.Label.Text.W > 60*1.001 {
		t.Fatalf("label %+v not truncated to 60px", e.Label)
	}
	if e.Label.Full != "orders_customer_id_fkey: customer_id → id" {
		t.Errorf("full label = %q", e.Label.Full)
	}
}

func TestBuild_Ends(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		notation diagram.Notation
		fk       string
		from, to diagram.End
	}{
		{"required", diagram.NotationCrowsFoot, "orders_customer_id_fkey", diagram.EndMany, diagram.EndOne},
		{"nullable", diagram.NotationCrowsFoot, "orders_coupon_code_fkey", diagram.EndMany, diagram.EndZeroOrOne},
		{"self reference", diagram.NotationCrowsFoot, "categories_parent_id_fkey", diagram.EndMany, diagram.EndZeroOrOne},
		{"arrow", diagram.NotationArrow, "orders_customer_id_fkey", diagram.EndNone, diagram.EndArrow},
		{"none", diagram.NotationNone, "orders_coupon_code_fkey", diagram.EndNone, diagram.EndNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sc := build(t, diagram.Options{Notation: tt.notation})
			e := edgeByName(t, sc, tt.fk)
			if e.FromEnd != tt.from || e.ToEnd != tt.to {
				t.Errorf("ends = %v/%v, want %v/%v", e.FromEnd, e.ToEnd, tt.from, tt.to)
			}
			if tt.to != diagram.EndNone && len(e.Marks.Lines)+len(e.Marks.Dots)+len(e.Marks.Fills) == 0 {
				t.Error("no marker geometry")
			}
		})
	}
}

func TestBuild_MergedEnds(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{})
	self := edgeByName(t, sc, "categories_parent_id_fkey")
	req := edgeByName(t, sc, "products_category_id_fkey")
	if self.ToEnd != diagram.EndZeroOrOne || req.ToEnd != diagram.EndOne {
		t.Fatalf("semantic ends %v, %v", self.ToEnd, req.ToEnd)
	}
	last := func(e *diagram.Edge) layout.Point { return e.Points[len(e.Points)-1] }
	if last(self) != last(req) {
		t.Skip("the layout did not merge the two edges into one port end")
	}
	// Both draw a single bar where they share the port.
	bar := diagram.EndGlyph(diagram.EndBar, last(req), 1)
	for _, e := range []*diagram.Edge{self, req} {
		if len(e.Marks.Dots) != 0 || len(e.Marks.Lines) != len(bar.Lines)+1 {
			t.Errorf("%s: marks %+v, want the child marker and one bar", e.Name, e.Marks)
		}
	}
}

func TestBuild_IndexesAndTypes(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Types: true, Indexes: diagram.IndexesSection})
	_, orders := boxByID(t, sc, "public.orders")
	if len(orders.Indexes) != 1 || orders.IndexRule <= orders.Y {
		t.Fatalf("index section: %d rows, rule at %v", len(orders.Indexes), orders.IndexRule)
	}
	ix := orders.Indexes[0]
	if ix.Definition != "btree (customer_id, placed_at) WHERE status <> 'shipped'::order_status" {
		t.Errorf("definition = %q", ix.Definition)
	}
	if ix.DefText.X+ix.DefText.W > orders.X+orders.W+0.01 {
		t.Errorf("index text overflows the box: %v > %v", ix.DefText.X+ix.DefText.W, orders.X+orders.W)
	}
	types := map[string]string{}
	for _, r := range orders.Rows {
		types[r.Name] = r.TypeText.S
	}
	if types["placed_at"] != "timestamptz?" || types["status"] != "order_status" {
		t.Errorf("types = %v", types)
	}
	if got := orders.Rows[3].Enum; len(got) != 3 {
		t.Errorf("enum labels of status = %v", got)
	}

	sc = build(t, diagram.Options{Types: true, Indexes: diagram.IndexesMarks})
	_, orders = boxByID(t, sc, "public.orders")
	if r := orders.Rows[1]; !r.IX || !r.FK || len(r.Markers) != 2 {
		t.Errorf("customer_id: IX %v FK %v markers %d", r.IX, r.FK, len(r.Markers))
	}
}

func TestBuild_ViewStyle(t *testing.T) {
	t.Parallel()
	sc := build(t, diagram.Options{Types: true})
	_, v := boxByID(t, sc, "public.order_summary")
	if len(v.Dash) == 0 || v.Tag == nil || v.Tag.S != "VIEW" {
		t.Errorf("view box: dash %v tag %+v", v.Dash, v.Tag)
	}
	for _, r := range v.Rows {
		if r.TypeText.Role != diagram.RoleType {
			t.Errorf("view column %s marked nullable", r.Name)
		}
	}
}

func TestBuild_Title(t *testing.T) {
	t.Parallel()
	plain := build(t, diagram.Options{})
	titled := build(t, diagram.Options{Title: "Shop"})
	if plain.Title != nil || titled.Title == nil || titled.Title.S != "Shop" {
		t.Fatalf("titles: %+v, %+v", plain.Title, titled.Title)
	}
	if titled.Height <= plain.Height {
		t.Errorf("title does not add height: %v <= %v", titled.Height, plain.Height)
	}
}

func TestBuild_Errors(t *testing.T) {
	t.Parallel()
	if _, err := diagram.Build(context.Background(), nil, diagram.Options{}); !errors.Is(err, diagram.ErrNilSchema) {
		t.Errorf("nil schema: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := diagram.Build(ctx, diagramtest.Shop(), diagram.Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled context: %v", err)
	}
	if _, err := diagram.Build(context.Background(), diagramtest.Shop(), diagram.Options{Columns: 9}); err == nil {
		t.Error("invalid column mode accepted")
	}
}

func TestBuild_Deterministic(t *testing.T) {
	t.Parallel()
	a := build(t, diagram.Options{Types: true, ViewEdges: true})
	b := build(t, diagram.Options{Types: true, ViewEdges: true})
	for i := range a.Edges {
		pa, pb := a.Edges[i].Points, b.Edges[i].Points
		if len(pa) != len(pb) {
			t.Fatalf("edge %d differs between runs", i)
		}
		for k := range pa {
			if pa[k] != pb[k] {
				t.Fatalf("edge %d differs between runs", i)
			}
		}
	}
}

func TestBuild_DependencyEdgeKeepsBareEnd(t *testing.T) {
	t.Parallel()
	users := schema.Name{Schema: "public", Name: "users"}
	s := &schema.Schema{Relations: []*schema.Relation{
		{Name: users, Kind: schema.KindTable, Columns: []schema.Column{{Name: "id", Type: "bigint"}}, PrimaryKey: []string{"id"}},
		{Name: schema.Name{Schema: "public", Name: "orders"}, Kind: schema.KindTable,
			Columns:     []schema.Column{{Name: "user_id", Type: "bigint", NotNull: true}},
			ForeignKeys: []schema.ForeignKey{{Name: "fk", Columns: []string{"user_id"}, RefTable: users, RefColumns: []string{"id"}}}},
		{Name: schema.Name{Schema: "public", Name: "v"}, Kind: schema.KindView,
			Columns: []schema.Column{{Name: "id"}}, DependsOn: []schema.Name{users}},
	}}
	// Headers only: the FK and the view dependency end at the same port.
	sc, err := diagram.Build(context.Background(), s, diagram.Options{Columns: diagram.ColumnsNone, ViewEdges: true})
	if err != nil {
		t.Fatal(err)
	}
	var kinds int
	for _, e := range sc.Edges {
		kinds |= 1 << int(e.Kind)
		if e.Kind == diagram.EdgeDep && e.ToEnd != diagram.EndNone {
			t.Errorf("dependency edge got end marker %v from the foreign key sharing its port", e.ToEnd)
		}
		if e.Kind == diagram.EdgeFK && e.ToEnd == diagram.EndNone {
			t.Error("foreign key lost its end marker to the dependency edge")
		}
	}
	if kinds != 1<<int(diagram.EdgeFK)|1<<int(diagram.EdgeDep) {
		t.Fatalf("want one FK and one dependency edge, got %d edges", len(sc.Edges))
	}
}
