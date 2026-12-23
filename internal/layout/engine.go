package layout

import (
	"context"
	"errors"
	"fmt"
	"math"
)

// ErrInvalidGraph is wrapped by the error Layout returns for a malformed
// graph: an index out of range, a non-positive or non-finite size, a port
// outside its node.
var ErrInvalidGraph = errors.New("invalid graph")

// Spacing of a label from the node side and from its line.
const (
	labelPadX = 4
	labelPadY = 2
)

// block is a laid out connected component (or the grid of isolated nodes)
// in its own coordinates, with the top-left corner of its bounding box at 0,0.
type block struct {
	nodes    []int   // global node indexes
	pos      []Point // top-left corners, parallel to nodes
	size     []Point // width and height, parallel to nodes
	edges    []int   // global edge indexes
	routes   []Route // parallel to edges
	w, h     float64
	layers   int
	isolated bool
	first    int // smallest node index, a stable tie-breaker for packing
}

func layout(ctx context.Context, g Graph, o Options) (Result, error) {
	if err := checkGraph(&g); err != nil {
		return Result{}, err
	}
	res := Result{Nodes: make([]Point, len(g.Nodes)), Edges: make([]Route, len(g.Edges))}
	if len(g.Nodes) == 0 {
		return res, nil
	}
	comps, isolated := components(&g)
	blocks := make([]*block, 0, len(comps)+1)
	grp := mergeGroup(&g, o)
	for _, c := range comps {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		b, err := layoutComponent(ctx, &g, c, o, grp)
		if err != nil {
			return Result{}, err
		}
		blocks = append(blocks, b)
	}
	if len(isolated) > 0 {
		blocks = append(blocks, gridBlock(&g, isolated, o))
	}
	offsets, w, h := pack(blocks, o)
	layers := 0
	for i, b := range blocks {
		off := offsets[i]
		for k, n := range b.nodes {
			res.Nodes[n] = Point{b.pos[k].X + off.X, b.pos[k].Y + off.Y}
		}
		for k, e := range b.edges {
			res.Edges[e] = b.routes[k].translated(off)
		}
		layers = max(layers, b.layers)
	}
	res.Width, res.Height = w, h
	res.Stats = measure(&g, o, &res)
	res.Stats.Layers = layers
	return res, nil
}

// translated returns a copy of r moved by off.
func (r Route) translated(off Point) Route {
	pts := make([]Point, len(r.Points))
	for i, p := range r.Points {
		pts[i] = Point{p.X + off.X, p.Y + off.Y}
	}
	r.Points = pts
	if r.Label != (Rect{}) {
		r.Label.X += off.X
		r.Label.Y += off.Y
	}
	return r
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// checkGraph reports the first problem of g that makes it impossible to lay
// out.
func checkGraph(g *Graph) error {
	for i, n := range g.Nodes {
		if !finite(n.Width) || !finite(n.Height) || n.Width <= 0 || n.Height <= 0 {
			return fmt.Errorf("%w: node %d (%q): size %vx%v is not positive",
				ErrInvalidGraph, i, n.ID, n.Width, n.Height)
		}
		for j, p := range n.Ports {
			if !finite(p.Y) || p.Y <= 0 || p.Y >= n.Height {
				return fmt.Errorf("%w: node %d (%q): port %d at y=%v is outside 0..%v",
					ErrInvalidGraph, i, n.ID, j, p.Y, n.Height)
			}
		}
	}
	for i, e := range g.Edges {
		if e.From < 0 || e.From >= len(g.Nodes) || e.To < 0 || e.To >= len(g.Nodes) {
			return fmt.Errorf("%w: edge %d (%q): node index out of range", ErrInvalidGraph, i, e.ID)
		}
		if e.FromPort < 0 || e.FromPort >= len(g.Nodes[e.From].Ports) ||
			e.ToPort < 0 || e.ToPort >= len(g.Nodes[e.To].Ports) {
			return fmt.Errorf("%w: edge %d (%q): port index out of range", ErrInvalidGraph, i, e.ID)
		}
		if !finite(e.LabelWidth) || !finite(e.LabelHeight) || e.LabelWidth < 0 || e.LabelHeight < 0 {
			return fmt.Errorf("%w: edge %d (%q): negative label size", ErrInvalidGraph, i, e.ID)
		}
	}
	return nil
}

// component is a weakly connected set of nodes laid out together.
type component struct {
	nodes []int // global node indexes, ascending
	edges []int // global edge indexes, ascending, self-loops included
}

// components splits g into weakly connected components ordered by their
// smallest node index. Nodes without any edge are returned apart.
func components(g *Graph) (comps []component, isolated []int) {
	parent := make([]int, len(g.Nodes))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	hasEdge := make([]bool, len(g.Nodes))
	for _, e := range g.Edges {
		hasEdge[e.From], hasEdge[e.To] = true, true
		a, b := find(e.From), find(e.To)
		if a != b {
			parent[max(a, b)] = min(a, b)
		}
	}
	index := make([]int, len(g.Nodes)) // root → component index + 1
	for i := range g.Nodes {
		if !hasEdge[i] {
			isolated = append(isolated, i)
			continue
		}
		r := find(i)
		if index[r] == 0 {
			comps = append(comps, component{})
			index[r] = len(comps)
		}
		c := &comps[index[r]-1]
		c.nodes = append(c.nodes, i)
	}
	for i, e := range g.Edges {
		c := &comps[index[find(e.From)]-1]
		c.edges = append(c.edges, i)
	}
	return comps, isolated
}
