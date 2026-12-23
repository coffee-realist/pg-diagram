package layout

import (
	"math/rand/v2"
	"testing"
)

func TestSkylineNoOverlap(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(7, 7))
	for round := range 200 {
		n := 1 + rng.IntN(30)
		blocks := make([]*block, n)
		order := make([]int, n)
		widest := 0.0
		for i := range blocks {
			blocks[i] = &block{w: 20 + rng.Float64()*800, h: 20 + rng.Float64()*900, first: i}
			widest = max(widest, blocks[i].w)
			order[i] = i
		}
		limit := widest * (1 + rng.Float64()*3)
		const gap = 64
		out := make([]Point, n)
		w, h := skyline(blocks, order, limit, gap, out)
		for i, a := range blocks {
			pa := out[i]
			if pa.X < -eps || pa.Y < -eps || pa.X+a.w > w+eps || pa.Y+a.h > h+eps {
				t.Fatalf("round %d: block %d at %v outside %vx%v", round, i, pa, w, h)
			}
			for j := i + 1; j < n; j++ {
				b, pb := blocks[j], out[j]
				if pa.X < pb.X+b.w+gap-eps && pb.X < pa.X+a.w+gap-eps &&
					pa.Y < pb.Y+b.h+gap-eps && pb.Y < pa.Y+a.h+gap-eps {
					t.Fatalf("round %d: blocks %d %v and %d %v closer than the gap", round, i, pa, j, pb)
				}
			}
		}
	}
}
