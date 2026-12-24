package png

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"slices"

	"golang.org/x/image/vector"
)

// pt is a point in image pixels.
type pt struct{ x, y float64 }

func (p pt) add(q pt) pt             { return pt{p.x + q.x, p.y + q.y} }
func (p pt) sub(q pt) pt             { return pt{p.x - q.x, p.y - q.y} }
func (p pt) mul(k float64) pt        { return pt{p.x * k, p.y * k} }
func (p pt) dot(q pt) float64        { return p.x*q.x + p.y*q.y }
func (p pt) cross(q pt) float64      { return p.x*q.y - p.y*q.x }
func (p pt) dist(q pt) float64       { return math.Hypot(q.x-p.x, q.y-p.y) }
func (p pt) lerp(q pt, t float64) pt { return pt{p.x + (q.x-p.x)*t, p.y + (q.y-p.y)*t} }

// path is a list of polylines in image pixels; curves are flattened as they
// are added. A closed subpath ends with its first point.
type path struct {
	subs [][]pt
}

func (p *path) reset() { p.subs = p.subs[:0] }

func (p *path) moveTo(x, y float64) {
	if n := len(p.subs); n < cap(p.subs) {
		p.subs = p.subs[:n+1]
		p.subs[n] = append(p.subs[n][:0], pt{x, y})
		return
	}
	p.subs = append(p.subs, []pt{{x, y}})
}

func (p *path) lineTo(x, y float64) {
	if len(p.subs) == 0 {
		p.moveTo(x, y)
		return
	}
	s := &p.subs[len(p.subs)-1]
	*s = append(*s, pt{x, y})
}

// quadTo adds a quadratic Bézier curve as about one line per pixel of its
// control polygon, at least three, as gg flattened it.
func (p *path) quadTo(cx, cy, x, y float64) {
	if len(p.subs) == 0 {
		p.moveTo(cx, cy)
	}
	s := &p.subs[len(p.subs)-1]
	p0, p1, p2 := (*s)[len(*s)-1], pt{cx, cy}, pt{x, y}
	n := max(int(p0.dist(p1)+p1.dist(p2)+0.5), 4) - 1
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		*s = append(*s, pt{u*u*p0.x + 2*u*t*p1.x + t*t*p2.x, u*u*p0.y + 2*u*t*p1.y + t*t*p2.y})
	}
}

// close ends the current subpath at its first point.
func (p *path) close() {
	if len(p.subs) == 0 {
		return
	}
	s := &p.subs[len(p.subs)-1]
	*s = append(*s, (*s)[0])
}

// arc adds a circular arc from angle a1 to a2 as 16 quadratic curves,
// joined to the current point by a line if there is one, as gg drew arcs.
func (p *path) arc(cx, cy, r, a1, a2 float64, join bool) {
	const n = 16
	at := func(a float64) (float64, float64) { return cx + r*math.Cos(a), cy + r*math.Sin(a) }
	for i := range n {
		b1 := a1 + (a2-a1)*float64(i)/n
		b2 := a1 + (a2-a1)*float64(i+1)/n
		x0, y0 := at(b1)
		x1, y1 := at((b1 + b2) / 2)
		x2, y2 := at(b2)
		if i == 0 {
			if join {
				p.lineTo(x0, y0)
			} else {
				p.moveTo(x0, y0)
			}
		}
		p.quadTo(2*x1-x0/2-x2/2, 2*y1-y0/2-y2/2, x2, y2)
	}
}

func (p *path) rect(x, y, w, h float64) {
	p.moveTo(x, y)
	p.lineTo(x+w, y)
	p.lineTo(x+w, y+h)
	p.lineTo(x, y+h)
	p.close()
}

