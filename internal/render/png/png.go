// Package png draws a diagram.Scene as a PNG image with the same embedded
// fonts the scene was measured with.
package png

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	stdpng "image/png"
	"io"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/fonts"
	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

// Defaults for zero Options fields.
const (
	DefaultScale     = 2
	DefaultMaxPixels = 64_000_000
)

// Options control the PNG output. Zero fields take the defaults.
type Options struct {
	// Scale is the number of image pixels per diagram pixel (default 2).
	Scale float64
	// MaxPixels bounds width*height of the image (default 64e6); a larger
	// image is drawn at a lower scale and Warn is called.
	MaxPixels int
	// Rounded rounds the bends of edges, as the SVG option does.
	Rounded bool
	// Warn receives warnings such as a lowered scale; nil drops them.
	Warn func(string)
}

// ErrNilScene is returned by Render for a nil scene.
var ErrNilScene = errors.New("png: nil scene")

// Render draws sc and writes it to w as PNG.
func Render(w io.Writer, sc *diagram.Scene, opts Options) error {
	if sc == nil {
		return ErrNilScene
	}
	if !(sc.Width > 0 && sc.Height > 0) || math.IsInf(sc.Width, 0) || math.IsInf(sc.Height, 0) {
		return fmt.Errorf("png: invalid scene size %vx%v", sc.Width, sc.Height)
	}
	k := opts.Scale
	if !(k > 0) || math.IsInf(k, 0) {
		k = DefaultScale
	}
	maxPx := opts.MaxPixels
	if maxPx <= 0 {
		maxPx = DefaultMaxPixels
	}
	if px := sc.Width * k * sc.Height * k; px > float64(maxPx) {
		nk := math.Sqrt(float64(maxPx) / (sc.Width * sc.Height))
		if opts.Warn != nil {
			opts.Warn(fmt.Sprintf("png: %.0fx%.0f px at scale %g exceeds %d pixels; drawing at scale %.2f",
				sc.Width*k, sc.Height*k, k, maxPx, nk))
		}
		k = nk
	}
	wpx, hpx := int(math.Ceil(sc.Width*k)), int(math.Ceil(sc.Height*k))
	if wpx < 1 || hpx < 1 {
		return fmt.Errorf("png: image too small at scale %g", k)
	}
	img := image.NewRGBA(image.Rect(0, 0, wpx, hpx))
	r := &renderer{
		c:     newCanvas(img),
		sc:    sc,
		k:     k,
		faces: map[faceKey]font.Face{},
		opts:  opts,
	}
	if err := r.draw(); err != nil {
		return err
	}
	if err := stdpng.Encode(w, img); err != nil {
		return fmt.Errorf("png: encode: %w", err)
	}
	return nil
}

type faceKey struct {
	f    fonts.Face
	size float64
}

type renderer struct {
	c     *canvas
	sc    *diagram.Scene
	k     float64
	faces map[faceKey]font.Face
	opts  Options
}

func (r *renderer) draw() error {
	sc := r.sc
	draw.Draw(r.c.img, r.c.img.Rect, image.NewUniform(sc.Theme.Background), image.Point{}, draw.Src)
	for i := range sc.Edges {
		r.edge(&sc.Edges[i])
	}
	for i := range sc.Edges {
		if err := r.label(&sc.Edges[i]); err != nil {
			return err
		}
	}
	for i := range sc.Boxes {
		if err := r.box(&sc.Boxes[i]); err != nil {
			return err
		}
	}
	if sc.Title != nil {
		if err := r.text(*sc.Title); err != nil {
			return err
		}
	}
	return nil
}

// newPath returns the canvas path, emptied.
func (r *renderer) newPath() *path {
	r.c.path.reset()
	return &r.c.path
}

// stroke draws p in colour c, width and dash in diagram pixels.
func (r *renderer) stroke(p *path, c theme.Color, width float64, dash []float64) {
	var sd []float64
	if len(dash) > 0 {
		sd = make([]float64, len(dash))
		for i, v := range dash {
			sd[i] = v * r.k
		}
	}
	r.c.stroke(p, width*r.k, sd, c)
}

func (r *renderer) edge(e *diagram.Edge) {
	k := r.k
	radius := 0.0
	if r.opts.Rounded {
		radius = r.sc.Theme.EdgeRadius
	}
	p := r.newPath()
	for _, s := range diagram.Path(e.Points, radius) {
		switch s.Kind {
		case diagram.SegMove:
			p.moveTo(s.P.X*k, s.P.Y*k)
		case diagram.SegLine:
			p.lineTo(s.P.X*k, s.P.Y*k)
		case diagram.SegQuad:
			p.quadTo(s.C.X*k, s.C.Y*k, s.P.X*k, s.P.Y*k)
		}
	}
	r.stroke(p, e.Color, e.Width, e.Dash)

	for _, l := range e.Marks.Lines {
		r.stroke(r.poly(l, false), e.Color, e.Width, nil)
	}
	for _, d := range e.Marks.Dots {
		p := r.newPath()
		p.circle(d.C.X*k, d.C.Y*k, d.R*k)
		r.c.fill(p, r.sc.Theme.Background)
		r.stroke(p, e.Color, e.Width, nil)
	}
	for _, f := range e.Marks.Fills {
		r.c.fill(r.poly(f, true), e.Color)
	}
}

