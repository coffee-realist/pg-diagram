package diagram_test

import (
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/layout"
)

func TestPath(t *testing.T) {
	t.Parallel()
	pts := []layout.Point{{X: 0, Y: 0}, {X: 20, Y: 0}, {X: 20, Y: 4}, {X: 40, Y: 4}}
	square := diagram.Path(pts, 0)
	if len(square) != 4 || square[0].Kind != diagram.SegMove {
		t.Fatalf("square path = %+v", square)
	}
	round := diagram.Path(pts, 5)
	var quads int
	for _, s := range round {
		if s.Kind == diagram.SegQuad {
			quads++
			// The short middle segment (4px) limits the radius to 2.
			if d := s.P.X - s.C.X + s.P.Y - s.C.Y; d > 2.01 || d < -2.01 {
				t.Errorf("corner radius %v exceeds half the segment", d)
			}
		}
	}
	if quads != 2 {
		t.Errorf("rounded path has %d corners, want 2", quads)
	}
	if last := round[len(round)-1]; last.P != pts[3] {
		t.Errorf("path ends at %v, want %v", last.P, pts[3])
	}
	if diagram.Path(nil, 5) != nil {
		t.Error("empty polyline gives a path")
	}
}

func TestEndGlyph(t *testing.T) {
	t.Parallel()
	p := layout.Point{X: 100, Y: 50}
	for _, e := range []diagram.End{diagram.EndMany, diagram.EndOne, diagram.EndZeroOrOne, diagram.EndArrow} {
		for _, dir := range []float64{1, -1} {
			g := diagram.EndGlyph(e, p, dir)
			check := func(q layout.Point) {
				if d := (q.X - p.X) * dir; d < -0.01 || d > e.Reach()+0.01 {
					t.Errorf("end %v dir %v: point %v outside the reach %v", e, dir, q, e.Reach())
				}
			}
			for _, l := range g.Lines {
				for _, q := range l {
					check(q)
				}
			}
			for _, f := range g.Fills {
				for _, q := range f {
					check(q)
				}
			}
			for _, d := range g.Dots {
				check(layout.Point{X: d.C.X + dir*d.R, Y: d.C.Y})
			}
		}
	}
	if g := diagram.EndGlyph(diagram.EndNone, p, 1); len(g.Lines)+len(g.Dots)+len(g.Fills) != 0 {
		t.Errorf("EndNone has geometry %+v", g)
	}
}
