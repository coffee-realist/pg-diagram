package layout

import (
	"math"
)

// arc is a directed edge of the layering graph: the child (FK owner) must
// end up right of the parent (referenced table).
type arc struct{ child, parent int }

// feedbackArcSet returns, per arc, whether to reverse it so that the arcs
// form a DAG. It is the greedy heuristic of Eades, Lin and Smyth: peel off
// sinks and sources, otherwise take the node with the largest out-in degree
// difference; arcs pointing backwards in the resulting sequence are reversed.
// Ties go to the smallest node index, so the result is deterministic.
func feedbackArcSet(n int, arcs []arc) []bool {
	outW := make([]int, n)
	inW := make([]int, n)
	outA := make([][]int, n)
	inA := make([][]int, n)
	for i, a := range arcs {
		outW[a.child]++
		inW[a.parent]++
		outA[a.child] = append(outA[a.child], i)
		inA[a.parent] = append(inA[a.parent], i)
	}
	removed := make([]bool, n)
	remove := func(v int) {
		removed[v] = true
		for _, i := range outA[v] {
			inW[arcs[i].parent]--
		}
		for _, i := range inA[v] {
			outW[arcs[i].child]--
		}
	}
	var head, tail []int // tail is built in reverse
	left := n
	for left > 0 {
		for changed := true; changed; {
			changed = false
			for v := range n {
				if removed[v] {
					continue
				}
				switch {
				case outW[v] == 0:
					tail = append(tail, v)
				case inW[v] == 0:
					head = append(head, v)
				default:
					continue
				}
				remove(v)
				left--
				changed = true
			}
		}
		if left == 0 {
			break
		}
		best, bestD := -1, math.MinInt
		for v := range n {
			if !removed[v] && outW[v]-inW[v] > bestD {
				best, bestD = v, outW[v]-inW[v]
			}
		}
		head = append(head, best)
		remove(best)
		left--
	}
	pos := make([]int, n)
	for i, v := range head {
		pos[v] = i
	}
	for i, v := range tail {
		pos[v] = n - 1 - i
	}
	rev := make([]bool, len(arcs))
	for i, a := range arcs {
		rev[i] = pos[a.child] > pos[a.parent]
	}
	return rev
}

// layering assigns layers to the nodes of a DAG given as child→parent arcs.
type layering struct {
	n        int
	arcs     []arc
	weights  []int   // per arc, at least 1
	children [][]int // node → arc indexes where it is the parent
	parents  [][]int // node → arc indexes where it is the child
	layer    []int
}

func newLayering(n int, arcs []arc, weights []int) *layering {
	l := &layering{n: n, arcs: arcs, weights: make([]int, len(arcs)),
		children: make([][]int, n), parents: make([][]int, n)}
	for i, a := range arcs {
		l.weights[i] = 1
		if i < len(weights) {
			l.weights[i] = max(weights[i], 1)
		}
		l.children[a.parent] = append(l.children[a.parent], i)
		l.parents[a.child] = append(l.parents[a.child], i)
	}
	return l
}

// simplexPivots bounds the network simplex pivots per node; real schemas
// need far fewer, the bound only caps the time on pathological input.
const simplexPivots = 50

// assignLayers places parents left of children, minimises the weighted
// span of the arcs (weights may be nil: all 1), splits layers taller than
// the height bound and drops empty layers. heights are the node heights
// plus the vertical gap; scale multiplies the height bound.
func assignLayers(n int, arcs []arc, weights []int, heights, widths []float64, scale float64, o Options) []int {
	l := newLayering(n, arcs, weights)
	l.longestPath()
	runSimplex(n, arcs, l.weights, l.layer, simplexPivots*n+100)
	area := 0.0
	tallest := 0.0
	for v := range n {
		area += heights[v] * (widths[v] + o.LayerGap)
		tallest = max(tallest, heights[v])
	}
	bound := max(scale*math.Sqrt(area/o.AspectRatio), tallest)
	l.balance(heights, bound)
	l.compress()
	return l.layer
}

// longestPath puts every node one layer right of its rightmost parent.
func (l *layering) longestPath() {
	l.layer = make([]int, l.n)
	pending := make([]int, l.n) // parents not yet placed
	var queue []int
	for v := range l.n {
		pending[v] = len(l.parents[v])
		if pending[v] == 0 {
			queue = append(queue, v)
		}
	}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, i := range l.children[v] {
			c := l.arcs[i].child
			l.layer[c] = max(l.layer[c], l.layer[v]+1)
			pending[c]--
			if pending[c] == 0 {
				queue = append(queue, c)
			}
		}
	}
}

// maxPush bounds the number of nodes shifted together by one balancing move.
const maxPush = 6

// balance moves nodes out of layers whose total height exceeds bound into
// the next layer, creating layers as needed. A move shifts the node and the
// children it would otherwise collide with; the cheapest move in added
// weighted edge span wins. This keeps a table referenced by sixty others from producing a
// single column of sixty boxes.
func (l *layering) balance(heights []float64, bound float64) {
	total := map[int]float64{}
	nl := 0
	for v := range l.n {
		total[l.layer[v]] += heights[v]
		nl = max(nl, l.layer[v]+1)
	}
	inSet := make([]bool, l.n)
	for layer := 0; layer < nl && layer < l.n; layer++ {
		for total[layer] > bound {
			var best []int
			bestCost, bestH := math.MaxInt, 0.0
			for v := range l.n {
				if l.layer[v] != layer {
					continue
				}
				set := l.pushSet(v, inSet)
				if set == nil {
					continue
				}
				cost := l.pushCost(set, inSet)
				for _, u := range set {
					inSet[u] = false
				}
				if cost < bestCost || (cost == bestCost && heights[v] > bestH) {
					best, bestCost, bestH = set, cost, heights[v]
				}
			}
			if best == nil || total[layer]-bestH <= 0 {
				break
			}
			for _, u := range best {
				total[l.layer[u]] -= heights[u]
				l.layer[u]++
				total[l.layer[u]] += heights[u]
				nl = max(nl, l.layer[u]+1)
			}
		}
	}
}

// pushSet returns v and the children that must move with it when v moves
// one layer right, marking them in inSet, or nil if the set is too large.
func (l *layering) pushSet(v int, inSet []bool) []int {
	set := []int{v}
	inSet[v] = true
	for k := 0; k < len(set); k++ {
		s := set[k]
		for _, i := range l.children[s] {
			c := l.arcs[i].child
			if !inSet[c] && l.layer[c] == l.layer[s]+1 {
				if len(set) == maxPush {
					for _, u := range set {
						inSet[u] = false
					}
					return nil
				}
				inSet[c] = true
				set = append(set, c)
			}
		}
	}
	return set
}

// pushCost is the change in weighted edge span when set moves one layer
// right.
func (l *layering) pushCost(set []int, inSet []bool) int {
	cost := 0
	for _, s := range set {
		for _, i := range l.parents[s] {
			if !inSet[l.arcs[i].parent] {
				cost += l.weights[i]
			}
		}
		for _, i := range l.children[s] {
			if !inSet[l.arcs[i].child] {
				cost -= l.weights[i]
			}
		}
	}
	return cost
}

// compress removes empty layers; arcs keep pointing right.
func (l *layering) compress() {
	nl := 0
	for _, x := range l.layer {
		nl = max(nl, x+1)
	}
	used := make([]bool, nl)
	for _, x := range l.layer {
		used[x] = true
	}
	shift := make([]int, nl)
	k := 0
	for x := range nl {
		shift[x] = k
		if used[x] {
			k++
		}
	}
	for v, x := range l.layer {
		l.layer[v] = shift[x]
	}
}
