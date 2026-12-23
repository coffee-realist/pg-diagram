package layout

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// gapBelow is the minimum vertical distance between the bottom of lnode a
// and the top of lnode b right below it in the same layer.
func (s *state) gapBelow(a, b int) float64 {
	da, db := s.ln[a].dummy(), s.ln[b].dummy()
	switch {
	case da && db:
		return s.o.EdgeSpacing
	case da || db:
		return max(s.o.EdgeSpacing, s.o.NodeGap/2)
	default:
		return s.o.NodeGap
	}
}

// rigid is the weight of a dummy's wish to follow its target: large
// enough that the dummy lands within a few micropixels of it, small enough
// to keep the sums of isotonic regression exact to about 1e-6 px.
const rigid = 1e9

// heightSlacks are the height budgets of assignY, as factors of the
// tallest layer, loosest last: a tight budget keeps short layers from
// spreading their tables thinly over the height of the drawing, a loose
// one lets tables and long edges align with their neighbours; the score
// of the finished drawing decides (see layoutComponent). The middle one
// is used for the quick layouts of fitLayers.
var heightSlacks = []float64{1.15, 1.4, math.Inf(1)}

// snapTolerance is how far straighten may squeeze a gap to make an edge
// exactly straight; it is far below anything visible.
const snapTolerance = 1e-4

// wishWeight says how strongly lnode v wants to align its port with the
// other end of half h. A dummy follows the end towards its target port
// firmly and the rest of its chain less firmly, so that a long or merged
// edge stays one straight line while the tables that join it move to it.
// The firm weight grows with the edges on the segment: a jog in a bus
// bends every edge on it, so a bus wins over a single long edge.
func (s *state) wishWeight(v int, h half, out bool) float64 {
	n, u := &s.ln[v], &s.ln[h.other]
	if !n.dummy() {
		if u.dummy() {
			return 4
		}
		return 1
	}
	if s.segs[h.seg].targetRight == out {
		return rigid * float64(len(s.segs[h.seg].edges))
	}
	if u.dummy() {
		return 30
	}
	return 1
}

// assignY sets the top of every lnode. Each layer in turn is placed by
// isotonic regression: every node wants the Y that aligns its ports with
// those of its neighbours (weighted median of the wishes), subject to the
// order and minimum gaps of the layer. Layers are swept down and up a number
// of rounds.
func (s *state) assignY(ctx context.Context) error {
	tallest := 0.0
	heights := make([]float64, s.nl)
	for l, layer := range s.layers {
		y := 0.0
		for i, v := range layer {
			if i > 0 {
				y += s.gapBelow(layer[i-1], v)
			}
			s.ln[v].y = y
			y += s.ln[v].h
		}
		heights[l] = y
		tallest = max(tallest, y)
	}
	s.yMin, s.yMax = math.Inf(-1), math.Inf(1)
	if !math.IsInf(s.slack, 1) {
		s.yMin = -tallest * (s.slack - 1) / 2
		s.yMax = tallest * (s.slack + 1) / 2
	}
	for l, layer := range s.layers {
		for _, v := range layer {
			s.ln[v].y += (tallest - heights[l]) / 2
		}
	}
	p := newPlacer()
	rounds := 4 + 4*min(s.o.Effort, 3)
	for range rounds {
		if err := ctx.Err(); err != nil {
			return err
		}
		moved := 0.0
		for l := range s.nl {
			moved = max(moved, s.placeLayer(l, p))
		}
		for l := s.nl - 1; l >= 0; l-- {
			moved = max(moved, s.placeLayer(l, p))
		}
		if moved < 0.5 {
			break
		}
	}
	// A last sweep from the left lets dummies catch up with their targets,
	// which are mostly on the left.
	for l := range s.nl {
		s.placeLayer(l, p)
	}
	s.finishY()
	return nil
}

// finishY cleans up a vertical placement: straighten nearly straight
// edges, untangle swapped long edges and remove empty bands.
func (s *state) finishY() {
	p := newPlacer()
	for range 2 {
		for l := range s.nl {
			s.straighten(l, p)
		}
	}
	s.untangleSwaps()
	s.compactBands()
}

