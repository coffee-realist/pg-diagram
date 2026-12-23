package layout

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// frac is the relative position of a port inside its node, in (0, 1): ports
// of one node are ordered top to bottom between this node and the next.
func (s *state) frac(v, port int) float64 {
	n := &s.ln[v]
	if n.dummy() {
		return 0.5
	}
	return n.ports[port] / n.h
}

// key is the position of a port in its layer used for crossing counts.
func (s *state) key(v, port int) float64 { return float64(s.pos[v]) + s.frac(v, port) }

// orderCandidates minimises crossings: from several deterministic initial
// orders it runs barycenter sweeps over port positions and transpositions
// and keeps, per start, the order with the fewest crossings counted on the
// layered graph. The caller picks among the candidates by the quality of
// the finished drawing, because the count here ignores how channels route.
func (s *state) orderCandidates(ctx context.Context) ([][][]int, error) {
	effort := min(s.o.Effort, 3)
	inits := []func() [][]int{
		func() [][]int { return s.dfsOrder(false) },
		s.indexOrder,
		func() [][]int { return s.bfsOrder(false) },
		func() [][]int { return s.dfsOrder(true) },
		func() [][]int { return s.bfsOrder(true) },
		func() [][]int { return reversedLayers(s.indexOrder()) },
	}[:[]int{1, 4, 6}[effort-1]]
	// Each start also offers the order it had after the rounds of every
	// lower effort, so a higher effort only adds candidates and the score
	// of the chosen drawing never gets worse.
	var cands [][][]int
	for _, init := range inits {
		s.setOrder(init())
		best := s.crossings()
		bestOrder := cloneLayers(s.layers)
		local, stale := best, 0
		var snaps [][][]int
		for it := 1; it <= 4+4*effort; it++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if best > 0 && stale < 3 {
				for l := 1; l < s.nl; l++ {
					s.sweepLayer(l, true)
				}
				s.transposeAll()
				for l := s.nl - 2; l >= 0; l-- {
					s.sweepLayer(l, false)
				}
				s.transposeAll()
				c := s.crossings()
				if c < best {
					best = c
					bestOrder = cloneLayers(s.layers)
				}
				if c < local {
					local, stale = c, 0
				} else {
					stale++
				}
			}
			if it%4 == 0 && it >= 8 {
				snaps = append(snaps, bestOrder)
			}
		}
		for _, sn := range snaps {
			s.setOrder(cloneLayers(sn))
			s.centerAll()
			if !slices.ContainsFunc(cands, func(c [][]int) bool { return sameLayers(c, s.layers) }) {
				cands = append(cands, cloneLayers(s.layers))
			}
		}
	}
	return cands, nil
}

