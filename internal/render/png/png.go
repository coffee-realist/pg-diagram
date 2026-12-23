// Package png draws a diagram.Scene as a PNG image with the same embedded
// fonts the scene was measured with.
package png

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"

	"pgdiagram/internal/diagram"
	"pgdiagram/internal/fonts"
	"pgdiagram/internal/layout"
	"pgdiagram/internal/theme"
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
	r := &renderer{
		dc:    gg.NewContext(wpx, hpx),
		sc:    sc,
		k:     k,
		faces: map[faceKey]font.Face{},
		opts:  opts,
	}
	if err := r.draw(); err != nil {
		return err
	}
	if err := r.dc.EncodePNG(w); err != nil {
		return fmt.Errorf("png: encode: %w", err)
	}
	return nil
}

type faceKey struct {
	f    fonts.Face
	size float64
}

type renderer struct {
	dc    *gg.Context
	sc    *diagram.Scene
	k     float64
	faces map[faceKey]font.Face
	opts  Options
}

func (r *renderer) draw() error {
	sc, dc := r.sc, r.dc
	dc.SetColor(sc.Theme.Background)
	dc.Clear()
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

func (r *renderer) setStroke(c theme.Color, width float64, d []float64) {
	r.dc.SetColor(c)
	r.dc.SetLineWidth(width * r.k)
	if len(d) == 0 {
		r.dc.SetDash()
		return
	}
	sd := make([]float64, len(d))
	for i, v := range d {
		sd[i] = v * r.k
	}
	r.dc.SetDash(sd...)
}

func (r *renderer) edge(e *diagram.Edge) {
	dc, k := r.dc, r.k
	radius := 0.0
	if r.opts.Rounded {
		radius = r.sc.Theme.EdgeRadius
	}
	for _, s := range diagram.Path(e.Points, radius) {
		switch s.Kind {
		case diagram.SegMove:
			dc.MoveTo(s.P.X*k, s.P.Y*k)
		case diagram.SegLine:
			dc.LineTo(s.P.X*k, s.P.Y*k)
		case diagram.SegQuad:
			dc.QuadraticTo(s.C.X*k, s.C.Y*k, s.P.X*k, s.P.Y*k)
		}
	}
	r.setStroke(e.Color, e.Width, e.Dash)
	dc.SetLineJoinRound()
	dc.Stroke()

	r.setStroke(e.Color, e.Width, nil)
	for _, l := range e.Marks.Lines {
		r.poly(l, false)
		dc.Stroke()
	}
	for _, d := range e.Marks.Dots {
		dc.DrawCircle(d.C.X*k, d.C.Y*k, d.R*k)
		dc.SetColor(r.sc.Theme.Background)
		dc.FillPreserve()
		dc.SetColor(e.Color)
		dc.Stroke()
	}
	for _, f := range e.Marks.Fills {
		r.poly(f, true)
		dc.SetColor(e.Color)
		dc.Fill()
	}
}

func (r *renderer) poly(pts []layout.Point, closed bool) {
	for i, p := range pts {
		if i == 0 {
			r.dc.MoveTo(p.X*r.k, p.Y*r.k)
		} else {
			r.dc.LineTo(p.X*r.k, p.Y*r.k)
		}
	}
	if closed {
		r.dc.ClosePath()
	}
}

func (r *renderer) label(e *diagram.Edge) error {
	if e.Label == nil {
		return nil
	}
	h, k := e.Label.Halo, r.k
	halo := r.sc.Theme.LabelHalo
	halo.A = 230
	r.dc.DrawRoundedRectangle(h.X*k, h.Y*k, h.W*k, h.H*k, 2*k)
	r.dc.SetColor(halo)
	r.dc.Fill()
	return r.text(e.Label.Text)
}

func (r *renderer) box(b *diagram.Box) error {
	dc, k, th := r.dc, r.k, r.sc.Theme
	x, y, w, h := b.X*k, b.Y*k, b.W*k, b.H*k
	rad := th.Radius * k
	dc.DrawRoundedRectangle(x, y, w, h, rad)
	dc.SetColor(b.Fill)
	dc.Fill()
	if b.HeaderFill != b.Fill {
		hh := b.HeaderH * k
		if !b.HasBody() {
			hh = h
		}
		dc.DrawRoundedRectangle(x, y, w, hh, rad)
		dc.SetColor(b.HeaderFill)
		dc.Fill()
		if b.HasBody() {
			// Square off the bottom corners of the header.
			dc.DrawRectangle(x, y+hh-rad, w, rad)
			dc.Fill()
		}
	}
	if b.HasBody() {
		r.setStroke(th.HeaderRule, th.BorderWidth, nil)
		hy := (b.Y + b.HeaderH) * k
		dc.DrawLine(x, hy, x+w, hy)
		dc.Stroke()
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
		r.setStroke(th.RowRule, 1, nil)
		iy := b.IndexRule * k
		dc.DrawLine((b.X+th.PadX/2)*k, iy, (b.X+b.W-th.PadX/2)*k, iy)
		dc.Stroke()
	}
	for i := range b.Indexes {
		texts = append(texts, b.Indexes[i].NameText, b.Indexes[i].DefText)
	}
	for _, t := range texts {
		if err := r.text(t); err != nil {
			return err
		}
	}
	dc.DrawRoundedRectangle(x, y, w, h, rad)
	r.setStroke(b.Border, th.BorderWidth, b.Dash)
	dc.Stroke()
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
	r.dc.SetFontFace(face)
	r.dc.SetColor(st.Color)
	x := t.X * r.k
	switch t.Anchor {
	case diagram.AnchorMiddle:
		x -= float64(font.MeasureString(face, t.S)) / 64 / 2
	case diagram.AnchorEnd:
		x -= float64(font.MeasureString(face, t.S)) / 64
	}
	r.dc.DrawString(t.S, x, t.Y*r.k)
	return nil
}
