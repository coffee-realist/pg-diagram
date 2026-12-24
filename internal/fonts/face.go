package fonts

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/coffee-realist/pg-diagram/internal/vector"
)

// maxSize bounds the size of a face, so that 26.6 values stay in range.
const maxSize = 1 << 16

// fixed is a 26.6 fixed-point number of pixels, as in freetype and
// golang.org/x/image/math/fixed: text is placed on this grid.
type fixed int32

// point is a position in 26.6 pixels, y down.
type point struct{ x, y fixed }

// NewDrawer returns a drawer of f at size px (PNG). Drawers are not safe for
// concurrent use: create them per renderer.
func NewDrawer(f Face, size float64) (*Drawer, error) {
	if !(size > 0 && size <= maxSize) {
		return nil, fmt.Errorf("fonts: invalid size %v", size)
	}
	p := get(f)
	return &Drawer{
		f: p.font,
		// The size in 26.6 and the rounding of the values below are those of
		// freetype's face, so text is placed where it was placed before.
		scale: fixed(0.5 + size*64),
		px:    size / p.upem,
		masks: map[maskKey]glyphMask{},
	}, nil
}

// Drawer draws glyphs of a font at one size without hinting, positioned on a
// grid of a quarter pixel across and a whole pixel down, like freetype's.
type Drawer struct {
	f     *ttf
	scale fixed   // pixels per em
	px    float64 // pixels per font unit
	rast  vector.Rasterizer
	pts   []glyphPoint
	masks map[maskKey]glyphMask
}

// maskKey is a glyph at one of the four sub-pixel x offsets.
type maskKey struct {
	g  uint16
	fx fixed
}

// glyphMask is the coverage of a glyph; min is its top left corner relative
// to the whole-pixel origin.
type glyphMask struct {
	mask *image.Alpha
	min  image.Point
}

// Measure returns the advance of s in pixels: the sum of glyph advances and
// kerning, each rounded to 26.6.
func (a *Drawer) Measure(s string) float64 {
	var adv fixed
	prev := rune(-1)
	for _, r := range s {
		if prev >= 0 {
			adv += a.kern(prev, r)
		}
		adv += a.advance(r)
		prev = r
	}
	return float64(adv) / 64
}

// Draw draws s in colour c over dst with its baseline origin at (x, y)
// pixels, truncated to 26.6.
func (a *Drawer) Draw(dst draw.Image, c color.Color, x, y float64, s string) {
	src := image.NewUniform(c)
	dot := point{fixed(x * 64), fixed(y * 64)}
	prev := rune(-1)
	for _, r := range s {
		if prev >= 0 {
			dot.x += a.kern(prev, r)
		}
		dr, mask, adv, ok := a.glyph(dot, r)
		if !ok {
			continue // a broken outline is skipped, as font.Drawer did
		}
		if !dr.Empty() {
			draw.DrawMask(dst, dr, src, image.Point{}, mask, image.Point{}, draw.Over)
		}
		dot.x += adv
		prev = r
	}
}

// scaled converts font units to 26.6 pixels, rounding half away from zero.
func (a *Drawer) scaled(v int) fixed {
	x, upem := int64(v)*int64(a.scale), int64(a.f.upem)
	if x >= 0 {
		x += upem / 2
	} else {
		x -= upem / 2
	}
	return fixed(x / upem) //nolint:gosec // maxSize keeps it in range
}

// kern returns the kerning between r0 and r1.
func (a *Drawer) kern(r0, r1 rune) fixed {
	return a.scaled(a.f.kerning(a.f.index(r0), a.f.index(r1)))
}

// advance returns the advance width of r.
func (a *Drawer) advance(r rune) fixed {
	return a.scaled(a.f.advance(a.f.index(r)))
}

// box returns the control box of pts in pixels, y down.
func (a *Drawer) box(pts []glyphPoint) (minX, minY, maxX, maxY float64) {
	if len(pts) == 0 {
		return 0, 0, 0, 0
	}
	minX, maxX = pts[0].x, pts[0].x
	minY, maxY = pts[0].y, pts[0].y
	for _, q := range pts[1:] {
		minX, maxX = min(minX, q.x), max(maxX, q.x)
		minY, maxY = min(minY, q.y), max(maxY, q.y)
	}
	return minX * a.px, -maxY * a.px, maxX * a.px, -minY * a.px
}

