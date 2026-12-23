package layout

import (
	"math"
	"slices"
	"testing"
)

func TestFeedbackArcSet(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		n        int
		arcs     []arc
		reversed int
	}{
		{"dag", 3, []arc{{1, 0}, {2, 1}, {2, 0}}, 0},
		{"two-cycle", 2, []arc{{0, 1}, {1, 0}}, 1},
		{"three-cycle", 3, []arc{{0, 1}, {1, 2}, {2, 0}}, 1},
		{"two cycles sharing a node", 5, []arc{{0, 1}, {1, 0}, {0, 2}, {2, 3}, {3, 0}, {4, 0}}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rev := feedbackArcSet(tt.n, tt.arcs)
			count := 0
			dag := slices.Clone(tt.arcs)
			for i, r := range rev {
				if r {
					count++
					dag[i] = arc{dag[i].parent, dag[i].child}
				}
			}
			if count != tt.reversed {
				t.Errorf("reversed %d arcs, want %d", count, tt.reversed)
			}
			if hasCycle(tt.n, dag) {
				t.Errorf("arcs after reversal still have a cycle: %v", dag)
			}
		})
	}
}

func hasCycle(n int, arcs []arc) bool {
	state := make([]int, n) // 0 new, 1 on stack, 2 done
	var visit func(int) bool
	visit = func(v int) bool {
		state[v] = 1
		for _, a := range arcs {
			if a.child != v {
				continue
			}
			if state[a.parent] == 1 || state[a.parent] == 0 && visit(a.parent) {
				return true
			}
		}
		state[v] = 2
		return false
	}
	for v := range n {
		if state[v] == 0 && visit(v) {
			return true
		}
	}
	return false
}

func TestAssignLayers(t *testing.T) {
	t.Parallel()
	o := DefaultOptions()
	t.Run("children right of parents, lookup pulled next to its user", func(t *testing.T) {
		t.Parallel()
		// 0 ← 1 ← 2 ← 3, and lookup 4 referenced only by 3.
		arcs := []arc{{1, 0}, {2, 1}, {3, 2}, {3, 4}}
		h := []float64{100, 100, 100, 100, 100}
		w := []float64{200, 200, 200, 200, 200}
		l := assignLayers(5, arcs, nil, h, w, 1, o)
		want := []int{0, 1, 2, 3, 2}
		if !slices.Equal(l, want) {
			t.Fatalf("layers = %v, want %v", l, want)
		}
	})
	t.Run("hub children are spread over several layers", func(t *testing.T) {
		t.Parallel()
		n := 41
		var arcs []arc
		h := make([]float64, n)
		w := make([]float64, n)
		for i := range n {
			h[i], w[i] = 150, 200
			if i > 0 {
				arcs = append(arcs, arc{i, 0})
			}
		}
		l := assignLayers(n, arcs, nil, h, w, 1, o)
		perLayer := map[int]int{}
		for v, x := range l {
			if v > 0 && x <= l[0] {
				t.Fatalf("child %d in layer %d, hub in %d", v, x, l[0])
			}
			perLayer[x]++
		}
		if len(perLayer) < 3 || perLayer[1] > 20 {
			t.Fatalf("layers %v: the hub's children were not balanced", perLayer)
		}
	})
}

func TestIsotonic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		d, w, gaps []float64
		want       []float64
	}{
		{"feasible wishes are kept", []float64{0, 50, 100}, []float64{1, 1, 1}, []float64{10, 10}, []float64{0, 50, 100}},
		{"heavy node stays, light ones move", []float64{0, 5}, []float64{10, 1}, []float64{20}, []float64{0, 20}},
		{"heavy node below pushes up", []float64{0, 5}, []float64{1, 10}, []float64{20}, []float64{-15, 5}},
		{"crossed wishes pool", []float64{100, 0, 50}, []float64{1, 1, 5}, []float64{10, 10}, []float64{-10, 0, 50}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := isotonic(tt.d, tt.w, tt.gaps, nil)
			for i := range got {
				if math.Abs(got[i]-tt.want[i]) > 1e-9 {
					t.Fatalf("isotonic = %v, want %v", got, tt.want)
				}
				if i > 0 && got[i] < got[i-1]+tt.gaps[i-1]-1e-9 {
					t.Fatalf("gap %d violated: %v", i, got)
				}
			}
		})
	}
}