func sameLayers(a, b [][]int) bool {
	for i := range a {
		if !slices.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

func reversedLayers(ls [][]int) [][]int {
	for _, l := range ls {
		slices.Reverse(l)
	}
	return ls
}

// centerAll centres bus dummies among the tables that join them in every
// layer (see centerDummies), keeping a layer's change only if it adds no
// crossings to the two channels beside it.
func (s *state) centerAll() {
	var cc crossCounter
	for l := range s.nl {
		for _, in := range []bool{true, false} {
			before := cc.count(s, l-1) + cc.count(s, l)
			saved := slices.Clone(s.layers[l])
			layer := s.layers[l]
			for i := 0; i < len(layer); {
				k, ok := s.soleNeighbour(layer[i], in)
				j := i + 1
				for ok && j < len(layer) {
					if k2, ok2 := s.soleNeighbour(layer[j], in); !ok2 || k2 != k {
						break
					}
					j++
				}
				s.centerDummies(layer[i:j])
				i = j
			}
			s.setLayerPos(l)
			if cc.count(s, l-1)+cc.count(s, l) > before {
				copy(layer, saved)
				s.setLayerPos(l)
			}
		}
	}
}

// setLayerPos updates pos for the nodes of layer l.
func (s *state) setLayerPos(l int) {
	for i, v := range s.layers[l] {
		s.pos[v] = i
	}
}

// soleNeighbour returns the pin (lnode, port) at the other end of v's only
// segment on one side.
func (s *state) soleNeighbour(v int, in bool) ([2]int, bool) {
	hs := s.ln[v].out
	if in {
		hs = s.ln[v].in
	}
	if len(hs) == 0 {
		return [2]int{}, false
	}
	k := [2]int{hs[0].other, hs[0].oport}
	for _, h := range hs[1:] {
		if h.other != k[0] || h.oport != k[1] {
			return [2]int{}, false
		}
	}
	return k, true
}

func cloneLayers(ls [][]int) [][]int {
	out := make([][]int, len(ls))
	for i, l := range ls {
		out[i] = slices.Clone(l)
	}
	return out
}

func (s *state) setOrder(ls [][]int) {
	s.layers = ls
	for _, l := range ls {
		for i, v := range l {
			s.pos[v] = i
		}
	}
}

// indexOrder keeps real nodes in input order and dummies in creation order.
func (s *state) indexOrder() [][]int {
	ls := make([][]int, s.nl)
	for v := range s.ln {
		ls[s.ln[v].layer] = append(ls[s.ln[v].layer], v)
	}
	return ls
}

// roots are the real lnodes sorted by layer, then input order (reversed
// within a layer if asked).
func (s *state) roots(reverse bool) []int {
	r := make([]int, len(s.nodes))
	for i := range r {
		r[i] = i
		if reverse {
			r[i] = len(r) - 1 - i
		}
	}
	slices.SortStableFunc(r, func(a, b int) int { return s.layer[a] - s.layer[b] })
	return r
}

// dfsOrder places nodes in depth-first visiting order: related tables end
// up close together. reverse starts from the last root.
func (s *state) dfsOrder(reverse bool) [][]int {
	ls := make([][]int, s.nl)
	seen := make([]bool, len(s.ln))
	var stack []int
	for _, r := range s.roots(reverse) {
		if seen[r] {
			continue
		}
		stack = append(stack[:0], r)
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[v] {
				continue
			}
			seen[v] = true
			ls[s.ln[v].layer] = append(ls[s.ln[v].layer], v)
			n := &s.ln[v]
			for i := len(n.in) - 1; i >= 0; i-- {
				if !seen[n.in[i].other] {
					stack = append(stack, n.in[i].other)
				}
			}
			for i := len(n.out) - 1; i >= 0; i-- {
				if !seen[n.out[i].other] {
					stack = append(stack, n.out[i].other)
				}
			}
		}
	}
	s.appendUnseen(ls, seen)
	return ls
}

// bfsOrder places nodes in breadth-first visiting order.
func (s *state) bfsOrder(reverse bool) [][]int {
	ls := make([][]int, s.nl)
	seen := make([]bool, len(s.ln))
	var queue []int
	for _, r := range s.roots(reverse) {
		if seen[r] {
			continue
		}
		seen[r] = true
		queue = append(queue[:0], r)
		for len(queue) > 0 {
			v := queue[0]
			queue = queue[1:]
			ls[s.ln[v].layer] = append(ls[s.ln[v].layer], v)
			n := &s.ln[v]
			for _, hs := range [][]half{n.out, n.in} {
				for _, h := range hs {
					if !seen[h.other] {
						seen[h.other] = true
						queue = append(queue, h.other)
					}
				}
			}
		}
	}
	s.appendUnseen(ls, seen)
	return ls
}

// appendUnseen adds lnodes no traversal reached (none in a connected
// component, kept for safety).
func (s *state) appendUnseen(ls [][]int, seen []bool) {
	for v := range s.ln {
		if !seen[v] {
			ls[s.ln[v].layer] = append(ls[s.ln[v].layer], v)
		}
	}
}

// sweepLayer reorders layer l by the barycenter of its neighbours' ports in
// the layer on the left (in) or on the right (out). Nodes without such
// neighbours keep their slots.
func (s *state) sweepLayer(l int, in bool) {
	layer := s.layers[l]
	type item struct {
		v   int
		bar float64
		pos int
	}
	items := make([]item, 0, len(layer))
	slots := make([]int, 0, len(layer))
	for i, v := range layer {
		hs := s.ln[v].out
		if in {
			hs = s.ln[v].in
		}
		if len(hs) == 0 {
			continue
		}
		sum := 0.0
		for _, h := range hs {
			sum += s.key(h.other, h.oport)
		}
		items = append(items, item{v: v, bar: sum / float64(len(hs)), pos: i})
		slots = append(slots, i)
	}
	slices.SortStableFunc(items, func(a, b item) int {
		if c := cmp.Compare(a.bar, b.bar); c != 0 {
			return c
		}
		return a.pos - b.pos
	})
	ordered := make([]int, len(items))
	for k, it := range items {
		ordered[k] = it.v
	}
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].bar-items[i].bar < 1e-9 {
			j++
		}
		s.centerDummies(ordered[i:j])
		i = j
	}
	for k, v := range ordered {
		layer[slots[k]] = v
	}
	for i, v := range layer {
		s.pos[v] = i
	}
}

