// Package fonts embeds the Go fonts (BSD licence) and measures text set in
// them. Diagrams measure with these metrics and renderers draw or embed the
// same fonts, so measured widths match what ends up on screen.
package fonts

import (
	_ "embed" // for the font files
	"fmt"
	"sync"
)

// The Go fonts, byte for byte those of golang.org/x/image/font/gofont
// v0.49.0 (goregular, gobold and gomono); gofont/LICENSE is their licence.
var (
	//go:embed gofont/Go-Regular.ttf
	goRegular []byte
	//go:embed gofont/Go-Bold.ttf
	goBold []byte
	//go:embed gofont/Go-Mono.ttf
	goMono []byte
)

// Face is one of the embedded fonts. The zero value is not a font.
type Face int

// The embedded faces.
const (
	Regular Face = iota + 1
	Bold
	Mono
)

// Faces lists every embedded face.
func Faces() []Face { return []Face{Regular, Bold, Mono} }

// String returns the font name, e.g. "Go Regular".
func (f Face) String() string {
	switch f {
	case Regular:
		return "Go Regular"
	case Bold:
		return "Go Bold"
	case Mono:
		return "Go Mono"
	default:
		return fmt.Sprintf("fonts.Face(%d)", int(f))
	}
}

// Family returns the CSS font-family name an SVG @font-face declares for
// the face.
func (f Face) Family() string {
	switch f {
	case Bold:
		return "pgd-bold"
	case Mono:
		return "pgd-mono"
	default:
		return "pgd-regular"
	}
}

// Fallback returns the CSS font-family list used when the fonts are not
// embedded, starting with the embedded family itself.
func (f Face) Fallback() string {
	switch f {
	case Mono:
		return `pgd-mono, "Go Mono", "DejaVu Sans Mono", Menlo, Consolas, monospace`
	case Bold:
		return `pgd-bold, "Go", "Helvetica Neue", Arial, sans-serif`
	default:
		return `pgd-regular, "Go", "Helvetica Neue", Arial, sans-serif`
	}
}

// IsBold reports whether the face has a bold weight, for CSS font-weight
// in the fallback case.
func (f Face) IsBold() bool { return f == Bold }

// TTF returns the TrueType bytes of the face. The slice is shared: do not
// modify it.
func TTF(f Face) []byte {
	switch f {
	case Bold:
		return goBold
	case Mono:
		return goMono
	default:
		return goRegular
	}
}

// Metrics are vertical metrics of a face at some size, in pixels.
type Metrics struct {
	Ascent    float64
	Descent   float64
	CapHeight float64
	XHeight   float64
}

// parsed holds per-face data; metrics and caches are at size 1 (ems).
type parsed struct {
	font    *ttf
	upem    float64
	metrics Metrics

	mu      sync.Mutex
	advance map[rune]float64
	glyph   map[rune]uint16
	kern    map[[2]uint16]float64
}

var (
	loadOnce sync.Once
	loaded   map[Face]*parsed
	errLoad  error
)

func load() (map[Face]*parsed, error) {
	loadOnce.Do(func() {
		m := make(map[Face]*parsed, 3)
		for _, f := range Faces() {
			p, err := parse(TTF(f))
			if err != nil {
				errLoad = fmt.Errorf("fonts: parse %s: %w", f, err)
				return
			}
			m[f] = p
		}
		loaded = m
	})
	return loaded, errLoad
}

func parse(data []byte) (*parsed, error) {
	fnt, err := parseTTF(data)
	if err != nil {
		return nil, err
	}
	p := &parsed{
		font:    fnt,
		upem:    float64(fnt.upem),
		advance: make(map[rune]float64),
		glyph:   make(map[rune]uint16),
		kern:    make(map[[2]uint16]float64),
	}
	p.metrics = Metrics{Ascent: p.units(fnt.ascent), Descent: p.units(-fnt.descent)}
	p.metrics.CapHeight, err = p.glyphTop('H')
	if err != nil {
		return nil, err
	}
	p.metrics.XHeight, err = p.glyphTop('x')
	if err != nil {
		return nil, err
	}
	return p, nil
}

// units converts a value in font units to ems. Values are whole font units:
// freetype, asked for one pixel per unit, returned them exactly.
func (p *parsed) units(v int) float64 { return float64(v) / p.upem }

// glyphTop returns the top of the control box of the glyph of r (its height
// above the baseline) in ems.
func (p *parsed) glyphTop(r rune) (float64, error) {
	pts, err := p.font.outline(nil, p.font.index(r))
	if err != nil {
		return 0, fmt.Errorf("glyph %q: %w", r, err)
	}
	if len(pts) == 0 {
		return 0, nil
	}
	top := pts[0].y
	for _, q := range pts[1:] {
		top = max(top, q.y)
	}
	return top / p.upem, nil
}

func get(f Face) *parsed {
	m, err := load()
	if err != nil {
		// The fonts are compiled in; failing to parse them is a build defect.
		panic(err)
	}
	p, ok := m[f]
	if !ok {
		return m[Regular]
	}
	return p
}

// Measure returns the advance width of text set in face f at size px,
// including kerning, as browsers and the PNG renderer lay it out.
func Measure(f Face, size float64, text string) float64 {
	p := get(f)
	p.mu.Lock()
	defer p.mu.Unlock()
	var w float64
	prev, hasPrev := uint16(0), false
	for _, r := range text {
		g := p.glyphLocked(r)
		if hasPrev {
			w += p.kernLocked(prev, g)
		}
		w += p.advanceLocked(r, g)
		prev, hasPrev = g, true
	}
	return w * size
}

func (p *parsed) glyphLocked(r rune) uint16 {
	if g, ok := p.glyph[r]; ok {
		return g
	}
	g := p.font.index(r)
	p.glyph[r] = g
	return g
}

func (p *parsed) advanceLocked(r rune, g uint16) float64 {
	if a, ok := p.advance[r]; ok {
		return a
	}
	a := p.units(p.font.advance(g))
	p.advance[r] = a
	return a
}

func (p *parsed) kernLocked(a, b uint16) float64 {
	key := [2]uint16{a, b}
	if k, ok := p.kern[key]; ok {
		return k
	}
	k := p.units(p.font.kerning(a, b))
	p.kern[key] = k
	return k
}

// Has reports whether face f has a glyph for r.
func Has(f Face, r rune) bool {
	p := get(f)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.glyphLocked(r) != 0
}

// MetricsOf returns the vertical metrics of face f at size px.
func MetricsOf(f Face, size float64) Metrics {
	m := get(f).metrics
	return Metrics{
		Ascent:    m.Ascent * size,
		Descent:   m.Descent * size,
		CapHeight: m.CapHeight * size,
		XHeight:   m.XHeight * size,
	}
}

// Truncate shortens text with a trailing "…" so that it is at most maxWidth
// wide. It returns the text unchanged when it fits, and reports whether it
// cut anything.
func Truncate(f Face, size float64, text string, maxWidth float64) (string, bool) {
	if Measure(f, size, text) <= maxWidth {
		return text, false
	}
	const ellipsis = "…"
	rs := []rune(text)
	// Binary search for the longest prefix that fits with the ellipsis.
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if Measure(f, size, string(rs[:mid])+ellipsis) <= maxWidth {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(rs[:lo]) + ellipsis, true
}