// glyph returns the mask of r drawn at dot, the rectangle of the image it
// covers (the mask's origin is at its top left corner) and the advance.
func (a *Drawer) glyph(dot point, r rune) (dr image.Rectangle, mask *image.Alpha, advance fixed, ok bool) {
	// Quantise x to a quarter and y to a whole pixel.
	dotX := (dot.x + 8) &^ 15
	dotY := (dot.y + 32) &^ 63
	g := a.f.index(r)
	key := maskKey{g, dotX & 0x3f}
	m, cached := a.masks[key]
	if !cached {
		var err error
		if m, err = a.rasterize(key); err != nil {
			return image.Rectangle{}, nil, 0, false
		}
		a.masks[key] = m
	}
	origin := image.Point{X: int(dotX >> 6), Y: int(dotY >> 6)}
	dr = m.mask.Rect.Add(origin.Add(m.min))
	return dr, m.mask, a.scaled(a.f.advance(g)), true
}

// rasterize draws the glyph of key with its origin at (fx/64, 0) of a mask
// that starts at whole pixels.
func (a *Drawer) rasterize(key maskKey) (glyphMask, error) {
	pts, err := a.f.outline(a.pts[:0], key.g)
	a.pts = pts
	if err != nil {
		return glyphMask{}, err
	}
	fx := float64(key.fx) / 64
	minX, minY, maxX, maxY := a.box(pts)
	x0, y0 := int(math.Floor(fx+minX)), int(math.Floor(minY))
	x1, y1 := int(math.Ceil(fx+maxX)), int(math.Ceil(maxY))
	m := glyphMask{mask: image.NewAlpha(image.Rect(0, 0, x1-x0, y1-y0)), min: image.Point{X: x0, Y: y0}}
	if x1 <= x0 || y1 <= y0 {
		return m, nil
	}
	ox, oy := fx-float64(x0), -float64(y0)
	pt := func(q glyphPoint) (float32, float32) {
		return float32(ox + q.x*a.px), float32(oy - q.y*a.px)
	}
	a.rast.Reset(x1-x0, y1-y0)
	for start := 0; start < len(pts); {
		end := start
		for end < len(pts)-1 && !pts[end].end {
			end++
		}
		a.contour(pts[start:end+1], pt)
		start = end + 1
	}
	a.rast.DrawAlpha(m.mask)
	return m, nil
}

// contour adds one closed TrueType contour: quadratic splines whose
// consecutive off-curve points imply an on-curve point midway.
func (a *Drawer) contour(c []glyphPoint, pt func(glyphPoint) (float32, float32)) {
	if len(c) == 0 {
		return
	}
	mid := func(p, q glyphPoint) glyphPoint {
		return glyphPoint{x: (p.x + q.x) / 2, y: (p.y + q.y) / 2, on: true}
	}
	// Start on the curve: the first on-curve point, else between the first
	// two off-curve points.
	first := 0
	for first < len(c) && !c[first].on {
		first++
	}
	var start glyphPoint
	if first == len(c) {
		start, first = mid(c[0], c[1%len(c)]), 1%len(c)
	} else {
		start = c[first]
		first++
	}
	a.rast.MoveTo(pt(start))
	var ctrl glyphPoint
	hasCtrl := false
	for i := range len(c) {
		q := c[(first+i)%len(c)]
		switch {
		case q.on && hasCtrl:
			cx, cy := pt(ctrl)
			x, y := pt(q)
			a.rast.QuadTo(cx, cy, x, y)
			hasCtrl = false
		case q.on:
			a.rast.LineTo(pt(q))
		case hasCtrl:
			m := mid(ctrl, q)
			cx, cy := pt(ctrl)
			x, y := pt(m)
			a.rast.QuadTo(cx, cy, x, y)
			ctrl = q
		default:
			ctrl, hasCtrl = q, true
		}
	}
	if hasCtrl {
		cx, cy := pt(ctrl)
		x, y := pt(start)
		a.rast.QuadTo(cx, cy, x, y)
	}
	a.rast.ClosePath()
}
