package fonts

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ttf is the part of a TrueType font that measuring and drawing need. It
// reads the tables the way freetype's truetype package did (the same cmap
// subtable, the first kern subtable, hhea ascent and descent), so glyph
// indexes, advances and kerning are the values freetype returned: SVG, HTML
// and the layout depend on them. x/image/font/sfnt would do, but it needs
// golang.org/x/text, which this module does not otherwise depend on.
type ttf struct {
	upem      int
	ascent    int // hhea ascender, in font units
	descent   int // hhea descender, negative below the baseline
	numGlyphs int
	nHMetrics int
	locLong   bool
	hmtx      []byte
	loca      []byte
	glyf      []byte
	kernPairs []byte // format 0 pairs of the first kern subtable, 6 bytes each
	cm        []cmapRange
	cmapIdx   []byte // the glyph index array of a format 4 cmap
}

// cmapRange is a segment (format 4) or group (format 12) of the cmap.
type cmapRange struct{ start, end, delta, offset uint32 }

// glyphPoint is a point of a glyph outline in font units, y up.
type glyphPoint struct {
	x, y float64
	on   bool // on the curve; off-curve points are quadratic controls
	end  bool // the last point of a contour
}

var errFormat = errors.New("bad TrueType data")

func u16(b []byte, i int) uint16 { return binary.BigEndian.Uint16(b[i:]) }
func u32(b []byte, i int) uint32 { return binary.BigEndian.Uint32(b[i:]) }

// i16 reads a signed (two's complement) 16-bit value.
func i16(b []byte, i int) int { return int(int16(u16(b, i))) } //nolint:gosec // reinterpreting the bits is the point

// table returns data[off:off+n], or an error when that is out of range.
func table(data []byte, off, n uint32) ([]byte, error) {
	end := uint64(off) + uint64(n)
	if end > uint64(len(data)) {
		return nil, errFormat
	}
	return data[off:end], nil
}

func parseTTF(data []byte) (*ttf, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("%w: short header", errFormat)
	}
	tables := map[string][]byte{}
	n := int(u16(data, 4))
	if len(data) < 12+16*n {
		return nil, fmt.Errorf("%w: short table directory", errFormat)
	}
	for i := range n {
		rec := data[12+16*i:]
		t, err := table(data, u32(rec, 8), u32(rec, 12))
		if err != nil {
			return nil, fmt.Errorf("table %q: %w", rec[:4], err)
		}
		tables[string(rec[:4])] = t
	}
	need := map[string]int{"head": 54, "hhea": 36, "maxp": 6, "cmap": 4, "hmtx": 4, "loca": 0, "glyf": 0}
	for name, size := range need {
		if t, ok := tables[name]; !ok || len(t) < size {
			return nil, fmt.Errorf("%w: table %s missing or short", errFormat, name)
		}
	}
	head, hhea := tables["head"], tables["hhea"]
	f := &ttf{
		upem:      int(u16(head, 18)),
		locLong:   i16(head, 50) != 0,
		ascent:    i16(hhea, 4),
		descent:   i16(hhea, 6),
		nHMetrics: int(u16(hhea, 34)),
		numGlyphs: int(u16(tables["maxp"], 4)),
		hmtx:      tables["hmtx"],
		loca:      tables["loca"],
		glyf:      tables["glyf"],
	}
	if f.upem == 0 || f.nHMetrics == 0 || len(f.hmtx) < 4*f.nHMetrics+2*(f.numGlyphs-f.nHMetrics) {
		return nil, fmt.Errorf("%w: head, hhea or hmtx", errFormat)
	}
	locSize := 2
	if f.locLong {
		locSize = 4
	}
	if len(f.loca) < locSize*(f.numGlyphs+1) {
		return nil, fmt.Errorf("%w: short loca", errFormat)
	}
	if err := f.parseCmap(tables["cmap"]); err != nil {
		return nil, fmt.Errorf("cmap: %w", err)
	}
	if err := f.parseKern(tables["kern"]); err != nil {
		return nil, fmt.Errorf("kern: %w", err)
	}
	return f, nil
}

