package fonts

import (
	"fmt"
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// maxSize bounds the size of a face, so that 26.6 values stay in range.
const maxSize = 1 << 16

// NewFace returns a rasterising face of f at size px for drawing (PNG).
// Faces are not safe for concurrent use: create them per renderer.
func NewFace(f Face, size float64) (font.Face, error) {
	if !(size > 0 && size <= maxSize) {
		return nil, fmt.Errorf("fonts: invalid size %v", size)
	}
	p := get(f)
	return &face{
		f: p.font,
		// The size in 26.6 and the rounding of the values below are those of
		// freetype's face, so text is placed where it was placed before.
		scale: fixed.Int26_6(0.5 + size*64),
		px:    size / p.upem,
		masks: map[maskKey]glyphMask{},
	}, nil
}

// face draws glyphs of a font at one size without hinting, positioned on a
// grid of a quarter pixel across and a whole pixel down, like freetype's.
type face struct {
	f     *ttf
	scale fixed.Int26_6 // pixels per em
	px    float64       // pixels per font unit
	rast  vector.Rasterizer
	pts   []glyphPoint
	masks map[maskKey]glyphMask
}

// maskKey is a glyph at one of the four sub-pixel x offsets.
type maskKey struct {
	g  uint16
	fx fixed.Int26_6
}

// glyphMask is the coverage of a glyph; min is its top left corner relative
// to the whole-pixel origin.
type glyphMask struct {
	mask *image.Alpha
	min  image.Point
}

// Close implements font.Face.
func (a *face) Close() error { return nil }

// scaled converts font units to 26.6 pixels, rounding half away from zero.
func (a *face) scaled(v int) fixed.Int26_6 {
	x, upem := int64(v)*int64(a.scale), int64(a.f.upem)
	if x >= 0 {
		x += upem / 2
	} else {
		x -= upem / 2
	}
	return fixed.Int26_6(x / upem) //nolint:gosec // maxSize keeps it in range
}

// Metrics implements font.Face. Only Height, Ascent and Descent are set.
func (a *face) Metrics() font.Metrics {
	k := float64(a.scale) / float64(a.f.upem)
	return font.Metrics{
		Height:  a.scale,
		Ascent:  fixed.Int26_6(math.Ceil(k * float64(a.f.ascent))),
		Descent: fixed.Int26_6(math.Ceil(k * float64(-a.f.descent))),
	}
}

// Kern implements font.Face.
func (a *face) Kern(r0, r1 rune) fixed.Int26_6 {
	return a.scaled(a.f.kerning(a.f.index(r0), a.f.index(r1)))
}

// GlyphAdvance implements font.Face.
func (a *face) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return a.scaled(a.f.advance(a.f.index(r))), true
}

// GlyphBounds implements font.Face: the control box of the glyph, y down.
func (a *face) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	g := a.f.index(r)
	adv := a.scaled(a.f.advance(g))
	pts, err := a.f.outline(a.pts[:0], g)
	a.pts = pts
	if err != nil {
		return fixed.Rectangle26_6{}, 0, false
	}
	minX, minY, maxX, maxY := a.box(pts)
	fix := func(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * 64)) }
	return fixed.Rectangle26_6{
		Min: fixed.Point26_6{X: fix(minX), Y: fix(minY)},
		Max: fixed.Point26_6{X: fix(maxX), Y: fix(maxY)},
	}, adv, true
}

// box returns the control box of pts in pixels, y down.
func (a *face) box(pts []glyphPoint) (minX, minY, maxX, maxY float64) {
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

// Glyph implements font.Face.
func (a *face) Glyph(dot fixed.Point26_6, r rune) (dr image.Rectangle, mask image.Image, maskp image.Point, advance fixed.Int26_6, ok bool) {
	// Quantise x to a quarter and y to a whole pixel.
	dotX := (dot.X + 8) &^ 15
	dotY := (dot.Y + 32) &^ 63
	g := a.f.index(r)
	key := maskKey{g, dotX & 0x3f}
	m, cached := a.masks[key]
	if !cached {
		var err error
		if m, err = a.rasterize(key); err != nil {
			return image.Rectangle{}, nil, image.Point{}, 0, false
		}
		a.masks[key] = m
	}
	origin := image.Point{X: int(dotX >> 6), Y: int(dotY >> 6)}
	dr = m.mask.Rect.Add(origin.Add(m.min))
	return dr, m.mask, image.Point{}, a.scaled(a.f.advance(g)), true
}

// rasterize draws the glyph of key with its origin at (fx/64, 0) of a mask
// that starts at whole pixels.
func (a *face) rasterize(key maskKey) (glyphMask, error) {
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
	a.rast.DrawOp = draw.Src
	a.rast.Draw(m.mask, m.mask.Rect, image.Opaque, image.Point{})
	return m, nil
}

// contour adds one closed TrueType contour: quadratic splines whose
// consecutive off-curve points imply an on-curve point midway.
func (a *face) contour(c []glyphPoint, pt func(glyphPoint) (float32, float32)) {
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