func (p *path) roundedRect(x, y, w, h, r float64) {
	x1, x2, y1, y2 := x+r, x+w-r, y+r, y+h-r
	p.moveTo(x1, y)
	p.lineTo(x2, y)
	p.arc(x2, y1, r, 1.5*math.Pi, 2*math.Pi, true)
	p.lineTo(x+w, y2)
	p.arc(x2, y2, r, 0, 0.5*math.Pi, true)
	p.lineTo(x1, y+h)
	p.arc(x1, y2, r, 0.5*math.Pi, math.Pi, true)
	p.lineTo(x, y1)
	p.arc(x1, y1, r, math.Pi, 1.5*math.Pi, true)
	p.close()
}

func (p *path) circle(cx, cy, r float64) {
	p.arc(cx, cy, r, 0, 2*math.Pi, false)
	p.close()
}

// dashed splits every subpath of p into dashes of the on and off lengths
// in pattern (one value means equal on and off), restarting the pattern on
// each subpath, as gg did.
func dashed(dst [][]pt, subs [][]pt, pattern []float64) [][]pt {
	if len(pattern) == 1 {
		pattern = []float64{pattern[0], pattern[0]}
	}
	total := 0.0
	for _, d := range pattern {
		total += d
	}
	if !(total > 0) {
		return append(dst, subs...)
	}
	for _, s := range subs {
		if len(s) < 2 {
			continue
		}
		i, done := 0, 0.0 // dash index, length of it already used
		prev := s[0]
		cur := []pt{prev}
		for j := 1; j < len(s); {
			d, left := prev.dist(s[j]), pattern[i]-done
			if d <= left {
				cur = append(cur, s[j])
				prev, done = s[j], done+d
				j++
				continue
			}
			q := prev.lerp(s[j], left/d)
			if i%2 == 0 {
				dst = append(dst, append(cur, q))
			}
			cur = []pt{q}
			prev, done, i = q, 0, (i+1)%len(pattern)
		}
		if i%2 == 0 && len(cur) > 1 {
			dst = append(dst, cur)
		}
	}
	return dst
}

// minStep is the distance (|dx|+|dy|) below which a polyline point is
// dropped before stroking, as gg did: it spoils the joins.
const minStep = 8.0 / 64

// stroker builds outlines of polylines stroked with round caps and joins.
type stroker struct {
	hw   float64 // half the line width
	step float64 // angle between points of a round cap or join
	out  []pt
}

func newStroker(width float64) stroker {
	const tol = 0.05 // the most an arc point may fall short of the circle, in pixels
	hw := width / 2
	step := math.Pi
	if hw > tol {
		step = 2 * math.Acos(1-tol/hw)
	}
	return stroker{hw: hw, step: step}
}

// outline returns the closed outline of the polyline pts: the left side
// forwards, the end cap, the right side backwards and the start cap. Inner
// joins connect the offset lines directly; the overlap they leave fills
// under the non-zero rule, as freetype's stroker had it.
func (s *stroker) outline(pts []pt) []pt {
	s.out = s.out[:0]
	if len(pts) < 2 {
		return s.out
	}
	normal := func(a, b pt) pt {
		d := b.sub(a).mul(1 / a.dist(b))
		return pt{-d.y, d.x}.mul(s.hw)
	}
	n := len(pts) - 1
	// Left side.
	n0 := normal(pts[0], pts[1])
	s.out = append(s.out, pts[0].add(n0))
	for i := 1; i < n; i++ {
		n1 := normal(pts[i], pts[i+1])
		s.out = append(s.out, pts[i].add(n0))
		if pts[i+1].sub(pts[i]).dot(n0) < 0 { // turning right: the left side is outer
			s.arc(pts[i], n0, n1, 0)
		} else {
			s.out = append(s.out, pts[i].add(n1))
		}
		n0 = n1
	}
	s.out = append(s.out, pts[n].add(n0))
	s.arc(pts[n], n0, n0.mul(-1), 1)
	// Right side, backwards.
	for i := n - 1; i > 0; i-- {
		n1 := normal(pts[i], pts[i+1]).mul(-1)
		m1 := normal(pts[i-1], pts[i]).mul(-1)
		s.out = append(s.out, pts[i].add(n1))
		if pts[i-1].sub(pts[i]).dot(n1) < 0 {
			s.arc(pts[i], n1, m1, 0)
		} else {
			s.out = append(s.out, pts[i].add(m1))
		}
	}
	n0 = normal(pts[0], pts[1]).mul(-1)
	s.out = append(s.out, pts[0].add(n0))
	s.arc(pts[0], n0, n0.mul(-1), 1)
	return s.out
}