// untangleSwaps handles two long edges that swap places between adjacent
// layers so tightly that each one's pin on one side of the channel is level
// with the other's pin on the other side. No pair of single trunks can
// route that without two horizontal segments overlapping, so the dummies
// on the right exchange places instead: both edges get straighter and the
// crossing moves one channel on, where the check repeats.
func (s *state) untangleSwaps() {
	S := s.o.EdgeSpacing
	for l := 1; l < s.nl; l++ {
		layer := s.layers[l]
		for i := 0; i+1 < len(layer); i++ {
			u, v := layer[i], layer[i+1]
			nu, nv := &s.ln[u], &s.ln[v]
			if !nu.dummy() || !nv.dummy() || len(nu.in) != 1 || len(nv.in) != 1 {
				continue
			}
			pu, pv := nu.in[0], nv.in[0] // predecessors in layer l-1
			if s.pos[pu.other] <= s.pos[pv.other] {
				continue
			}
			yu, yv := s.portY(pu.other, pu.oport), s.portY(pv.other, pv.oport)
			if math.Abs(yv-nu.y) >= S-eps || math.Abs(yu-nv.y) >= S-eps {
				continue
			}
			layer[i], layer[i+1] = v, u
			s.pos[u], s.pos[v] = i+1, i
			nu.y, nv.y = nv.y, nu.y
		}
	}
}

// compactBands removes empty horizontal bands: where no node or dummy of
// any layer covers a range of Y taller than two node gaps, everything
// below moves up. Alignment can push two loosely coupled groups of tables
// far apart; only vertical segments cross such a band, so shrinking it
// keeps every straight edge straight. It also moves the top to 0.
func (s *state) compactBands() {
	type span struct{ y0, y1 float64 }
	spans := make([]span, len(s.ln))
	for v := range s.ln {
		spans[v] = span{s.ln[v].y, s.ln[v].y + s.ln[v].h}
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.y0, b.y0) })
	maxGap := 2 * s.o.NodeGap
	type cut struct{ at, by float64 }
	cuts := []cut{{math.Inf(-1), spans[0].y0}} // shift to put the top at 0
	reach := spans[0].y1
	for _, sp := range spans[1:] {
		if sp.y0-reach > maxGap {
			cuts = append(cuts, cut{reach, sp.y0 - reach - maxGap})
		}
		reach = max(reach, sp.y1)
	}
	for v := range s.ln {
		y := s.ln[v].y
		shift := 0.0
		for _, c := range cuts {
			if y > c.at {
				shift += c.by
			}
		}
		s.ln[v].y = y - shift
	}
}

// placer holds scratch buffers for placeLayer.
type placer struct {
	wish       []wish
	d, w, gaps []float64
	y          []float64
}

type wish struct{ y, w float64 }

func newPlacer() *placer { return &placer{} }

// wishes collects in p.wish where lnode v would like its top to be.
func (s *state) wishes(v int, p *placer) {
	n := &s.ln[v]
	p.wish = p.wish[:0]
	for k, hs := range [][]half{n.in, n.out} {
		for _, h := range hs {
			want := s.portY(h.other, h.oport) - n.ports[h.port]
			p.wish = append(p.wish, wish{want, s.wishWeight(v, h, k == 1)})
		}
	}
}

// straighten moves each node of layer l onto its strongest wish that the
// free space around it allows, so that nearly straight edges become
// exactly straight instead of having two tiny bends.
func (s *state) straighten(l int, p *placer) {
	layer := s.layers[l]
	for i, v := range layer {
		lo, hi := min(s.yMin, s.ln[v].y), max(s.yMax-s.ln[v].h, s.ln[v].y)
		if i > 0 {
			u := layer[i-1]
			lo = s.ln[u].y + s.ln[u].h + s.gapBelow(u, v)
		}
		if i+1 < len(layer) {
			u := layer[i+1]
			hi = s.ln[u].y - s.gapBelow(v, u) - s.ln[v].h
		}
		s.wishes(v, p)
		y := s.ln[v].y
		slices.SortFunc(p.wish, func(a, b wish) int {
			if c := cmp.Compare(b.w, a.w); c != 0 {
				return c
			}
			return cmp.Compare(math.Abs(a.y-y), math.Abs(b.y-y))
		})
		for _, w := range p.wish {
			if w.y >= lo-snapTolerance && w.y <= hi+snapTolerance {
				s.ln[v].y = w.y
				break
			}
		}
	}
}