// parseCmap reads the subtable freetype chose: a Unicode one, else the last
// Microsoft one of the symbol, UCS-2 or UCS-4 encodings.
func (f *ttf) parseCmap(b []byte) error {
	n := int(u16(b, 2))
	if len(b) < 4+8*n {
		return errFormat
	}
	best := -1
	for i := range n {
		id := u32(b, 4+8*i)                       // platform and encoding IDs
		if id == 0x00000003 || id == 0x00000004 { // Unicode BMP, Unicode full
			best = 4 + 8*i
			break
		}
		if id == 0x00030000 || id == 0x00030001 || id == 0x0003000a { // Microsoft symbol, UCS-2, UCS-4
			best = 4 + 8*i
		}
	}
	if best < 0 {
		return fmt.Errorf("%w: no Unicode subtable", errFormat)
	}
	off := int(u32(b, best+4))
	if off <= 0 || off+16 > len(b) {
		return fmt.Errorf("%w: subtable offset", errFormat)
	}
	switch format := u16(b, off); format {
	case 4:
		segs := int(u16(b, off+6)) / 2
		ranges := off + 14
		if ranges+8*segs+2 > len(b) {
			return errFormat
		}
		f.cm = make([]cmapRange, segs)
		for i := range f.cm {
			f.cm[i] = cmapRange{
				end:    uint32(u16(b, ranges+2*i)),
				start:  uint32(u16(b, ranges+2*segs+2+2*i)),
				delta:  uint32(u16(b, ranges+4*segs+2+2*i)),
				offset: uint32(u16(b, ranges+6*segs+2+2*i)),
			}
		}
		f.cmapIdx = b[ranges+8*segs+2:]
	case 12:
		groups := int(u32(b, off+12))
		if off+16+12*groups > len(b) {
			return errFormat
		}
		f.cm = make([]cmapRange, groups)
		for i := range f.cm {
			g := b[off+16+12*i:]
			f.cm[i] = cmapRange{start: u32(g, 0), end: u32(g, 4), delta: u32(g, 8) - u32(g, 0)}
		}
	default:
		return fmt.Errorf("%w: unsupported format %d", errFormat, format)
	}
	return nil
}

// parseKern keeps the pairs of the first subtable when it is a horizontal
// format 0 one in the version 0 table layout, as freetype did.
func (f *ttf) parseKern(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	if len(b) < 18 || u16(b, 0) != 0 || u16(b, 2) == 0 || u16(b, 8) != 0x0001 {
		return fmt.Errorf("%w: unsupported kern table", errFormat)
	}
	pairs, length := int(u16(b, 10)), int(u16(b, 6))
	if 6*pairs != length-14 || 18+6*pairs > len(b) {
		return fmt.Errorf("%w: kern table length", errFormat)
	}
	f.kernPairs = b[18 : 18+6*pairs]
	return nil
}

// index returns the glyph of r, 0 when the font has none. It repeats
// freetype's lookup, which takes a format 4 glyph index array entry as is.
func (f *ttf) index(r rune) uint16 {
	c := uint32(r) //nolint:gosec // a negative rune wraps to no range, as in freetype
	for i, j := 0, len(f.cm); i < j; {
		h := i + (j-i)/2
		m := &f.cm[h]
		switch {
		case c < m.start:
			j = h
		case m.end < c:
			i = h + 1
		case m.offset == 0:
			return uint16(c + m.delta) //nolint:gosec // modulo 65536, as the cmap format means
		default:
			off := int(m.offset) + 2*(h-len(f.cm)+int(c-m.start))
			if off < 0 || off+2 > len(f.cmapIdx) {
				return 0
			}
			return u16(f.cmapIdx, off)
		}
	}
	return 0
}