// arc appends the points of the arc around c from c+a to c+b, excluding
// c+a. half is 1 for a half circle (a cap), which turns the same way as the
// joins, and 0 for the shorter arc.
func (s *stroker) arc(c, a, b pt, half int) {
	t0 := math.Atan2(a.y, a.x)
	sweep := math.Atan2(a.cross(b), a.dot(b))
	if half == 1 {
		sweep = -math.Pi
	}
	k := int(math.Ceil(math.Abs(sweep) / s.step))
	for i := 1; i < k; i++ {
		t := t0 + sweep*float64(i)/float64(k)
		s.out = append(s.out, c.add(pt{math.Cos(t), math.Sin(t)}.mul(s.hw)))
	}
	s.out = append(s.out, c.add(b))
}

// dropClose removes points closer than minStep to the point kept before.
func dropClose(dst, pts []pt) []pt {
	for i, p := range pts {
		if i > 0 {
			q := dst[len(dst)-1]
			if math.Abs(p.x-q.x)+math.Abs(p.y-q.y) <= minStep {
				continue
			}
		}
		dst = append(dst, p)
	}
	return dst
}

// seg is a line of an outline in image pixels.
type seg struct{ a, b pt }

// bandH is the height of the bands a fill is rasterised in: an outline
// covers a small part of its bounding box (a long bent edge), and the cost
// of a band is its area.
const bandH = 16

// canvas draws filled outlines onto an RGBA image.
type canvas struct {
	img   *image.RGBA
	rast  vector.Rasterizer
	segs  []seg
	bands [][]int32 // indexes of segs crossing each band of rows
	cover []float64 // per row of a band: crossings left of a column
	path  path
	polys [][]pt
	poly  []pt
}

func newCanvas(img *image.RGBA) *canvas {
	return &canvas{img: img, bands: make([][]int32, (img.Rect.Dy()+bandH-1)/bandH)}
}

// fill fills the subpaths of p, each closed by a line back to its start,
// with colour col under the non-zero winding rule.
func (c *canvas) fill(p *path, col color.Color) {
	c.segs = c.segs[:0]
	for _, s := range p.subs {
		c.addPoly(s)
	}
	c.fillSegs(col)
}

// stroke draws the subpaths of p as lines of the given width with round
// caps and joins, dashed when dash is not empty.
func (c *canvas) stroke(p *path, width float64, dash []float64, col color.Color) {
	if !(width > 0) {
		return
	}
	c.outline(p, width, dash)
	c.fillSegs(col)
}

// outline sets c.segs to the outline of the stroke of p.
func (c *canvas) outline(p *path, width float64, dash []float64) {
	subs := p.subs
	if len(dash) > 0 {
		c.polys = dashed(c.polys[:0], subs, dash)
		subs = c.polys
	}
	st := newStroker(width)
	c.segs = c.segs[:0]
	for _, s := range subs {
		c.poly = dropClose(c.poly[:0], s)
		c.addPoly(st.outline(c.poly))
	}
}

// addPoly adds the closed polygon pts to the outline being built.
func (c *canvas) addPoly(pts []pt) {
	if len(pts) < 2 {
		return
	}
	prev := pts[len(pts)-1]
	for _, q := range pts {
		c.segs = append(c.segs, seg{prev, q})
		prev = q
	}
}