// placeLayer solves layer l and returns the largest move of a node.
func (s *state) placeLayer(l int, p *placer) float64 {
	layer := s.layers[l]
	p.d, p.w, p.gaps = p.d[:0], p.w[:0], p.gaps[:0]
	for i, v := range layer {
		n := &s.ln[v]
		s.wishes(v, p)
		if i > 0 {
			p.gaps = append(p.gaps, s.ln[layer[i-1]].h+s.gapBelow(layer[i-1], v))
		}
		if len(p.wish) == 0 {
			p.d = append(p.d, n.y)
			p.w = append(p.w, 1e-3)
			continue
		}
		d, w := weightedMedian(p.wish)
		p.d = append(p.d, d)
		p.w = append(p.w, w)
	}
	p.y = isotonic(p.d, p.w, p.gaps, p.y)
	// Keep the layer within the height budget: clamping the solution of an
	// isotonic regression to bounds on z solves the bounded problem.
	packed := s.ln[layer[len(layer)-1]].h
	for _, g := range p.gaps {
		packed += g
	}
	top, bottom := s.yMin, max(s.yMax-packed, s.yMin)
	off := 0.0
	for i := range p.y {
		if i > 0 {
			off += p.gaps[i-1]
		}
		p.y[i] = min(max(p.y[i]-off, top), bottom) + off
	}
	moved := 0.0
	for i, v := range layer {
		moved = max(moved, math.Abs(s.ln[v].y-p.y[i]))
		s.ln[v].y = p.y[i]
	}
	return moved
}

// weightedMedian returns the lower weighted median of the wishes, so that
// at least one edge is exactly straight, and their total weight. It sorts ws.
func weightedMedian(ws []wish) (y, total float64) {
	slices.SortFunc(ws, func(a, b wish) int { return cmp.Compare(a.y, b.y) })
	for _, x := range ws {
		total += x.w
	}
	acc := 0.0
	for _, x := range ws {
		acc += x.w
		if acc*2 >= total {
			return x.y, total
		}
	}
	return ws[len(ws)-1].y, total
}

// isotonic minimises Σ w[i]·|y[i]−d[i]| subject to y[i+1] ≥ y[i] + gaps[i]
// by pool-adjacent-violators on z[i] = y[i] − Σ gaps[:i], each pool taking
// the weighted median of its members. The absolute (not squared) error
// keeps most members of a pool exactly where they want to be instead of
// spreading the error over all of them, which means fewer bent edges. All
// weights must be positive. The result is written to out (reused if large
// enough).
func isotonic(d, w, gaps, out []float64) []float64 {
	n := len(d)
	out = slices.Grow(out[:0], n)[:n]
	t := make([]float64, n) // targets of z
	off := 0.0
	for i := range n {
		if i > 0 {
			off += gaps[i-1]
		}
		t[i] = d[i] - off
	}
	// Pools are adjacent ranges of indexes; mem[start:end] holds the
	// members of a pool sorted by target, so two pools merge in place.
	type pool struct {
		start, end int
		z, total   float64
	}
	mem := make([]wish, n)
	tmp := make([]wish, n)
	pools := make([]pool, 0, n)
	for i := range n {
		mem[i] = wish{t[i], w[i]}
		pools = append(pools, pool{start: i, end: i + 1, z: t[i], total: w[i]})
		for len(pools) > 1 && pools[len(pools)-2].z > pools[len(pools)-1].z {
			a, b := pools[len(pools)-2], pools[len(pools)-1]
			m := mergeWishes(tmp[a.start:a.start], mem[a.start:a.end], mem[b.start:b.end])
			copy(mem[a.start:b.end], m)
			total := a.total + b.total
			pools = pools[:len(pools)-1]
			pools[len(pools)-1] = pool{start: a.start, end: b.end, z: sortedMedian(mem[a.start:b.end], total), total: total}
		}
	}
	for k, p := range pools {
		end := n
		if k+1 < len(pools) {
			end = pools[k+1].start
		}
		for i := p.start; i < end; i++ {
			out[i] = p.z
		}
	}
	off = 0
	for i := range n {
		if i > 0 {
			off += gaps[i-1]
		}
		out[i] += off
	}
	return out
}

