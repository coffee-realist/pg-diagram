// Package svg draws a diagram.Scene as SVG.
//
// Every name and comment in a scene comes from untrusted SQL, so every text
// and attribute value is escaped, and characters XML does not allow are
// replaced.
package svg

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/fonts"
	"github.com/coffee-realist/pg-diagram/internal/layout"
)

// Options control the SVG output. The zero value writes a fragment without
// the XML declaration, embedded fonts or rounded bends.
type Options struct {
	// EmbedFonts embeds the Go fonts as base64 @font-face rules, so the
	// text renders with the fonts it was measured with.
	EmbedFonts bool
	// Rounded rounds the bends of edges.
	Rounded bool
	// Standalone writes the XML declaration; false when the SVG is inlined
	// in HTML.
	Standalone bool
	// Interactive adds what the HTML page script needs (index attributes,
	// wide invisible hit paths on edges) and leaves out <title> tooltips,
	// which the page replaces with its own.
	Interactive bool
	// Scope is a CSS selector, such as "#diagram-1", put before every rule
	// of the style sheet, so an SVG inlined into someone else's page styles
	// only itself.
	Scope string
}

// ErrNilScene is returned by Render for a nil scene.
var ErrNilScene = errors.New("svg: nil scene")

// Render writes sc as SVG to w.
func Render(w io.Writer, sc *diagram.Scene, opts Options) error {
	if sc == nil {
		return ErrNilScene
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	r := &renderer{w: bw, sc: sc, opts: opts}
	r.render()
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("svg: write: %w", err)
	}
	return nil
}

type renderer struct {
	w    *bufio.Writer
	sc   *diagram.Scene
	opts Options
}

// p writes raw markup. Write errors stick in the bufio.Writer and are
// reported by Flush.
func (r *renderer) p(ss ...string) {
	for _, s := range ss {
		_, _ = r.w.WriteString(s)
	}
}

func (r *renderer) render() {
	sc := r.sc
	if r.opts.Standalone {
		r.p(`<?xml version="1.0" encoding="UTF-8"?>`, "\n")
	}
	r.p(`<svg xmlns="http://www.w3.org/2000/svg" class="pgd" width="`, num(sc.Width), `" height="`, num(sc.Height),
		`" viewBox="0 0 `, num(sc.Width), " ", num(sc.Height), `">`, "\n")
	r.style()
	r.p(`<rect class="bg" width="`, num(sc.Width), `" height="`, num(sc.Height), `" fill="`, sc.Theme.Background.Hex(), `"/>`, "\n")
	if sc.Title != nil {
		r.text(*sc.Title)
		r.p("\n")
	}
	r.p(`<g class="edges">`, "\n")
	for i := range sc.Edges {
		r.edge(&sc.Edges[i])
	}
	r.p("</g>\n", `<g class="labels">`, "\n")
	for i := range sc.Edges {
		r.label(&sc.Edges[i])
	}
	r.p("</g>\n", `<g class="boxes">`, "\n")
	for i := range sc.Boxes {
		r.box(i, &sc.Boxes[i])
	}
	r.p("</g>\n</svg>\n")
}

func (r *renderer) style() {
	sc := r.sc
	r.p("<style>")
	if r.opts.EmbedFonts {
		for _, f := range fonts.Faces() {
			r.p("@font-face{font-family:", f.Family(), ";src:url(data:font/ttf;base64,",
				base64.StdEncoding.EncodeToString(fonts.TTF(f)), `) format("truetype");}`, "\n")
		}
	}
	scope := ""
	if r.opts.Scope != "" {
		scope = r.opts.Scope + " "
	}
	r.p(scope, ".pgd text{white-space:pre;font-kerning:normal}\n")
	refs := hasRefs(sc)
	for _, role := range diagram.Roles() {
		if role == diagram.RoleRef && !refs {
			// Optional: a diagram without collapsed references keeps the
			// style sheet it always had.
			continue
		}
		st := sc.Style(role)
		family := st.Font.Family() + ",sans-serif"
		if st.Font == fonts.Mono {
			family = st.Font.Family() + ",monospace"
		}
		weight := ""
		if !r.opts.EmbedFonts {
			family = st.Font.Fallback()
			if st.Font.IsBold() {
				weight = "font-weight:700;"
			}
		}
		r.p(scope, ".", role.Class(), "{font-family:", family, ";font-size:", num(st.Size), "px;", weight, "fill:", st.Color.Hex(), "}\n")
	}
	r.p("</style>\n")
}

