package layout

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

// maxViolations caps the number of problems Validate reports.
const maxViolations = 20

// Validate checks that r is a correct layout of g under opts: nodes do not
// overlap; every route is orthogonal, starts at its From port and ends at
// its To port on the sides it reports, and never enters a node; a segment
// keeps EdgeSpacing from nodes it does not touch and from parallel segments
// of other edges (edges merged into one port, or sharing a port, may
// overlap); labels overlap no node and no other label; everything lies
// within Width x Height. It returns nil or the joined violations.
func Validate(g Graph, opts Options, r Result) error {
	o := opts.withDefaults()
	v := &validator{}
	if len(r.Nodes) != len(g.Nodes) || len(r.Edges) != len(g.Edges) {
		return fmt.Errorf("result has %d nodes and %d edges, graph %d and %d",
			len(r.Nodes), len(r.Edges), len(g.Nodes), len(g.Edges))
	}
	rects := make([]Rect, len(g.Nodes))
	for i, n := range g.Nodes {
		rects[i] = Rect{r.Nodes[i].X, r.Nodes[i].Y, n.Width, n.Height}
		v.inBounds(rects[i], r, "node "+n.ID)
	}
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			if overlap(rects[i], rects[j]) {
				v.addf("nodes %q and %q overlap", g.Nodes[i].ID, g.Nodes[j].ID)
			}
		}
	}
	for i, e := range g.Edges {
		v.checkRoute(g, rects, i, e, r)
	}
	segs := routeSegments(&r)
	v.checkSegmentsVsNodes(g, rects, segs, r, o)
	v.checkParallel(g, segs, o)
	v.checkLabels(g, rects, r)
	return errors.Join(v.errs...)
}

type validator struct {
	errs []error
}

func (v *validator) addf(format string, args ...any) {
	if len(v.errs) < maxViolations {
		v.errs = append(v.errs, fmt.Errorf(format, args...))
	}
}

func (v *validator) inBounds(rc Rect, r Result, what string) {
	if rc.X < -eps || rc.Y < -eps || rc.X+rc.W > r.Width+eps || rc.Y+rc.H > r.Height+eps {
		v.addf("%s at %v is outside the drawing %vx%v", what, rc, r.Width, r.Height)
	}
}

// overlap reports whether two rectangles share interior area.
func overlap(a, b Rect) bool {
	return a.X < b.X+b.W-eps && b.X < a.X+a.W-eps && a.Y < b.Y+b.H-eps && b.Y < a.Y+a.H-eps
}

// portPoint is where an edge attaches to node n at port p on side s.
func portPoint(rc Rect, g Graph, n, p int, s Side) (Point, bool) {
	y := rc.Y + g.Nodes[n].Ports[p].Y
	switch s {
	case SideLeft:
		return Point{rc.X, y}, true
	case SideRight:
		return Point{rc.X + rc.W, y}, true
	default:
		return Point{}, false
	}
}

func near2(a, b Point) bool { return math.Abs(a.X-b.X) < 1e-3 && math.Abs(a.Y-b.Y) < 1e-3 }

func (v *validator) checkRoute(g Graph, rects []Rect, i int, e Edge, r Result) {
	rt := r.Edges[i]
	if len(rt.Points) < 2 {
		v.addf("edge %q: route has %d points", e.ID, len(rt.Points))
		return
	}
	for k := 0; k+1 < len(rt.Points); k++ {
		a, b := rt.Points[k], rt.Points[k+1]
		if math.Abs(a.X-b.X) > eps && math.Abs(a.Y-b.Y) > eps {
			v.addf("edge %q: segment %d from %v to %v is not orthogonal", e.ID, k, a, b)
		}
	}
	for _, p := range rt.Points {
		v.inBounds(Rect{p.X, p.Y, 0, 0}, r, fmt.Sprintf("edge %q point", e.ID))
	}
	if want, ok := portPoint(rects[e.From], g, e.From, e.FromPort, rt.FromSide); !ok || !near2(want, rt.Points[0]) {
		v.addf("edge %q: starts at %v, not at its From port %v (side %d)", e.ID, rt.Points[0], want, rt.FromSide)
	}
	if want, ok := portPoint(rects[e.To], g, e.To, e.ToPort, rt.ToSide); !ok || !near2(want, rt.Points[len(rt.Points)-1]) {
		v.addf("edge %q: ends at %v, not at its To port %v (side %d)", e.ID, rt.Points[len(rt.Points)-1], want, rt.ToSide)
	}
	// The first and last segments must leave and enter the node outwards.
	if len(rt.Points) >= 2 {
		a, b := rt.Points[0], rt.Points[1]
		if (rt.FromSide == SideLeft && b.X > a.X-eps) || (rt.FromSide == SideRight && b.X < a.X+eps) {
			v.addf("edge %q: first segment does not leave the node outwards", e.ID)
		}
		a, b = rt.Points[len(rt.Points)-1], rt.Points[len(rt.Points)-2]
		if (rt.ToSide == SideLeft && b.X > a.X-eps) || (rt.ToSide == SideRight && b.X < a.X+eps) {
			v.addf("edge %q: last segment does not enter the node from outside", e.ID)
		}
	}
}

