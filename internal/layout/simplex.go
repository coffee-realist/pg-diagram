package layout

// simplex is the state of the network simplex method: the arcs with merged
// parallels, a spanning tree of tight arcs (slack 0) rooted per weakly
// connected part, its postorder numbers and the cut values of tree arcs.
type simplex struct {
	n      int
	tail   []int // parent: the arc's left end
	head   []int // child
	w      []int
	inc    [][]int // node → incident arc indexes
	tree   []bool  // per arc
	rank   []int
	parent []int // tree arc to the parent in the rooted tree, -1 for roots
	low    []int
	lim    []int
	cut    []int // per tree arc
	order  []int // nodes in tree postorder (roots last in their part)
	roots  []int
	next   int // where the search for a leaving arc resumes
}

// runSimplex finds layers that minimise the weighted total span of the
// arcs, Σ w·(layer[child] − layer[parent]), subject to every child being at
// least one layer right of its parents: the network simplex method of
// Gansner et al. ("A technique for drawing directed graphs", 1993), as in
// dagre.
//
// The arcs must form a DAG on n nodes; layer holds a feasible start (the
// longest-path layering) and receives the result, shifted to start at 0.
// Parallel arcs are merged by adding their weights. A disconnected graph is
// solved per weakly connected part. maxIter bounds the pivots; the result
// is feasible whenever it stops.
func runSimplex(n int, arcs []arc, weights []int, layer []int, maxIter int) {
	s := &simplex{n: n, rank: layer, inc: make([][]int, n)}
	idx := map[[2]int]int{}
	for i, a := range arcs {
		k := [2]int{a.parent, a.child}
		if j, ok := idx[k]; ok {
			s.w[j] += weights[i]
			continue
		}
		idx[k] = len(s.tail)
		s.tail = append(s.tail, a.parent)
		s.head = append(s.head, a.child)
		s.w = append(s.w, weights[i])
		s.inc[a.parent] = append(s.inc[a.parent], len(s.tail)-1)
		s.inc[a.child] = append(s.inc[a.child], len(s.tail)-1)
	}
	s.tree = make([]bool, len(s.tail))
	s.parent = make([]int, n)
	s.low = make([]int, n)
	s.lim = make([]int, n)
	s.cut = make([]int, len(s.tail))
	s.feasibleTree()
	s.initTree()
	for range maxIter {
		e := s.leaving()
		if e < 0 {
			break
		}
		f := s.entering(e)
		if f < 0 {
			break
		}
		s.tree[e], s.tree[f] = false, true
		s.initTree()
		s.updateRanks()
	}
	lo := 0
	for v := range n {
		if v == 0 || s.rank[v] < lo {
			lo = s.rank[v]
		}
	}
	for v := range n {
		s.rank[v] -= lo
	}
}

func (s *simplex) slack(a int) int { return s.rank[s.head[a]] - s.rank[s.tail[a]] - 1 }

func (s *simplex) other(a, v int) int {
	if s.tail[a] == v {
		return s.head[a]
	}
	return s.tail[a]
}

// feasibleTree grows, from each not yet covered node in index order, a tree
// of tight arcs (slack 0), shifting the tree's ranks to make the incident
// arc of least slack tight when it cannot grow further.
func (s *simplex) feasibleTree() {
	in := make([]bool, s.n)
	var members, stack []int
	for start := range s.n {
		if in[start] {
			continue
		}
		in[start] = true
		members = append(members[:0], start)
		for {
			// Add every node reachable by tight arcs.
			stack = append(stack[:0], members...)
			for len(stack) > 0 {
				v := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, a := range s.inc[v] {
					u := s.other(a, v)
					if !in[u] && s.slack(a) == 0 {
						in[u] = true
						s.tree[a] = true
						members = append(members, u)
						stack = append(stack, u)
					}
				}
			}
			best, bestSlack := -1, 0
			for _, v := range members {
				for _, a := range s.inc[v] {
					if in[s.other(a, v)] {
						continue
					}
					if sl := s.slack(a); best < 0 || sl < bestSlack {
						best, bestSlack = a, sl
					}
				}
			}
			if best < 0 {
				break
			}
			delta := bestSlack
			if !in[s.tail[best]] {
				delta = -delta // the tree holds the head: move it left
			}
			for _, v := range members {
				s.rank[v] += delta
			}
		}
	}
}

