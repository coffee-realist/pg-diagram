package layout

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

type layoutCase struct {
	name string
	g    Graph
}

func invariantCases() []layoutCase {
	var cycle2, cycle3, loop, parallel, mixed, heights Graph

	cycle2.Nodes = []Node{table("a", 160, 3), table("b", 200, 4)}
	addFK(&cycle2, 0, 1, 1, 0)
	addFK(&cycle2, 1, 1, 0, 0)

	cycle3.Nodes = []Node{table("a", 160, 3), table("b", 200, 4), table("c", 180, 3)}
	addFK(&cycle3, 0, 1, 1, 0)
	addFK(&cycle3, 1, 1, 2, 0)
	addFK(&cycle3, 2, 1, 0, 0)

	loop.Nodes = []Node{table("tree", 180, 4), table("users", 180, 3)}
	addFK(&loop, 0, 1, 0, 0)
	addFK(&loop, 0, 2, 1, 0)

	parallel.Nodes = []Node{table("orders", 200, 6), table("users", 180, 3)}
	addFK(&parallel, 0, 1, 1, 0)
	addFK(&parallel, 0, 2, 1, 0)
	addFK(&parallel, 0, 3, 1, 1)

	mixed = chainGraph(3)
	off := len(mixed.Nodes)
	mixed.Nodes = append(mixed.Nodes, table("x", 150, 2), table("y", 170, 5), table("lonely1", 200, 3),
		table("lonely0", 140, 8), table("z", 300, 2))
	addFK(&mixed, off+1, 1, off, 0)

	heights.Nodes = []Node{table("tall", 220, 28), table("tiny", 140, 1), table("mid", 180, 10),
		table("tiny2", 150, 1), table("tall2", 260, 25)}
	addFK(&heights, 1, 0, 0, 0)
	addFK(&heights, 2, 3, 0, 0)
	addFK(&heights, 3, 0, 2, 0)
	addFK(&heights, 4, 20, 0, 0)
	addFK(&heights, 4, 5, 1, 0)

	return []layoutCase{
		{"chain", chainGraph(6)},
		{"tree", treeGraph(3, 3)},
		{"star60", starGraph(60)},
		{"cycle2", cycle2},
		{"cycle3", cycle3},
		{"selfloop", loop},
		{"parallel", parallel},
		{"components", mixed},
		{"heights", heights},
		{"er50", erGraph(50, 1)},
		{"er150", erGraph(150, 2)},
		{"er300", erGraph(300, 3)},
	}
}

func TestLayoutInvariants(t *testing.T) {
	t.Parallel()
	for _, c := range invariantCases() {
		for _, merge := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/merge=%v", c.name, merge), func(t *testing.T) {
				t.Parallel()
				o := DefaultOptions()
				o.MergeTargets = merge
				r, err := Layout(context.Background(), c.g, o)
				if err != nil {
					t.Fatal(err)
				}
				if err := Validate(c.g, o, r); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestLayoutInvariantsRandom runs the invariant check over many random
// ER-like graphs and option sets; rare geometric coincidences show up here.
func TestLayoutInvariantsRandom(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	t.Parallel()
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			g := erGraph(30+int(seed*7%170), 100+seed)
			for _, o := range []Options{
				{},
				{MergeTargets: false, Effort: 1, NodeGap: 12, EdgeSpacing: 6, LayerGap: 30},
				{Effort: 3, EdgeSpacing: 14, PortStub: 4, AspectRatio: 0.5},
			} {
				o = o.withDefaults()
				if seed%2 == 1 {
					o.MergeTargets = !o.MergeTargets
				}
				r, err := Layout(context.Background(), g, o)
				if err != nil {
					t.Fatal(err)
				}
				if err := Validate(g, o, r); err != nil {
					t.Fatalf("options %+v: %v", o, err)
				}
			}
		})
	}
}

func TestLayoutDeterministic(t *testing.T) {
	t.Parallel()
	g := erGraph(150, 9)
	a, err := Layout(context.Background(), g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		b, err := Layout(context.Background(), g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("two layouts of the same graph differ")
		}
	}
}

func TestLayoutSides(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		g        Graph
		edge     int
		from, to Side
	}{
		{"child refers to parent", chainGraph(2), 0, SideLeft, SideRight},
		{"self-loop", invariantCases()[5].g, 0, SideRight, SideRight},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, err := Layout(context.Background(), tt.g, Options{})
			if err != nil {
				t.Fatal(err)
			}
			rt := r.Edges[tt.edge]
			if rt.FromSide != tt.from || rt.ToSide != tt.to {
				t.Fatalf("sides = %v, %v; want %v, %v", rt.FromSide, rt.ToSide, tt.from, tt.to)
			}
		})
	}
}

func TestLayoutChainIsStraight(t *testing.T) {
	t.Parallel()
	g := chainGraph(5)
	r, err := Layout(context.Background(), g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Stats.Bends != 0 || r.Stats.Crossings != 0 || r.Stats.Layers != 5 {
		t.Fatalf("stats = %+v; want a straight chain of 5 layers", r.Stats)
	}
}

func TestLayoutInvalid(t *testing.T) {
	t.Parallel()
	good := chainGraph(2)
	tests := []struct {
		name   string
		mutate func(g *Graph)
	}{
		{"zero width", func(g *Graph) { g.Nodes[0].Width = 0 }},
		{"port outside", func(g *Graph) { g.Nodes[1].Ports[0].Y = 1000 }},
		{"edge node out of range", func(g *Graph) { g.Edges[0].To = 7 }},
		{"edge port out of range", func(g *Graph) { g.Edges[0].FromPort = 99 }},
		{"negative label", func(g *Graph) { g.Edges[0].LabelWidth = -1 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := Graph{Nodes: append([]Node(nil), good.Nodes...), Edges: append([]Edge(nil), good.Edges...)}
			g.Nodes[1].Ports = append([]Port(nil), g.Nodes[1].Ports...)
			tt.mutate(&g)
			if _, err := Layout(context.Background(), g, Options{}); !errors.Is(err, ErrInvalidGraph) {
				t.Fatalf("err = %v; want ErrInvalidGraph", err)
			}
		})
	}
}

func TestLayoutEmpty(t *testing.T) {
	t.Parallel()
	r, err := Layout(context.Background(), Graph{}, Options{})
	if err != nil || r.Width != 0 || len(r.Nodes) != 0 {
		t.Fatalf("Layout(empty) = %+v, %v", r, err)
	}
}

func TestLayoutCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Layout(ctx, erGraph(50, 1), Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v; want context.Canceled", err)
	}
}

func TestLayoutSpeed(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing test")
	}
	g := erGraph(300, 3)
	start := time.Now()
	if _, err := Layout(context.Background(), g, Options{}); err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("300 nodes took %v", el)
	}
}

func BenchmarkLayout(b *testing.B) {
	g := erGraph(300, 3)
	for b.Loop() {
		if _, err := Layout(context.Background(), g, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