// hasRefs reports whether some row of sc has a collapsed reference note.
func hasRefs(sc *diagram.Scene) bool {
	for i := range sc.Boxes {
		for k := range sc.Boxes[i].Rows {
			if sc.Boxes[i].Rows[k].RefText != nil {
				return true
			}
		}
	}
	return false
}

// text writes a <text> element.
func (r *renderer) text(t diagram.Text) { r.textAttrs(t) }

// textAttrs writes a <text> element with extra attributes given as name,
// value pairs; the values are escaped here.
func (r *renderer) textAttrs(t diagram.Text, attrs ...string) {
	if t.S == "" {
		return
	}
	r.p(`<text class="`, t.Role.Class(), `" x="`, num(t.X), `" y="`, num(t.Y), `"`)
	for i := 0; i+1 < len(attrs); i += 2 {
		r.p(" ", attrs[i], `="`, Escape(attrs[i+1]), `"`)
	}
	switch t.Anchor {
	case diagram.AnchorMiddle:
		r.p(` text-anchor="middle"`)
	case diagram.AnchorEnd:
		r.p(` text-anchor="end"`)
	}
	r.p(">", Escape(t.S), "</text>")
}

func (r *renderer) title(lines ...string) {
	if r.opts.Interactive {
		return
	}
	var parts []string
	for _, l := range lines {
		if l != "" {
			parts = append(parts, l)
		}
	}
	if len(parts) == 0 {
		return
	}
	r.p("<title>", Escape(strings.Join(parts, "\n")), "</title>")
}

func (r *renderer) edge(e *diagram.Edge) {
	sc := r.sc
	from, to := sc.Boxes[e.From].ID, sc.Boxes[e.To].ID
	r.p(`<g class="`, e.Kind.Class(), `" id="`, e.ID, `" data-from="`, Escape(from), `" data-to="`, Escape(to), `"`)
	if e.Name != "" {
		r.p(` data-name="`, Escape(e.Name), `"`)
	}
	r.p(">")
	if e.Kind == diagram.EdgeFK {
		r.title(e.Name, fkText(sc, e), actions(e))
	} else {
		r.title(from + " depends on " + to)
	}
	radius := 0.0
	if r.opts.Rounded {
		radius = sc.Theme.EdgeRadius
	}
	d := pathData(diagram.Path(e.Points, radius))
	if r.opts.Interactive {
		r.p(`<path class="hit" d="`, d, `" fill="none" stroke="transparent" stroke-width="9"/>`)
	}
	r.p(`<path class="ln" d="`, d, `" fill="none" stroke="`, e.Color.Hex(), `" stroke-width="`, num(e.Width), `"`)
	if len(e.Dash) > 0 {
		r.p(` stroke-dasharray="`, dash(e.Dash), `"`)
	}
	r.p("/>")
	r.marks(e)
	r.p("</g>\n")
}

func (r *renderer) marks(e *diagram.Edge) {
	m := e.Marks
	if len(m.Lines) > 0 {
		var b strings.Builder
		for _, l := range m.Lines {
			for i, pt := range l {
				if i == 0 {
					b.WriteString("M")
				} else {
					b.WriteString("L")
				}
				b.WriteString(num(pt.X) + " " + num(pt.Y))
			}
		}
		r.p(`<path class="mk" d="`, b.String(), `" fill="none" stroke="`, e.Color.Hex(), `" stroke-width="`, num(e.Width), `"/>`)
	}
	for _, dt := range m.Dots {
		r.p(`<circle class="mk" cx="`, num(dt.C.X), `" cy="`, num(dt.C.Y), `" r="`, num(dt.R), `" fill="`,
			r.sc.Theme.Background.Hex(), `" stroke="`, e.Color.Hex(), `" stroke-width="`, num(e.Width), `"/>`)
	}
	for _, f := range m.Fills {
		var b strings.Builder
		for i, pt := range f {
			if i == 0 {
				b.WriteString("M")
			} else {
				b.WriteString("L")
			}
			b.WriteString(num(pt.X) + " " + num(pt.Y))
		}
		b.WriteString("Z")
		r.p(`<path class="mk" d="`, b.String(), `" fill="`, e.Color.Hex(), `"/>`)
	}
}

