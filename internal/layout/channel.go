package layout

import (
	"math"
	"slices"
)

// eps absorbs floating point noise in coordinate comparisons.
const eps = 1e-6

// collinearPenalty is the cost of an order of two nets that would make
// their horizontal segments overlap at (nearly) the same Y: it is never
// worth a few crossings.
const collinearPenalty = 1000

// cpin is an endpoint of a net on one side of a channel.
type cpin struct {
	y     float64
	right bool // on the right side of the channel
	v     int  // lnode
	port  int
}

func (p cpin) same(q cpin) bool { return p.v == q.v && p.port == q.port && p.right == q.right }

// cnet is a net of a channel: a set of pins joined by one vertical trunk at
// its track, or a straight horizontal line when all pins share one Y.
type cnet struct {
	pins       []cpin
	segs       []int
	ymin, ymax float64
	straight   bool
	track      int
}

// finish computes the span and straightness of n from its pins.
func (n *cnet) finish() {
	n.ymin, n.ymax = math.Inf(1), math.Inf(-1)
	left, right := false, false
	for _, p := range n.pins {
		n.ymin = min(n.ymin, p.y)
		n.ymax = max(n.ymax, p.y)
		if p.right {
			right = true
		} else {
			left = true
		}
	}
	n.straight = left && right && n.ymax-n.ymin < eps
}

func (n *cnet) addPin(p cpin) {
	for _, q := range n.pins {
		if q.same(p) {
			return
		}
	}
	n.pins = append(n.pins, p)
}

func (n *cnet) inside(y float64) bool { return y > n.ymin+eps && y < n.ymax-eps }

// near reports whether the trunks of a and b at one track would be closer
// than spacing.
func near(a, b *cnet, spacing float64) bool {
	return a.ymin < b.ymax+spacing-eps && b.ymin < a.ymax+spacing-eps
}

// pairCost returns the crossings caused by putting a's trunk left of b's
// (ab) and right of it (ba). With a left of b, a horizontal from a right pin
// of a crosses b's trunk if its Y is inside b's span, and a horizontal from
// a left pin of b crosses a's trunk likewise. Opposite pins closer than
// spacing would overlap in one order and cost collinearPenalty there.
func pairCost(a, b *cnet, spacing float64) (ab, ba int) {
	for _, p := range a.pins {
		if b.inside(p.y) {
			if p.right {
				ab++
			} else {
				ba++
			}
		}
	}
	for _, p := range b.pins {
		if a.inside(p.y) {
			if p.right {
				ba++
			} else {
				ab++
			}
		}
	}
	for _, p := range a.pins {
		for _, q := range b.pins {
			if p.right == q.right || math.Abs(p.y-q.y) >= spacing-eps {
				continue
			}
			if p.right {
				ab += collinearPenalty
			} else {
				ba += collinearPenalty
			}
		}
	}
	return ab, ba
}

// assignTracks orders the trunks of the non-straight nets of one channel
// left to right and gives each a track index; nets whose trunks would come
// closer than spacing never share a track. For every such pair the cheaper
// order is a constraint; constraints are added most decisive first and
// skipped when they contradict earlier ones, which keeps the order acyclic.
// Each net then takes the track right after its rightmost constrained
// predecessor. It returns the number of tracks.
func assignTracks(nets []cnet, spacing float64) int {
	var idx []int
	for i := range nets {
		if !nets[i].straight {
			idx = append(idx, i)
		}
	}
	m := len(idx)
	if m == 0 {
		return 0
	}
	type pair struct{ a, b, ab, ba int }
	var pairs []pair
	for i := range m {
		for j := i + 1; j < m; j++ {
			a, b := &nets[idx[i]], &nets[idx[j]]
			if !near(a, b, spacing) {
				continue
			}
			ab, ba := pairCost(a, b, spacing)
			pairs = append(pairs, pair{i, j, ab, ba})
		}
	}
	slices.SortStableFunc(pairs, func(p, q pair) int {
		return abs(q.ab-q.ba) - abs(p.ab-p.ba)
	})
	words := (m + 63) / 64
	reach := make([]uint64, m*words) // reach[x] has bit y: x is left of y
	row := func(x int) []uint64 { return reach[x*words : (x+1)*words] }
	has := func(x, y int) bool { return row(x)[y/64]&(1<<(y%64)) != 0 }
	for _, p := range pairs {
		a, b := p.a, p.b
		if p.ba < p.ab || (p.ba == p.ab && tieRight(&nets[idx[a]], &nets[idx[b]])) {
			a, b = b, a
		}
		if has(b, a) || has(a, b) {
			continue
		}
		rb := row(b)
		for x := range m {
			if x != a && !has(x, a) {
				continue
			}
			rx := row(x)
			for w := range rx {
				rx[w] |= rb[w]
			}
			rx[b/64] |= 1 << (b % 64)
		}
	}
	anc := make([]int, m)
	for x := range m {
		for y := range m {
			if has(x, y) {
				anc[y]++
			}
		}
	}
	order := make([]int, m)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return anc[x] - anc[y] })
	tracks := 0
	for k, x := range order {
		t := 0
		for _, y := range order[:k] {
			if has(y, x) && near(&nets[idx[x]], &nets[idx[y]], spacing) {
				t = max(t, nets[idx[y]].track+1)
			}
		}
		nets[idx[x]].track = t
		tracks = max(tracks, t+1)
	}
	return tracks
}

// tieRight breaks a tie between two orders of equal cost: the net with the
// lower top goes right, so staircases of nets nest instead of crossing
// their stubs.
func tieRight(a, b *cnet) bool {
	if a.ymin != b.ymin {
		return a.ymin < b.ymin
	}
	return false
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