func TestInversions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a    []float64
		want int
	}{
		{nil, 0},
		{[]float64{1, 2, 3}, 0},
		{[]float64{3, 2, 1}, 3},
		{[]float64{2, 2, 1}, 2},
		{[]float64{1, 3, 2, 3, 0}, 5},
	}
	for _, tt := range tests {
		a := slices.Clone(tt.a)
		if got := inversions(a, make([]float64, len(a))); got != tt.want {
			t.Errorf("inversions(%v) = %d, want %d", tt.a, got, tt.want)
		}
	}
}

func netOf(pins ...cpin) cnet {
	n := cnet{pins: pins}
	n.finish()
	return n
}

func lp(y float64) cpin { return cpin{y: y, v: int(y)} }
func rp(y float64) cpin { return cpin{y: y, right: true, v: int(y) + 1000} }

func TestAssignTracks(t *testing.T) {
	t.Parallel()
	t.Run("straight nets take no track", func(t *testing.T) {
		t.Parallel()
		nets := []cnet{netOf(lp(10), rp(10)), netOf(lp(50), rp(50))}
		if n := assignTracks(nets, 10); n != 0 {
			t.Fatalf("tracks = %d, want 0", n)
		}
	})
	t.Run("disjoint spans share a track", func(t *testing.T) {
		t.Parallel()
		nets := []cnet{netOf(lp(0), rp(40)), netOf(lp(100), rp(140))}
		if n := assignTracks(nets, 10); n != 1 {
			t.Fatalf("tracks = %d, want 1", n)
		}
	})
	t.Run("staircase avoids crossings", func(t *testing.T) {
		t.Parallel()
		// Both go down: a from 0 to 100, b from 50 to 150. With a's trunk
		// right of b's, nothing crosses.
		nets := []cnet{netOf(lp(0), rp(100)), netOf(lp(50), rp(150))}
		if n := assignTracks(nets, 10); n != 2 {
			t.Fatalf("tracks = %d, want 2", n)
		}
		if nets[0].track <= nets[1].track {
			t.Fatalf("tracks a=%d b=%d; want a right of b", nets[0].track, nets[1].track)
		}
	})
	t.Run("level opposite pins never overlap", func(t *testing.T) {
		t.Parallel()
		// a's right pin is level with b's left pin: a must be right of b.
		nets := []cnet{netOf(lp(0), rp(100)), netOf(lp(100), rp(200))}
		assignTracks(nets, 10)
		if nets[0].track <= nets[1].track {
			t.Fatalf("tracks a=%d b=%d; want a right of b", nets[0].track, nets[1].track)
		}
		if c := pinConflicts(nets, 10); len(c) != 0 {
			t.Fatalf("conflicts left: %v", c)
		}
	})
	t.Run("close spans get different tracks", func(t *testing.T) {
		t.Parallel()
		nets := []cnet{netOf(lp(0), rp(40)), netOf(lp(45), rp(90))}
		if n := assignTracks(nets, 10); n != 2 {
			t.Fatalf("tracks = %d, want 2 (trunks would be 5 apart)", n)
		}
	})
}

func TestCountCrossings(t *testing.T) {
	t.Parallel()
	// Edge 0 horizontal, edge 1 vertical through it, edge 2 vertical
	// touching its end (no proper crossing), edge 3 merged with edge 1.
	segs := []rseg{
		{x0: 0, y0: 50, x1: 100, y1: 50, edge: 0},
		{x0: 40, y0: 0, x1: 40, y1: 100, edge: 1},
		{x0: 100, y0: 0, x1: 100, y1: 100, edge: 2},
		{x0: 40, y0: 20, x1: 40, y1: 80, edge: 3},
	}
	if got := countCrossings(segs, []int{0, 1, 2, 1}); got != 1 {
		t.Fatalf("crossings = %d, want 1", got)
	}
	if got := countCrossings(segs, []int{0, 1, 2, 3}); got != 2 {
		t.Fatalf("crossings without merging = %d, want 2", got)
	}
}

func TestSimplify(t *testing.T) {
	t.Parallel()
	got := simplify([]Point{{0, 0}, {5, 0}, {10, 0}, {10, 0}, {10, 5}, {10, 10}, {20, 10}})
	want := []Point{{0, 0}, {10, 0}, {10, 10}, {20, 10}}
	if !slices.Equal(got, want) {
		t.Fatalf("simplify = %v, want %v", got, want)
	}
}