func (r *renderer) label(e *diagram.Edge) {
	if e.Label == nil {
		return
	}
	l := e.Label
	r.p(`<g class="lbl" data-edge="`, e.ID, `">`)
	if l.Truncated {
		r.title(l.Full)
	}
	h := l.Halo
	r.p(`<rect x="`, num(h.X), `" y="`, num(h.Y), `" width="`, num(h.W), `" height="`, num(h.H),
		`" rx="2" fill="`, r.sc.Theme.LabelHalo.Hex(), `" fill-opacity="0.9"/>`)
	r.text(l.Text)
	r.p("</g>\n")
}

func (r *renderer) box(i int, b *diagram.Box) {
	th := r.sc.Theme
	r.p(`<g class="rel`)
	if b.Kind.IsView() {
		r.p(" view")
	}
	r.p(`" id="rel-`, ID(b.ID), `" data-rel="`, Escape(b.ID), `"`)
	if r.opts.Interactive {
		r.p(` data-i="`, strconv.Itoa(i), `"`)
	}
	r.p(">")
	refs := ""
	if b.RefCount > 0 {
		refs = "referenced by " + strconv.Itoa(b.RefCount) + " foreign keys shown as column notes"
	}
	r.title(b.ID+" ("+b.Kind.String()+")", refs, b.Comment)

	rad := th.Radius
	x, y, w, h := num(b.X), num(b.Y), num(b.W), num(b.H)
	r.p(`<rect class="body" x="`, x, `" y="`, y, `" width="`, w, `" height="`, h, `" rx="`, num(rad), `" fill="`, b.Fill.Hex(), `"/>`)
	if b.HeaderFill != b.Fill {
		r.p(`<path class="head" d="`, headerPath(b, rad), `" fill="`, b.HeaderFill.Hex(), `"/>`)
	}
	if b.HasBody() {
		hy := num(b.Y + b.HeaderH)
		r.p(`<path d="M`, x, " ", hy, "H", num(b.X+b.W), `" stroke="`, th.HeaderRule.Hex(), `" stroke-width="`, num(th.BorderWidth), `"/>`)
	}
	r.text(b.Header)
	if b.Tag != nil {
		r.text(*b.Tag)
	}
	if b.RefNote != nil {
		r.text(*b.RefNote)
	}
	for k := range b.Rows {
		r.row(k, &b.Rows[k])
	}
	if b.More != nil {
		r.text(*b.More)
	}
	if b.IndexRule > 0 {
		iy := num(b.IndexRule)
		r.p(`<path d="M`, num(b.X+th.PadX/2), " ", iy, "H", num(b.X+b.W-th.PadX/2), `" stroke="`, th.RowRule.Hex(), `" stroke-width="1"/>`)
	}
	for k := range b.Indexes {
		ir := &b.Indexes[k]
		open := !r.opts.Interactive
		if open {
			r.p("<g>")
			r.title(ir.Name, ir.Definition)
		}
		r.text(ir.NameText)
		r.text(ir.DefText)
		if open {
			r.p("</g>")
		}
	}
	r.p(`<rect class="frame" x="`, x, `" y="`, y, `" width="`, w, `" height="`, h, `" rx="`, num(rad),
		`" fill="none" stroke="`, b.Border.Hex(), `" stroke-width="`, num(th.BorderWidth), `"`)
	if len(b.Dash) > 0 {
		r.p(` stroke-dasharray="`, dash(b.Dash), `"`)
	}
	r.p("/></g>\n")
}

func (r *renderer) row(k int, row *diagram.Row) {
	open := !r.opts.Interactive
	if open {
		r.p("<g>")
		r.title(rowTitle(row)...)
	}
	for _, m := range row.Markers {
		r.text(m)
	}
	r.text(row.NameText)
	if row.TypeText != nil {
		r.text(*row.TypeText)
	}
	if row.RefText != nil {
		if r.opts.Interactive {
			r.textAttrs(*row.RefText, "data-ref", row.RefTarget, "data-row", strconv.Itoa(k))
		} else {
			r.text(*row.RefText)
		}
	}
	if open {
		r.p("</g>")
	}
}