// initTree roots every tree at its smallest node and computes the postorder
// numbers (low, lim) and cut values.
func (s *simplex) initTree() {
	for v := range s.n {
		s.parent[v] = -2 // unvisited
	}
	s.order = s.order[:0]
	s.roots = s.roots[:0]
	type frame struct{ v, k int }
	var stack []frame
	num := 0
	for r := range s.n {
		if s.parent[r] != -2 {
			continue
		}
		s.roots = append(s.roots, r)
		s.parent[r] = -1
		stack = append(stack[:0], frame{r, 0})
		s.low[r] = num + 1
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.k < len(s.inc[f.v]) {
				a := s.inc[f.v][f.k]
				f.k++
				if !s.tree[a] || a == s.parent[f.v] {
					continue
				}
				u := s.other(a, f.v)
				s.parent[u] = a
				s.low[u] = num + 1
				stack = append(stack, frame{u, 0})
				continue
			}
			num++
			s.lim[f.v] = num
			s.order = append(s.order, f.v)
			stack = stack[:len(stack)-1]
		}
	}
	for _, v := range s.order {
		if a := s.parent[v]; a >= 0 {
			s.cut[a] = s.cutValue(v, a)
		}
	}
}

// cutValue is the cut value of tree arc a joining v to its tree parent: the
// weight of arcs from the tail side to the head side of the cut minus the
// weight of arcs the other way, from the cut values of v's tree children.
func (s *simplex) cutValue(v, a int) int {
	p := s.other(a, v)
	childIsTail := s.tail[a] == v
	c := s.w[a]
	for _, e := range s.inc[v] {
		if e == a {
			continue
		}
		u := s.other(e, v)
		if u == p {
			continue
		}
		pointsToHead := (s.tail[e] == v) == childIsTail
		if pointsToHead {
			c += s.w[e]
		} else {
			c -= s.w[e]
		}
		if s.tree[e] {
			if pointsToHead {
				c -= s.cut[e]
			} else {
				c += s.cut[e]
			}
		}
	}
	return c
}

// leaving returns a tree arc with a negative cut value, searching on from
// where the last search stopped, or -1 if the layering is optimal.
func (s *simplex) leaving() int {
	m := len(s.tail)
	for k := range m {
		a := (s.next + k) % m
		if s.tree[a] && s.cut[a] < 0 {
			s.next = (a + 1) % m
			return a
		}
	}
	return -1
}

func (s *simplex) descendant(v, root int) bool {
	return s.low[root] <= s.lim[v] && s.lim[v] <= s.lim[root]
}

// entering returns the non-tree arc of least slack that reconnects the two
// halves of the tree without e, running from the head half to the tail half.
func (s *simplex) entering(e int) int {
	v, w := s.tail[e], s.head[e]
	sub, flip := v, false // sub is the lower end, whose subtree is cut off
	if s.lim[v] > s.lim[w] {
		sub, flip = w, true
	}
	best, bestSlack := -1, 0
	for f := range s.tail {
		if s.tree[f] {
			continue
		}
		if flip != s.descendant(s.tail[f], sub) || flip == s.descendant(s.head[f], sub) {
			continue
		}
		if sl := s.slack(f); best < 0 || sl < bestSlack {
			best, bestSlack = f, sl
		}
	}
	return best
}

// updateRanks recomputes ranks from each root down its tight tree.
func (s *simplex) updateRanks() {
	for i := len(s.order) - 1; i >= 0; i-- { // reverse postorder: parents first
		v := s.order[i]
		a := s.parent[v]
		if a < 0 {
			continue
		}
		if s.head[a] == v {
			s.rank[v] = s.rank[s.tail[a]] + 1
		} else {
			s.rank[v] = s.rank[s.head[a]] - 1
		}
	}
}
