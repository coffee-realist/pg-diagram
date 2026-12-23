package layout

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// span is the weighted total span of the arcs under layer.
func span(arcs []arc, weights, layer []int) int {
	t := 0
	for i, a := range arcs {
		t += weights[i] * (layer[a.child] - layer[a.parent])
	}
	return t
}

func TestRunSimplex(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		n       int
		arcs    []arc
		weights []int
		want    []int
	}{
		{
			name: "lookup pulled next to its only user",
			n:    5,
			// 0 ← 1 ← 2 ← 3, and lookup 4 referenced only by 3.
			arcs:    []arc{{1, 0}, {2, 1}, {3, 2}, {3, 4}},
			weights: []int{1, 1, 1, 1},
			want:    []int{0, 1, 2, 3, 2},
		},
		{
			name: "heavy arc kept short, light one stretched",
			n:    4,
			// 3 refers to 0 (light) and to 2 (heavy); 2 ← 1 ← 0.
			arcs:    []arc{{1, 0}, {2, 1}, {3, 2}, {3, 0}},
			weights: []int{1, 1, 10, 1},
			want:    []int{0, 1, 2, 3},
		},
		{
			name: "parent of two children moves next to them",
			n:    5,
			// 0 ← 1 ← 2 ← 3, and 4, referencing nothing, is referenced by
			// 2 and 3: the longest path leaves it in layer 0.
			arcs:    []arc{{1, 0}, {2, 1}, {3, 2}, {2, 4}, {3, 4}},
			weights: []int{1, 1, 1, 1, 1},
			want:    []int{0, 1, 2, 3, 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newLayering(tt.n, tt.arcs, tt.weights)
			l.longestPath()
			runSimplex(tt.n, tt.arcs, l.weights, l.layer, 1000)
			if span(tt.arcs, l.weights, l.layer) != span(tt.arcs, l.weights, tt.want) {
				t.Fatalf("layers = %v (span %d), want span %d of %v", l.layer,
					span(tt.arcs, l.weights, l.layer), span(tt.arcs, l.weights, tt.want), tt.want)
			}
		})
	}
}

// TestRunSimplexRandom checks on random DAGs that the result is feasible,
// starts at layer 0 and never spans more than the longest-path layering.
func TestRunSimplexRandom(t *testing.T) {
	t.Parallel()
	for seed := range uint64(30) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(seed, 3))
			n := 5 + rng.IntN(60)
			var arcs []arc
			var weights []int
			for c := 1; c < n; c++ {
				for range 1 + rng.IntN(3) {
					arcs = append(arcs, arc{child: c, parent: rng.IntN(c)})
					weights = append(weights, 1+rng.IntN(60))
				}
			}
			l := newLayering(n, arcs, weights)
			l.longestPath()
			start := span(arcs, l.weights, l.layer)
			runSimplex(n, arcs, l.weights, l.layer, 50*n+100)
			for _, a := range arcs {
				if l.layer[a.child] <= l.layer[a.parent] {
					t.Fatalf("arc %v: child layer %d, parent layer %d", a, l.layer[a.child], l.layer[a.parent])
				}
			}
			if slices.Min(l.layer) != 0 {
				t.Fatalf("lowest layer %d, want 0", slices.Min(l.layer))
			}
			if got := span(arcs, l.weights, l.layer); got > start {
				t.Fatalf("span %d, longest path had %d", got, start)
			}
		})
	}
}