// distance is the gap between an axis-parallel segment and a rectangle,
// zero if they touch or intersect.
func distance(s rseg, rc Rect) float64 {
	dx := max(rc.X-s.x1, s.x0-(rc.X+rc.W), 0)
	dy := max(rc.Y-s.y1, s.y0-(rc.Y+rc.H), 0)
	return math.Hypot(dx, dy)
}

func (v *validator) checkSegmentsVsNodes(g Graph, rects []Rect, segs []rseg, r Result, o Options) {
	for _, s := range segs {
		e := g.Edges[s.edge]
		last := len(r.Edges[s.edge].Points) - 2
		for n, rc := range rects {
			inner := Rect{rc.X + eps, rc.Y + eps, rc.W - 2*eps, rc.H - 2*eps}
			sr := Rect{s.x0, s.y0, s.x1 - s.x0, s.y1 - s.y0}
			if sr.X < inner.X+inner.W && inner.X < sr.X+sr.W && sr.Y < inner.Y+inner.H && inner.Y < sr.Y+sr.H {
				v.addf("edge %q: segment %d passes through node %q", e.ID, s.index, g.Nodes[n].ID)
				continue
			}
			touches := (s.index == 0 && n == e.From) || (s.index == last && n == e.To)
			if !touches && distance(s, rc) < o.EdgeSpacing-1e-3 {
				v.addf("edge %q: segment %d is %.1f from node %q", e.ID, s.index, distance(s, rc), g.Nodes[n].ID)
			}
		}
	}
}

// exempt reports whether two edges may run on top of each other: they are
// merged into one port or share a port at one of their ends.
func exempt(g Graph, grp []int, a, b int) bool {
	if grp[a] == grp[b] {
		return true
	}
	ea, eb := g.Edges[a], g.Edges[b]
	ends := func(e Edge) [2][2]int { return [2][2]int{{e.From, e.FromPort}, {e.To, e.ToPort}} }
	for _, x := range ends(ea) {
		for _, y := range ends(eb) {
			if x == y {
				return true
			}
		}
	}
	return false
}

func (v *validator) checkParallel(g Graph, segs []rseg, o Options) {
	grp := mergeGroup(&g, o)
	S := o.EdgeSpacing - 1e-3
	for _, horiz := range []bool{true, false} {
		var ss []rseg
		for _, s := range segs {
			if s.horizontal() == horiz {
				if !horiz {
					// Swap axes so that the same code checks verticals.
					s.x0, s.y0, s.x1, s.y1 = s.y0, s.x0, s.y1, s.x1
				}
				ss = append(ss, s)
			}
		}
		slices.SortFunc(ss, func(a, b rseg) int { return cmp.Compare(a.y0, b.y0) })
		for i := range ss {
			for j := i + 1; j < len(ss) && ss[j].y0-ss[i].y0 < S; j++ {
				a, b := ss[i], ss[j]
				if a.edge == b.edge || exempt(g, grp, a.edge, b.edge) {
					continue
				}
				gap := max(a.x0, b.x0) - min(a.x1, b.x1) // negative when they overlap
				collinear := b.y0-a.y0 < eps
				if gap < -eps || (collinear && gap < S) {
					v.addf("edges %q and %q: parallel segments %.1f apart (overlap %.1f)",
						g.Edges[a.edge].ID, g.Edges[b.edge].ID, b.y0-a.y0, -gap)
				}
			}
		}
	}
}

func (v *validator) checkLabels(g Graph, rects []Rect, r Result) {
	var labels []int
	for i, e := range g.Edges {
		lb := r.Edges[i].Label
		if e.LabelWidth <= 0 || e.LabelHeight <= 0 {
			continue
		}
		if math.Abs(lb.W-e.LabelWidth) > eps || math.Abs(lb.H-e.LabelHeight) > eps {
			v.addf("edge %q: label is %vx%v, want %vx%v", e.ID, lb.W, lb.H, e.LabelWidth, e.LabelHeight)
		}
		v.inBounds(lb, r, fmt.Sprintf("edge %q label", e.ID))
		for n, rc := range rects {
			if overlap(lb, rc) {
				v.addf("edge %q: label overlaps node %q", e.ID, g.Nodes[n].ID)
			}
		}
		labels = append(labels, i)
	}
	for x, i := range labels {
		for _, j := range labels[x+1:] {
			if overlap(r.Edges[i].Label, r.Edges[j].Label) {
				v.addf("labels of edges %q and %q overlap", g.Edges[i].ID, g.Edges[j].ID)
			}
		}
	}
}
