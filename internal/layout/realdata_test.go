package layout

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/source"
)

var metrics = flag.Bool("metrics", false, "print layout quality metrics of the real and synthetic cases")

// schemaGraph builds a graph from a real schema file the way the diagram
// package sizes boxes: a header port and one port per column, FK edges from
// the first FK column to the first referenced column, view dependencies
// from header to header.
func schemaGraph(t testing.TB, path string) Graph {
	t.Helper()
	sc, err := source.LoadFile(context.Background(), path, source.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var g Graph
	index := map[schema.Name]int{}
	for i, r := range sc.Relations {
		index[r.Name] = i
		longest := len(r.Name.Display())
		for _, c := range r.Columns {
			longest = max(longest, len(c.Name)+2+len(c.Type))
		}
		n := Node{
			ID:     r.Name.String(),
			Width:  min(max(8*float64(longest)+40, 140), 380),
			Height: headerH + rowH*float64(len(r.Columns)),
		}
		n.Ports = append(n.Ports, Port{Y: headerH / 2})
		for k := range r.Columns {
			n.Ports = append(n.Ports, Port{Y: headerH + rowH*float64(k) + rowH/2})
		}
		g.Nodes = append(g.Nodes, n)
	}
	column := func(r *schema.Relation, name string) int {
		for k, c := range r.Columns {
			if c.Name == name {
				return k + 1
			}
		}
		return 0
	}
	for i, r := range sc.Relations {
		for _, fk := range r.ForeignKeys {
			j, ok := index[fk.RefTable]
			if !ok || len(fk.Columns) == 0 {
				continue
			}
			ref := sc.Relations[j]
			to := 0
			if len(fk.RefColumns) > 0 {
				to = column(ref, fk.RefColumns[0])
			}
			label := fmt.Sprintf("%s: %s → %s", fk.Name, fk.Columns[0], ref.Name.Display())
			g.Edges = append(g.Edges, Edge{
				ID: fmt.Sprintf("%s.%s", r.Name, fk.Name), From: i, FromPort: column(r, fk.Columns[0]),
				To: j, ToPort: to, LabelWidth: min(6*float64(len([]rune(label))), 240), LabelHeight: 12,
			})
		}
		for _, d := range r.DependsOn {
			if j, ok := index[d]; ok && j != i {
				g.Edges = append(g.Edges, Edge{ID: fmt.Sprintf("%s>%s", r.Name, d), From: i, To: j})
			}
		}
	}
	return g
}

func realCases(t testing.TB) []layoutCase {
	return []layoutCase{
		{"shop", schemaGraph(t, filepath.Join("..", "..", "testdata", "shop.sql"))},
		{"large", schemaGraph(t, filepath.Join("..", "..", "testdata", "large.sql"))},
	}
}

func TestRealSchemas(t *testing.T) {
	t.Parallel()
	for _, c := range realCases(t) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := DefaultOptions()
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

// TestLayoutAspect checks that the aspect feedback of the layering brings
// single-component drawings within 25% of the desired aspect ratio, both
// for a hub that balancing splits over several layers and for real schemas.
func TestLayoutAspect(t *testing.T) {
	t.Parallel()
	cases := append(realCases(t), layoutCase{"star60", starGraph(60)})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := DefaultOptions()
			r, err := Layout(context.Background(), c.g, o)
			if err != nil {
				t.Fatal(err)
			}
			if a := r.Width / r.Height; a < o.AspectRatio/1.25 || a > o.AspectRatio*1.25 {
				t.Fatalf("aspect %.2f, want %.2f ± 25%%", a, o.AspectRatio)
			}
		})
	}
}

// quality holds the numbers the layout is tuned for.
type quality struct {
	crossings, bends, edges, bent5 int
	coverage, aspect               float64
	elapsed                        time.Duration
}

func measureQuality(t testing.TB, g Graph, o Options) (quality, Result) {
	t.Helper()
	start := time.Now()
	r, err := Layout(context.Background(), g, o)
	if err != nil {
		t.Fatal(err)
	}
	q := quality{crossings: r.Stats.Crossings, bends: r.Stats.Bends, edges: len(g.Edges), elapsed: time.Since(start)}
	for _, rt := range r.Edges {
		if len(rt.Points)-2 >= 5 {
			q.bent5++
		}
	}
	area := 0.0
	for _, n := range g.Nodes {
		area += n.Width * n.Height
	}
	q.coverage = 100 * area / (r.Width * r.Height)
	q.aspect = r.Width / r.Height
	return q, r
}

// TestMetrics prints the tuning table and, with -visual-out, writes SVGs:
// go test ./internal/layout -run TestMetrics -args -metrics -visual-out=DIR
func TestMetrics(t *testing.T) {
	if !*metrics {
		t.Skip("set -metrics to print layout metrics")
	}
	cases := realCases(t)
	for _, c := range invariantCases() {
		if c.name == "star60" || c.name == "er50" || c.name == "er150" || c.name == "er300" {
			cases = append(cases, c)
		}
	}
	efforts := []int{2}
	if os.Getenv("LAYOUT_EFFORTS") != "" {
		efforts = []int{1, 2, 3}
	}
	fmt.Printf("%-8s %2s %5s %6s %6s %6s %6s %6s %7s %8s\n",
		"case", "ef", "nodes", "edges", "cross", "bends", "bend5", "cover", "aspect", "time")
	for _, c := range cases {
		for _, ef := range efforts {
			o := DefaultOptions()
			o.Effort = ef
			q, r := measureQuality(t, c.g, o)
			fmt.Printf("%-8s %2d %5d %6d %6d %6d %5.1f%% %5.1f%% %7.2f %8s\n",
				c.name, ef, len(c.g.Nodes), q.edges, q.crossings, q.bends,
				100*float64(q.bent5)/math.Max(float64(q.edges), 1), q.coverage, q.aspect,
				q.elapsed.Round(time.Millisecond))
			if *visualOut != "" && ef == 2 {
				if err := os.MkdirAll(*visualOut, 0o750); err != nil {
					t.Fatal(err)
				}
				note := fmt.Sprintf("%s n=%d e=%d", c.name, len(c.g.Nodes), len(c.g.Edges))
				if err := writeSVG(filepath.Join(*visualOut, c.name+".svg"), c.g, o, r, note); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