// advance returns the advance width of glyph g in font units.
func (f *ttf) advance(g uint16) int {
	switch j := int(g); {
	case j >= f.numGlyphs:
		return 0
	case j >= f.nHMetrics:
		return int(u16(f.hmtx, 4*(f.nHMetrics-1)))
	default:
		return int(u16(f.hmtx, 4*j))
	}
}

// kerning returns the kerning of the pair a, b in font units.
func (f *ttf) kerning(a, b uint16) int {
	key := uint32(a)<<16 | uint32(b)
	lo, hi := 0, len(f.kernPairs)/6
	for lo < hi {
		i := (lo + hi) / 2
		switch k := u32(f.kernPairs, 6*i); {
		case k < key:
			lo = i + 1
		case k > key:
			hi = i
		default:
			return i16(f.kernPairs, 6*i+4)
		}
	}
	return 0
}

// glyphData returns the glyf entry of glyph g; empty for a blank glyph.
func (f *ttf) glyphData(g uint16) ([]byte, error) {
	if int(g) >= f.numGlyphs {
		return nil, fmt.Errorf("%w: glyph %d out of range", errFormat, g)
	}
	var lo, hi uint32
	if f.locLong {
		lo, hi = u32(f.loca, 4*int(g)), u32(f.loca, 4*int(g)+4)
	} else {
		lo, hi = 2*uint32(u16(f.loca, 2*int(g))), 2*uint32(u16(f.loca, 2*int(g)+2))
	}
	if lo > hi {
		return nil, fmt.Errorf("%w: loca of glyph %d", errFormat, g)
	}
	return table(f.glyf, lo, hi-lo)
}

// outline appends the points of glyph g to dst. Like freetype, it moves
// them left by the glyph's xMin less its left side bearing (hmtx), which
// differ in a few glyphs, such as the underscore of Go Mono.
func (f *ttf) outline(dst []glyphPoint, g uint16) ([]glyphPoint, error) {
	start := len(dst)
	dst, err := f.appendGlyph(dst, g, 0)
	if err != nil || len(dst) == start {
		return dst, err
	}
	b, err := f.glyphData(g)
	if err != nil {
		return dst, err
	}
	if shift := float64(i16(b, 2) - f.lsb(g)); shift != 0 {
		for i := start; i < len(dst); i++ {
			dst[i].x -= shift
		}
	}
	return dst, nil
}

// lsb returns the left side bearing of glyph g in font units.
func (f *ttf) lsb(g uint16) int {
	switch j := int(g); {
	case j >= f.numGlyphs:
		return 0
	case j >= f.nHMetrics:
		return i16(f.hmtx, 4*f.nHMetrics+2*(j-f.nHMetrics))
	default:
		return i16(f.hmtx, 4*j+2)
	}
}

// maxCompoundDepth bounds the nesting of compound glyphs.
const maxCompoundDepth = 8

func (f *ttf) appendGlyph(dst []glyphPoint, g uint16, depth int) ([]glyphPoint, error) {
	b, err := f.glyphData(g)
	if err != nil || len(b) == 0 {
		return dst, err
	}
	if len(b) < 10 {
		return dst, fmt.Errorf("%w: glyph %d header", errFormat, g)
	}
	if contours := i16(b, 0); contours >= 0 {
		return appendSimple(dst, b, contours)
	}
	if depth >= maxCompoundDepth {
		return dst, fmt.Errorf("%w: compound glyph %d nested too deep", errFormat, g)
	}
	return f.appendCompound(dst, b[10:], depth)
}