func rowTitle(row *diagram.Row) []string {
	head := row.Name + " " + row.Type
	if row.NotNull {
		head += " NOT NULL"
	}
	lines := []string{head}
	if row.Default != "" {
		lines = append(lines, "default "+row.Default)
	}
	if row.Generate != "" {
		lines = append(lines, "generated "+row.Generate)
	}
	if len(row.Enum) > 0 {
		lines = append(lines, "enum: "+strings.Join(row.Enum, ", "))
	}
	if row.RefText != nil {
		lines = append(lines, row.RefText.S+" (not drawn as an edge)")
	}
	return append(lines, row.Comment)
}

func fkText(sc *diagram.Scene, e *diagram.Edge) string {
	return sc.Boxes[e.From].Name + "(" + strings.Join(e.Columns, ", ") + ") → " +
		sc.Boxes[e.To].Name + "(" + strings.Join(e.RefColumns, ", ") + ")"
}

func actions(e *diagram.Edge) string {
	var parts []string
	if e.OnDelete != "" {
		parts = append(parts, "ON DELETE "+e.OnDelete)
	}
	if e.OnUpdate != "" {
		parts = append(parts, "ON UPDATE "+e.OnUpdate)
	}
	return strings.Join(parts, " ")
}

// headerPath is the header area with rounded top corners.
func headerPath(b *diagram.Box, rad float64) string {
	x0, y0, x1, y1 := b.X, b.Y, b.X+b.W, b.Y+b.HeaderH
	rad = min(rad, b.HeaderH/2, b.W/2)
	if !b.HasBody() {
		y1 = b.Y + b.H
		return fmt.Sprintf("M%s %sH%sA%s %s 0 0 1 %s %sV%sA%s %s 0 0 1 %s %sH%sA%s %s 0 0 1 %s %sV%sA%s %s 0 0 1 %s %sZ",
			num(x0+rad), num(y0), num(x1-rad), num(rad), num(rad), num(x1), num(y0+rad),
			num(y1-rad), num(rad), num(rad), num(x1-rad), num(y1),
			num(x0+rad), num(rad), num(rad), num(x0), num(y1-rad),
			num(y0+rad), num(rad), num(rad), num(x0+rad), num(y0))
	}
	return fmt.Sprintf("M%s %sV%sA%s %s 0 0 1 %s %sH%sA%s %s 0 0 1 %s %sV%sZ",
		num(x0), num(y1), num(y0+rad), num(rad), num(rad), num(x0+rad), num(y0),
		num(x1-rad), num(rad), num(rad), num(x1), num(y0+rad), num(y1))
}

func pathData(segs []diagram.Seg) string {
	var b strings.Builder
	for _, s := range segs {
		switch s.Kind {
		case diagram.SegMove:
			b.WriteString("M" + pt(s.P))
		case diagram.SegLine:
			b.WriteString("L" + pt(s.P))
		case diagram.SegQuad:
			b.WriteString("Q" + pt(s.C) + " " + pt(s.P))
		}
	}
	return b.String()
}

func pt(p layout.Point) string { return num(p.X) + " " + num(p.Y) }

func dash(d []float64) string {
	parts := make([]string, len(d))
	for i, v := range d {
		parts[i] = num(v)
	}
	return strings.Join(parts, " ")
}

// num formats a coordinate with at most two decimals.
func num(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// Escape makes s safe as XML text and as a quoted attribute value: it
// escapes markup characters, replaces invalid UTF-8 and characters XML 1.0
// forbids with U+FFFD.
func Escape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, w := 0, 0; i < len(s); i += w {
		ru, size := utf8.DecodeRuneInString(s[i:])
		w = size
		switch {
		case ru == utf8.RuneError && size == 1:
			b.WriteRune('�')
		case ru == '&':
			b.WriteString("&amp;")
		case ru == '<':
			b.WriteString("&lt;")
		case ru == '>':
			b.WriteString("&gt;")
		case ru == '"':
			b.WriteString("&quot;")
		case ru == '\'':
			b.WriteString("&#39;")
		case ru == '\n':
			b.WriteString("&#10;")
		case ru == '\t' || ru == '\r':
			b.WriteRune(' ')
		case !xmlChar(ru):
			b.WriteRune('�')
		default:
			b.WriteRune(ru)
		}
	}
	return b.String()
}

func xmlChar(r rune) bool {
	return r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF
}

// ID turns a qualified name into a value safe for an id attribute: letters, digits, '-' and '.' stay, '_' becomes "__" and every
// other byte "_xx" in hex, so different names give different IDs.
func ID(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '.':
			b.WriteByte(c)
		case c == '_':
			b.WriteString("__")
		default:
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	return b.String()
}
