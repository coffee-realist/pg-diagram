package layout

import (
	"cmp"
	"math"
	"slices"
	"sort"
)

// rseg is one axis-parallel segment of a route: x0 ≤ x1 and y0 ≤ y1.
type rseg struct {
	x0, y0, x1, y1 float64
	edge           int
	index          int // position in the route
}

func (s rseg) horizontal() bool { return s.y1-s.y0 < eps }

// routeSegments splits all routes into segments, skipping zero-length ones.
func routeSegments(r *Result) []rseg {
	var out []rseg
	for e, rt := range r.Edges {
		for i := 0; i+1 < len(rt.Points); i++ {
			a, b := rt.Points[i], rt.Points[i+1]
			if math.Abs(a.X-b.X) < eps && math.Abs(a.Y-b.Y) < eps {
				continue
			}
			out = append(out, rseg{min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X), max(a.Y, b.Y), e, i})
		}
	}
	return out
}

// mergeGroup returns, per edge, the group whose members may share segments:
// edges into one port with MergeTargets, otherwise the edge alone.
func mergeGroup(g *Graph, o Options) []int {
	grp := make([]int, len(g.Edges))
	first := map[[2]int]int{}
	for i, e := range g.Edges {
		grp[i] = i
		if !o.MergeTargets {
			continue
		}
		k := [2]int{e.To, e.ToPort}
		if f, ok := first[k]; ok {
			grp[i] = f
		} else {
			first[k] = i
		}
	}
	return grp
}

// measure computes the quality numbers of a result (all but Layers).
func measure(g *Graph, o Options, r *Result) Stats {
	var st Stats
	for _, rt := range r.Edges {
		st.Bends += max(len(rt.Points)-2, 0)
		for i := 0; i+1 < len(rt.Points); i++ {
			st.EdgeLength += math.Abs(rt.Points[i+1].X-rt.Points[i].X) + math.Abs(rt.Points[i+1].Y-rt.Points[i].Y)
		}
	}
	st.Crossings = countCrossings(routeSegments(r), mergeGroup(g, o))
	return st
}

// countCrossings counts proper crossings between segments of edges of
// different merge groups. Merged edges share segments, so one crossing
// point between two groups counts once however many edges pass it.
func countCrossings(segs []rseg, grp []int) int {
	var hs, vs []rseg
	for _, s := range segs {
		if s.horizontal() {
			hs = append(hs, s)
		} else {
			vs = append(vs, s)
		}
	}
	slices.SortFunc(vs, func(a, b rseg) int { return cmp.Compare(a.x0, b.x0) })
	type hit struct {
		x, y float64
		a, b int
	}
	seen := map[hit]struct{}{}
	for _, h := range hs {
		i := sort.Search(len(vs), func(i int) bool { return vs[i].x0 > h.x0+eps })
		for ; i < len(vs) && vs[i].x0 < h.x1-eps; i++ {
			v := vs[i]
			if h.y0 <= v.y0+eps || h.y0 >= v.y1-eps {
				continue
			}
			ga, gb := grp[h.edge], grp[v.edge]
			if ga == gb {
				continue
			}
			seen[hit{math.Round(v.x0 * 1000), math.Round(h.y0 * 1000), min(ga, gb), max(ga, gb)}] = struct{}{}
		}
	}
	return len(seen)
}
