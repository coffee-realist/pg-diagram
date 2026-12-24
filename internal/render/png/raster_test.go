package png

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"reflect"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/vector"
)

func TestDashed(t *testing.T) {
	t.Parallel()
	line := func(pts ...float64) []pt {
		var p []pt
		for i := 0; i < len(pts); i += 2 {
			p = append(p, pt{pts[i], pts[i+1]})
		}
		return p
	}
	tests := []struct {
		name    string
		subs    [][]pt
		pattern []float64
		want    [][]pt
	}{
		{"on and off", [][]pt{line(0, 0, 10, 0)}, []float64{3, 2},
			[][]pt{line(0, 0, 3, 0), line(5, 0, 8, 0)}},
		{"one value is on and off", [][]pt{line(0, 0, 10, 0)}, []float64{2},
			[][]pt{line(0, 0, 2, 0), line(4, 0, 6, 0), line(8, 0, 10, 0)}},
		{"dash around a bend", [][]pt{line(0, 0, 2, 0, 2, 4)}, []float64{3, 1},
			[][]pt{line(0, 0, 2, 0, 2, 1), line(2, 2, 2, 4)}},
		{"pattern restarts per subpath", [][]pt{line(0, 0, 4, 0), line(0, 5, 4, 5)}, []float64{3, 3},
			[][]pt{line(0, 0, 3, 0), line(0, 5, 3, 5)}},
		{"zero pattern draws solid", [][]pt{line(0, 0, 4, 0)}, []float64{0, 0},
			[][]pt{line(0, 0, 4, 0)}},
		{"single point", [][]pt{line(1, 1)}, []float64{3, 3}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := dashed(nil, tt.subs, tt.pattern); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dashed = %v, want %v", got, tt.want)
			}
		})
	}
}

// strokeAlpha strokes pts black on a white w×h canvas and returns the
// coverage of each pixel, 0 to 1.
func strokeAlpha(w, h int, width float64, dash []float64, pts ...pt) func(x, y int) float64 {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	c := newCanvas(img)
	p := &path{}
	for _, q := range pts {
		p.lineTo(q.x, q.y)
	}
	c.stroke(p, width, dash, color.Black)
	return func(x, y int) float64 { return 1 - float64(img.RGBAAt(x, y).R)/255 }
}

func TestStroke(t *testing.T) {
	t.Parallel()
	type probe struct {
		x, y     int
		min, max float64
	}
	tests := []struct {
		name   string
		width  float64
		dash   []float64
		pts    []pt
		probes []probe
	}{
		{"line", 2, nil, []pt{{2, 6}, {18, 6}}, []probe{
			{10, 5, 1, 1}, {10, 6, 1, 1}, // y from 5 to 7
			{10, 4, 0, 0}, {10, 7, 0, 0},
			{1, 5, 0.2, 0.8}, {1, 6, 0.2, 0.8}, // round caps reach x = 1 and 19
			{0, 6, 0, 0}, {18, 6, 0.2, 0.8}, {19, 6, 0, 0},
		}},
		{"inner join has no hole", 4, nil, []pt{{2, 2}, {15, 2}, {15, 15}}, []probe{
			{14, 3, 1, 1}, {13, 3, 1, 1}, {14, 2, 1, 1},
			{16, 1, 0.8, 1}, // round outer join
			{12, 5, 0, 0},
		}},
		{"inner join turning the other way", 4, nil, []pt{{15, 15}, {15, 2}, {2, 2}}, []probe{
			{14, 3, 1, 1}, {13, 3, 1, 1}, {16, 1, 0.8, 1}, {12, 5, 0, 0},
		}},
		{"dashes with round caps", 2, []float64{6, 6}, []pt{{2, 6}, {30, 6}}, []probe{
			{5, 6, 1, 1}, {11, 6, 0, 0}, {17, 6, 1, 1}, {23, 6, 0, 0},
			{8, 6, 0.2, 0.8}, // the cap of the first dash, which ends at x = 8
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			alpha := strokeAlpha(32, 20, tt.width, tt.dash, tt.pts...)
			for _, p := range tt.probes {
				if a := alpha(p.x, p.y); a < p.min-0.01 || a > p.max+0.01 {
					t.Errorf("coverage at (%d,%d) = %.2f, want %.2f..%.2f", p.x, p.y, a, p.min, p.max)
				}
			}
		})
	}
}

// TestFillBands checks that filling band by band, in groups of columns,
// covers what one pass of the rasteriser over the whole image covers.
func TestFillBands(t *testing.T) {
	t.Parallel()
	shapes := map[string]func(c *canvas) []seg{
		"rounded rect border": func(c *canvas) []seg {
			p := &path{}
			p.roundedRect(10.3, 7.6, 150.2, 90.5, 4)
			c.outline(p, 1.6, nil)
			return c.segs
		},
		"dashed bent edge": func(c *canvas) []seg {
			p := &path{}
			p.moveTo(3, 3)
			p.lineTo(120.5, 3)
			p.quadTo(130.5, 3, 130.5, 13)
			p.lineTo(130.5, 110.25)
			p.lineTo(-20, 110.25)
			c.outline(p, 2.2, []float64{5, 4})
			return c.segs
		},
		"self-crossing star filled": func(c *canvas) []seg {
			p := &path{}
			for i := range 5 {
				a := float64(i*2) * 2 * math.Pi / 5
				p.lineTo(90+80*math.Sin(a), 64-60*math.Cos(a))
			}
			c.segs = c.segs[:0]
			c.addPoly(p.subs[0])
			return c.segs
		},
	}
	for name, shape := range shapes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const w, h = 180, 125
			banded := image.NewRGBA(image.Rect(0, 0, w, h))
			c := newCanvas(banded)
			segs := shape(c)
			c.segs = segs
			c.fillSegs(color.Black)

			whole := image.NewRGBA(banded.Rect)
			var z vector.Rasterizer
			z.Reset(w, h)
			for _, s := range segs {
				z.MoveTo(float32(s.a.x), float32(s.a.y))
				z.LineTo(float32(s.b.x), float32(s.b.y))
			}
			z.DrawOver(whole, whole.Rect, color.Black)

			worst := 0
			for i := range banded.Pix {
				d := int(banded.Pix[i]) - int(whole.Pix[i])
				worst = max(worst, d, -d)
			}
			if worst > 2 {
				t.Errorf("banded fill differs from a single pass by up to %d", worst)
			}
		})
	}
}