// centerDummies moves the dummies of a run of nodes with equal barycenters
// (typically tables joining one bus and the bus itself) to the middle of
// the run by height, so that the bus can run straight with the tables
// spread evenly above and below it.
func (s *state) centerDummies(run []int) {
	var real, dummies []int
	total := 0.0
	for _, v := range run {
		if s.ln[v].dummy() {
			dummies = append(dummies, v)
		} else {
			real = append(real, v)
			total += s.ln[v].h
		}
	}
	if len(dummies) == 0 || len(real) < 2 {
		return
	}
	at, acc := len(real), 0.0
	for i, v := range real {
		if acc+s.ln[v].h/2 >= total/2 {
			at = i
			break
		}
		acc += s.ln[v].h
	}
	k := copy(run, real[:at])
	k += copy(run[k:], dummies)
	copy(run[k:], real[at:])
}

func (s *state) transposeAll() {
	for l := range s.nl {
		s.transposeLayer(l)
	}
}

// transposeLayer swaps neighbours of layer l while that removes crossings
// with both adjacent layers.
func (s *state) transposeLayer(l int) {
	layer := s.layers[l]
	for range 4 {
		changed := false
		for i := 0; i+1 < len(layer); i++ {
			u, v := layer[i], layer[i+1]
			uv, vu := s.pairCrossings(u, v)
			if vu < uv || (vu == uv && s.targetKey(v) < s.targetKey(u)-eps) {
				layer[i], layer[i+1] = v, u
				s.pos[u], s.pos[v] = i+1, i
				changed = true
			}
		}
		if !changed {
			return
		}
	}
}

// targetKey is, for a dummy, the key of its neighbour towards the target
// port; +Inf for real nodes. Ordering dummies of equal crossings by it keeps
// long edges from wanting to cross inside the layer, which would bend them.
func (s *state) targetKey(v int) float64 {
	n := &s.ln[v]
	if !n.dummy() {
		return math.Inf(1)
	}
	for _, h := range n.in {
		if !s.segs[h.seg].targetRight {
			return s.key(h.other, h.oport)
		}
	}
	for _, h := range n.out {
		if s.segs[h.seg].targetRight {
			return s.key(h.other, h.oport)
		}
	}
	return math.Inf(1)
}

// pairCrossings counts crossings among the segments of u and v with u above
// v (uv) and with v above u (vu).
func (s *state) pairCrossings(u, v int) (uv, vu int) {
	nu, nv := &s.ln[u], &s.ln[v]
	for side := range 2 {
		hu, hv := nu.in, nv.in
		if side == 1 {
			hu, hv = nu.out, nv.out
		}
		for _, a := range hu {
			ka := s.key(a.other, a.oport)
			for _, b := range hv {
				kb := s.key(b.other, b.oport)
				if ka > kb {
					uv++
				} else if kb > ka {
					vu++
				}
			}
		}
	}
	return uv, vu
}

// crossings counts crossings between segments over all channels.
func (s *state) crossings() int {
	total := 0
	var cc crossCounter
	for c := range s.nl {
		total += cc.count(s, c)
	}
	return total
}

// crossCounter counts the crossings of one channel with reusable buffers.
type crossCounter struct {
	pairs    [][2]float64
	buf, tmp []float64
}

func (cc *crossCounter) count(s *state, c int) int {
	if c < 0 || c >= s.nl {
		return 0
	}
	cc.pairs = cc.pairs[:0]
	for _, si := range s.chans[c] {
		sg := &s.segs[si]
		cc.pairs = append(cc.pairs, [2]float64{s.key(sg.left, sg.lport), s.key(sg.right, sg.rport)})
	}
	slices.SortFunc(cc.pairs, func(a, b [2]float64) int {
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return cmp.Compare(a[1], b[1])
	})
	cc.buf = cc.buf[:0]
	for _, p := range cc.pairs {
		cc.buf = append(cc.buf, p[1])
	}
	if cap(cc.tmp) < len(cc.buf) {
		cc.tmp = make([]float64, len(cc.buf))
	}
	return inversions(cc.buf, cc.tmp[:len(cc.buf)])
}

// inversions counts pairs i < j with a[i] > a[j], sorting a; tmp is scratch
// space of the same length.
func inversions(a, tmp []float64) int {
	if len(a) < 2 {
		return 0
	}
	m := len(a) / 2
	n := inversions(a[:m], tmp[:m]) + inversions(a[m:], tmp[m:])
	i, j, k := 0, m, 0
	for i < m && j < len(a) {
		if a[i] <= a[j] {
			tmp[k] = a[i]
			i++
		} else {
			tmp[k] = a[j]
			j++
			n += m - i
		}
		k++
	}
	k += copy(tmp[k:], a[i:m])
	copy(tmp[k:], a[j:])
	copy(a, tmp)
	return n
}