// mergeWishes appends the merge of two slices sorted by y to out.
func mergeWishes(out, a, b []wish) []wish {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i].y <= b[j].y {
			out = append(out, a[i])
			i++
		} else {
			out = append(out, b[j])
			j++
		}
	}
	out = append(out, a[i:]...)
	return append(out, b[j:]...)
}

// sortedMedian is the lower weighted median of wishes sorted by y.
func sortedMedian(ws []wish, total float64) float64 {
	acc := 0.0
	for _, x := range ws {
		acc += x.w
		if acc*2 >= total {
			return x.y
		}
	}
	return ws[len(ws)-1].y
}

// targetPin returns the pin (lnode, port) at the end of dummy v's segment
// towards its target port and the number of edges on that segment.
func (s *state) targetPin(v int) (u, port, edges int, ok bool) {
	n := &s.ln[v]
	for _, h := range n.in {
		if !s.segs[h.seg].targetRight {
			return h.other, h.oport, len(s.segs[h.seg].edges), true
		}
	}
	for _, h := range n.out {
		if s.segs[h.seg].targetRight {
			return h.other, h.oport, len(s.segs[h.seg].edges), true
		}
	}
	return 0, 0, 0, false
}

// reslotDummies moves each dummy that could not stay level with its target
// past the tables that blocked it, into the slot of its layer where its
// target's Y lies, when the crossings this adds cost less than the bends
// it saves (4 bends per crossing, as in score; a jog costs 2 bends per
// edge on the chain). Layers go left to right, the direction in which
// most chains run from their targets. It reports whether anything moved;
// the caller then places the layers again.
func (s *state) reslotDummies() bool {
	moved := false
	for l := range s.nl {
		layer := s.layers[l]
		for i := 0; i < len(layer); i++ {
			v := layer[i]
			if !s.ln[v].dummy() {
				continue
			}
			u, port, edges, ok := s.targetPin(v)
			if !ok {
				continue
			}
			want := s.portY(u, port)
			if math.Abs(want-s.ln[v].y) < eps {
				continue
			}
			// Walk towards want over tables whose middle it passes.
			dir := 1
			if want < s.ln[v].y {
				dir = -1
			}
			j, delta := i, 0
			for k := i + dir; k >= 0 && k < len(layer); k += dir {
				t := &s.ln[layer[k]]
				mid := t.y + t.h/2
				if (dir < 0 && want >= mid) || (dir > 0 && want <= mid) {
					break
				}
				if t.dummy() {
					// Pass a lighter chain only if it is not where it wants
					// to be either.
					tu, tp, te, ok := s.targetPin(layer[k])
					if !ok || te >= edges || math.Abs(s.portY(tu, tp)-t.y) < eps {
						break
					}
				}
				above, below := v, layer[k]
				if dir < 0 {
					above, below = layer[k], v
				}
				cur, swapped := s.pairCrossings(above, below)
				delta += swapped - cur
				j = k
			}
			if j == i || 4*delta >= 2*edges {
				continue
			}
			if dir > 0 {
				copy(layer[i:j], layer[i+1:j+1])
			} else {
				copy(layer[j+1:i+1], layer[j:i])
			}
			layer[j] = v
			for k := min(i, j); k <= max(i, j); k++ {
				s.pos[layer[k]] = k
			}
			moved = true
		}
	}
	return moved
}