// fillSegs fills the closed outline in c.segs band by band.
func (c *canvas) fillSegs(col color.Color) {
	h := c.img.Rect.Dy()
	var touched []int
	for i, s := range c.segs {
		y0, y1 := min(s.a.y, s.b.y), max(s.a.y, s.b.y)
		if y1 < 0 || y0 >= float64(h) || y0 == y1 {
			continue
		}
		b0 := int(max(y0, 0)) / bandH
		b1 := min(int(y1), h-1) / bandH
		for b := b0; b <= b1; b++ {
			if len(c.bands[b]) == 0 {
				touched = append(touched, b)
			}
			c.bands[b] = append(c.bands[b], int32(i))
		}
	}
	src := image.NewUniform(col)
	for _, b := range touched {
		c.fillBand(b, src)
		c.bands[b] = c.bands[b][:0]
	}
}

// fillBand rasterises the segments crossing band b. It splits them into
// groups of columns with no coverage between them (the left and right
// sides of a box border, say): there every row's crossings so far add up
// to zero, so each group can be drawn on its own.
func (c *canvas) fillBand(b int, src image.Image) {
	idx := c.bands[b]
	segs := c.segs
	slices.SortFunc(idx, func(i, j int32) int {
		return cmp.Compare(min(segs[i].a.x, segs[i].b.x), min(segs[j].a.x, segs[j].b.x))
	})
	y0, y1 := b*bandH, min((b+1)*bandH, c.img.Rect.Dy())
	cover := c.cover[:0]
	for range y1 - y0 {
		cover = append(cover, 0)
	}
	c.cover = cover
	start, maxX := 0, math.Inf(-1)
	for k, i := range idx {
		s := segs[i]
		maxX = max(maxX, s.a.x, s.b.x)
		addCover(cover, s, y0)
		if k+1 < len(idx) {
			next := segs[idx[k+1]]
			if min(next.a.x, next.b.x) <= maxX+2 || !zero(cover) {
				continue
			}
		}
		c.fillGroup(idx[start:k+1], y0, y1, src)
		start, maxX = k+1, math.Inf(-1)
	}
}

// addCover adds to cover[j] the signed height of s within row y0+j.
func addCover(cover []float64, s seg, y0 int) {
	dir, top, bot := 1.0, s.a.y, s.b.y
	if top > bot {
		dir, top, bot = -1, bot, top
	}
	j0 := max(int(math.Floor(top))-y0, 0)
	j1 := min(int(math.Ceil(bot))-y0, len(cover))
	for j := j0; j < j1; j++ {
		row := float64(y0 + j)
		cover[j] += dir * (min(row+1, bot) - max(row, top))
	}
}

func zero(cover []float64) bool {
	for _, v := range cover {
		if math.Abs(v) > 1e-6 {
			return false
		}
	}
	return true
}

// fillGroup rasterises the segments idx over the rows y0 to y1 and the
// columns they span.
func (c *canvas) fillGroup(idx []int32, y0, y1 int, src image.Image) {
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, i := range idx {
		s := c.segs[i]
		minX, maxX = min(minX, s.a.x, s.b.x), max(maxX, s.a.x, s.b.x)
		minY, maxY = min(minY, s.a.y, s.b.y), max(maxY, s.a.y, s.b.y)
	}
	r := image.Rect(int(math.Floor(minX)), max(int(math.Floor(minY)), y0),
		int(math.Ceil(maxX))+1, min(int(math.Ceil(maxY)), y1))
	r = r.Intersect(c.img.Rect)
	if r.Empty() {
		return
	}
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	c.rast.Reset(r.Dx(), r.Dy())
	for _, i := range idx {
		s := c.segs[i]
		c.rast.MoveTo(float32(s.a.x-ox), float32(s.a.y-oy))
		c.rast.LineTo(float32(s.b.x-ox), float32(s.b.y-oy))
	}
	c.rast.Draw(c.img, r, src, image.Point{})
}