// appendSimple decodes a simple glyph with the given number of contours.
func appendSimple(dst []glyphPoint, b []byte, contours int) ([]glyphPoint, error) {
	p := 10 + 2*contours
	if p+2 > len(b) {
		return dst, errFormat
	}
	n := 0
	if contours > 0 {
		n = int(u16(b, p-2)) + 1
	}
	p += 2 + int(u16(b, p)) // skip the instructions
	flags := make([]byte, 0, n)
	for len(flags) < n {
		if p >= len(b) {
			return dst, errFormat
		}
		fl := b[p]
		p++
		flags = append(flags, fl)
		if fl&0x08 != 0 { // repeat
			if p >= len(b) {
				return dst, errFormat
			}
			for range b[p] {
				flags = append(flags, fl)
			}
			p++
		}
	}
	flags = flags[:n]
	start := len(dst)
	var x, y int
	coord := func(fl byte, short, same byte, v *int) error {
		switch {
		case fl&short != 0:
			if p >= len(b) {
				return errFormat
			}
			d := int(b[p])
			p++
			if fl&same == 0 {
				d = -d
			}
			*v += d
		case fl&same == 0:
			if p+2 > len(b) {
				return errFormat
			}
			*v += i16(b, p)
			p += 2
		}
		return nil
	}
	for _, fl := range flags {
		if err := coord(fl, 0x02, 0x10, &x); err != nil {
			return dst, err
		}
		dst = append(dst, glyphPoint{x: float64(x), on: fl&0x01 != 0})
	}
	for i, fl := range flags {
		if err := coord(fl, 0x04, 0x20, &y); err != nil {
			return dst, err
		}
		dst[start+i].y = float64(y)
	}
	for c := range contours {
		e := int(u16(b, 10+2*c))
		if e >= n {
			return dst, errFormat
		}
		dst[start+e].end = true
	}
	return dst, nil
}

// appendCompound decodes the components of a compound glyph. Components
// placed by matching points are not supported (the Go fonts have none).
func (f *ttf) appendCompound(dst []glyphPoint, b []byte, depth int) ([]glyphPoint, error) {
	const (
		argsWords  = 0x0001
		argsXY     = 0x0002
		scale      = 0x0008
		more       = 0x0020
		scaleXY    = 0x0040
		twoByTwo   = 0x0080
		f2dot14One = 1 << 14
	)
	for p := 0; ; {
		if p+4 > len(b) {
			return dst, errFormat
		}
		fl, g := u16(b, p), u16(b, p+2)
		p += 4
		if fl&argsXY == 0 {
			return dst, fmt.Errorf("%w: compound glyph by point matching", errFormat)
		}
		var dx, dy float64
		if fl&argsWords != 0 {
			if p+4 > len(b) {
				return dst, errFormat
			}
			dx, dy = float64(i16(b, p)), float64(i16(b, p+2))
			p += 4
		} else {
			if p+2 > len(b) {
				return dst, errFormat
			}
			dx, dy = float64(int8(b[p])), float64(int8(b[p+1])) //nolint:gosec // signed bytes
			p += 2
		}
		m := [4]float64{1, 0, 0, 1} // xx, xy, yx, yy
		nm := 0
		switch {
		case fl&scale != 0:
			nm = 1
		case fl&scaleXY != 0:
			nm = 2
		case fl&twoByTwo != 0:
			nm = 4
		}
		if p+2*nm > len(b) {
			return dst, errFormat
		}
		v := func(i int) float64 { return float64(i16(b, p+2*i)) / f2dot14One }
		switch nm {
		case 1:
			m[0], m[3] = v(0), v(0)
		case 2:
			m[0], m[3] = v(0), v(1)
		case 4:
			m = [4]float64{v(0), v(1), v(2), v(3)}
		}
		p += 2 * nm
		start := len(dst)
		var err error
		if dst, err = f.appendGlyph(dst, g, depth+1); err != nil {
			return dst, err
		}
		for i := start; i < len(dst); i++ {
			q := &dst[i]
			q.x, q.y = m[0]*q.x+m[2]*q.y+dx, m[1]*q.x+m[3]*q.y+dy
		}
		if fl&more == 0 {
			return dst, nil
		}
	}
}