func (r *renderer) poly(pts []layout.Point, closed bool) *path {
	p := r.newPath()
	for _, q := range pts {
		p.lineTo(q.X*r.k, q.Y*r.k)
	}
	if closed {
		p.close()
	}
	return p
}

func (r *renderer) label(e *diagram.Edge) error {
	if e.Label == nil {
		return nil
	}
	h, k := e.Label.Halo, r.k
	halo := r.sc.Theme.LabelHalo
	halo.A = 230
	p := r.newPath()
	p.roundedRect(h.X*k, h.Y*k, h.W*k, h.H*k, 2*k)
	r.c.fill(p, halo)
	return r.text(e.Label.Text)
}

func (r *renderer) box(b *diagram.Box) error {
	k, th := r.k, r.sc.Theme
	x, y, w, h := b.X*k, b.Y*k, b.W*k, b.H*k
	rad := th.Radius * k
	p := r.newPath()
	p.roundedRect(x, y, w, h, rad)
	r.c.fill(p, b.Fill)
	if b.HeaderFill != b.Fill {
		hh := b.HeaderH * k
		if !b.HasBody() {
			hh = h
		}
		p := r.newPath()
		p.roundedRect(x, y, w, hh, rad)
		r.c.fill(p, b.HeaderFill)
		if b.HasBody() {
			// Square off the bottom corners of the header.
			p := r.newPath()
			p.rect(x, y+hh-rad, w, rad)
			r.c.fill(p, b.HeaderFill)
		}
	}
	if b.HasBody() {
		hy := (b.Y + b.HeaderH) * k
		p := r.newPath()
		p.moveTo(x, hy)
		p.lineTo(x+w, hy)
		r.stroke(p, th.HeaderRule, th.BorderWidth, nil)
	}
	texts := []diagram.Text{b.Header}
	if b.Tag != nil {
		texts = append(texts, *b.Tag)
	}
	if b.RefNote != nil {
		texts = append(texts, *b.RefNote)
	}
	for i := range b.Rows {
		row := &b.Rows[i]
		texts = append(texts, row.Markers...)
		texts = append(texts, row.NameText)
		if row.TypeText != nil {
			texts = append(texts, *row.TypeText)
		}
		if row.RefText != nil {
			texts = append(texts, *row.RefText)
		}
	}
	if b.More != nil {
		texts = append(texts, *b.More)
	}
	if b.IndexRule > 0 {
		iy := b.IndexRule * k
		p := r.newPath()
		p.moveTo((b.X+th.PadX/2)*k, iy)
		p.lineTo((b.X+b.W-th.PadX/2)*k, iy)
		r.stroke(p, th.RowRule, 1, nil)
	}
	for i := range b.Indexes {
		texts = append(texts, b.Indexes[i].NameText, b.Indexes[i].DefText)
	}
	for _, t := range texts {
		if err := r.text(t); err != nil {
			return err
		}
	}
	p = r.newPath()
	p.roundedRect(x, y, w, h, rad)
	r.stroke(p, b.Border, th.BorderWidth, b.Dash)
	return nil
}

func (r *renderer) face(f fonts.Face, size float64) (font.Face, error) {
	key := faceKey{f, size}
	if face, ok := r.faces[key]; ok {
		return face, nil
	}
	face, err := fonts.NewFace(f, size)
	if err != nil {
		return nil, fmt.Errorf("png: %w", err)
	}
	r.faces[key] = face
	return face, nil
}

func (r *renderer) text(t diagram.Text) error {
	if t.S == "" {
		return nil
	}
	st := r.sc.Style(t.Role)
	face, err := r.face(st.Font, st.Size*r.k)
	if err != nil {
		return err
	}
	x := t.X * r.k
	switch t.Anchor {
	case diagram.AnchorMiddle:
		x -= float64(font.MeasureString(face, t.S)) / 64 / 2
	case diagram.AnchorEnd:
		x -= float64(font.MeasureString(face, t.S)) / 64
	}
	d := font.Drawer{
		Dst:  r.c.img,
		Src:  image.NewUniform(st.Color),
		Face: face,
		// Truncated to 26.6 as gg did.
		Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(t.Y * r.k * 64)},
	}
	d.DrawString(t.S)
	return nil
}
