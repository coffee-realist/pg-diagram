// Package fonts embeds the Go fonts (BSD licence) and measures text set in
// them. Diagrams measure with these metrics and renderers draw or embed the
// same fonts, so measured widths match what ends up on screen.
package fonts

import (
	"fmt"
	"math"
	"sync"

	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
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
		return gobold.TTF
	case Mono:
		return gomono.TTF
	default:
		return goregular.TTF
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
	font    *truetype.Font
	upem    float64
	metrics Metrics

	mu      sync.Mutex
	advance map[rune]float64
	glyph   map[rune]truetype.Index
	kern    map[[2]truetype.Index]float64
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

func parse(ttf []byte) (*parsed, error) {
	fnt, err := truetype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	p := &parsed{
		font:    fnt,
		upem:    float64(fnt.FUnitsPerEm()),
		advance: make(map[rune]float64),
		glyph:   make(map[rune]truetype.Index),
		kern:    make(map[[2]truetype.Index]float64),
	}
	// The face only reports the vertical metrics. At one pixel per font unit
	// its glyph mask cache (512 entries by default) is gigabytes of address
	// space, which the kernel sometimes had to zero: a second and 3.7 GB of
	// memory per run. One entry is the least NewFace accepts.
	face := truetype.NewFace(fnt, &truetype.Options{Size: p.upem, DPI: 72, Hinting: font.HintingNone, GlyphCacheEntries: 1})
	m := face.Metrics()
	p.metrics = Metrics{Ascent: p.units(m.Ascent), Descent: p.units(m.Descent)}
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

// scale asks freetype for values in font units: one pixel per unit.
func (p *parsed) scale() fixed.Int26_6 { return fixed.Int26_6(int32(p.upem) << 6) }

// units converts a value in font units (as 26.6) to ems.
func (p *parsed) units(v fixed.Int26_6) float64 { return float64(v) / 64 / p.upem }

// glyphTop returns the height of the glyph of r above the baseline in ems.
func (p *parsed) glyphTop(r rune) (float64, error) {
	var gb truetype.GlyphBuf
	if err := gb.Load(p.font, p.scale(), p.font.Index(r), font.HintingNone); err != nil {
		return 0, err
	}
	return p.units(gb.Bounds.Max.Y), nil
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
	prev, hasPrev := truetype.Index(0), false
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

func (p *parsed) glyphLocked(r rune) truetype.Index {
	if g, ok := p.glyph[r]; ok {
		return g
	}
	g := p.font.Index(r)
	p.glyph[r] = g
	return g
}

func (p *parsed) advanceLocked(r rune, g truetype.Index) float64 {
	if a, ok := p.advance[r]; ok {
		return a
	}
	a := p.units(p.font.HMetric(p.scale(), g).AdvanceWidth)
	p.advance[r] = a
	return a
}

func (p *parsed) kernLocked(a, b truetype.Index) float64 {
	key := [2]truetype.Index{a, b}
	if k, ok := p.kern[key]; ok {
		return k
	}
	k := p.units(p.font.Kern(p.scale(), a, b))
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

// NewFace returns a rasterising face of f at size px for drawing (PNG).
// Faces are not safe for concurrent use: create them per renderer.
func NewFace(f Face, size float64) (font.Face, error) {
	if size <= 0 || math.IsNaN(size) || math.IsInf(size, 0) {
		return nil, fmt.Errorf("fonts: invalid size %v", size)
	}
	return truetype.NewFace(get(f).font, &truetype.Options{Size: size, DPI: 72, Hinting: font.HintingNone}), nil
}
