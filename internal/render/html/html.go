// Package html writes a diagram.Scene as self-contained interactive HTML:
// the SVG inline, CSS and a small vanilla script, with no external
// resources. It writes a whole page, or a fragment for an HTML block of a
// wiki page (a Confluence HTML macro), see Mode.
package html

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html/template"
	"io"
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/render/svg"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

var (
	//go:embed assets/page.tmpl
	pageTmpl string
	//go:embed assets/app.css
	appCSS string
	//go:embed assets/app.js
	appJS string

	tmpl = template.Must(template.New("html").Parse(pageTmpl))
)

// Mode is what Render writes.
type Mode int

const (
	// ModePage is a whole page that fills the browser window.
	ModePage Mode = iota
	// ModeInline is a fragment to paste into an HTML block of a wiki or CMS
	// page: a box Height pixels high whose styles and script touch nothing
	// outside it. The wheel scrolls the host page and zooms with Ctrl; a
	// button opens the diagram full screen. Where the host strips scripts
	// but keeps styles, hovering a table still dims everything unrelated to
	// it, with CSS alone.
	ModeInline
	// ModeFrame is an <iframe srcdoc> holding the whole page: isolated from
	// the host completely, for hosts that allow iframes.
	ModeFrame
)

// DefaultHeight is the height of the fragment of ModeInline and ModeFrame
// when Options.Height is 0, in CSS pixels.
const DefaultHeight = 640

// Options control the page.
type Options struct {
	// PageTitle is the document title; when empty the scene title is used,
	// then "pgdiagram".
	PageTitle string
	// EmbedFonts embeds the Go fonts the scene was measured with; without
	// them the page falls back to system fonts (build the scene with
	// diagram.Options.FallbackFonts then).
	EmbedFonts bool
	// Rounded rounds the bends of edges.
	Rounded bool
	// Mode chooses a page or a fragment for a wiki page.
	Mode Mode
	// Height is the height of a fragment in CSS pixels; 0 means
	// DefaultHeight. The page fills the window and ignores it.
	Height int
	// Recent is how many of the latest migrations have their changes
	// highlighted when the page opens, for a scene with a history
	// (Scene.Migrations); 0 highlights none until the viewer picks.
	Recent int
}

// ErrNilScene is returned by Render for a nil scene.
var ErrNilScene = errors.New("html: nil scene")

// Render writes sc to w as opts.Mode says.
func Render(w io.Writer, sc *diagram.Scene, opts Options) error {
	if sc == nil {
		return ErrNilScene
	}
	if opts.Height < 0 {
		return fmt.Errorf("html: negative height %d", opts.Height)
	}
	if opts.Recent < 0 {
		return fmt.Errorf("html: negative number of recent migrations %d", opts.Recent)
	}
	if opts.Height == 0 {
		opts.Height = DefaultHeight
	}
	title := opts.PageTitle
	if title == "" && sc.Title != nil {
		title = sc.Title.S
	}
	if title == "" {
		title = "pgdiagram"
	}
	if opts.Mode == ModeFrame {
		return renderFrame(w, sc, opts, title)
	}

	// The id scopes the styles and finds the root for the script. It comes
	// from the content, so the output is reproducible, and differs between
	// diagrams placed on one wiki page.
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%d %g %g %d %d ", opts.Mode, sc.Width, sc.Height, len(sc.Boxes), len(sc.Edges))
	for i := range sc.Boxes {
		_, _ = io.WriteString(h, sc.Boxes[i].ID+"\x00")
	}
	id := fmt.Sprintf("pgd-%012x", h.Sum64()>>16)
	scope := "#" + id

	var svgBuf bytes.Buffer
	err := svg.Render(&svgBuf, sc, svg.Options{EmbedFonts: opts.EmbedFonts, Rounded: opts.Rounded, Interactive: true, Scope: scope})
	if err != nil {
		return fmt.Errorf("html: %w", err)
	}
	data, err := json.Marshal(pageData(sc))
	if err != nil {
		return fmt.Errorf("html: encode data: %w", err)
	}
	inline := opts.Mode == ModeInline
	css := vars(sc.Theme, opts.Height) + appCSS
	if inline {
		css += hoverCSS(sc)
	}
	mode, name := "page", "page"
	if inline {
		mode, name = "inline", "root"
	}
	v := struct {
		ID, Mode, Title string
		Inline, NoJS    bool
		// Migrations counts the history; Recent is how much of it the
		// page highlights first.
		Migrations, Recent int
		CSS                template.CSS
		SVG                template.HTML
		Legend             template.HTML
		Data               template.JS
		JS                 template.JS
		Stats              string
	}{
		ID: id, Mode: mode, Title: title,
		Inline:     inline,
		Migrations: len(sc.Migrations),
		Recent:     min(opts.Recent, len(sc.Migrations)),
		// Until the script runs; it removes the class.
		NoJS: inline,
		CSS:  template.CSS(strings.ReplaceAll(css, "#R", scope)), //nolint:gosec // constant CSS, colours and ids we format
		// The SVG renderer escapes every text and attribute it writes.
		SVG:    template.HTML(svgBuf.String()), //nolint:gosec // escaped by render/svg
		Legend: template.HTML(legend(sc)),      //nolint:gosec // built from constants
		// json.Marshal escapes <, > and & so the data cannot close the script.
		Data:  template.JS(data),  //nolint:gosec // JSON with HTML-safe escaping
		JS:    template.JS(appJS), //nolint:gosec // embedded constant
		Stats: stats(sc),
	}
	if err := tmpl.ExecuteTemplate(w, name, v); err != nil {
		return fmt.Errorf("html: write: %w", err)
	}
	return nil
}

// renderFrame writes the page as the srcdoc of an iframe. The sandbox lets
// the page run its script but gives it an opaque origin, so it can reach
// neither the host page nor its cookies.
func renderFrame(w io.Writer, sc *diagram.Scene, opts Options, title string) error {
	var doc bytes.Buffer
	inner := opts
	inner.Mode = ModePage
	inner.PageTitle = title
	inner.Height = 0 // the page fills the frame
	if err := Render(&doc, sc, inner); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, `<iframe class="pgd-frame" title="%s" sandbox="allow-scripts" allowfullscreen loading="lazy" `+
		`style="display:block;width:100%%;height:%dpx;border:1px solid %s;border-radius:6px" srcdoc="%s"></iframe>`+"\n",
		template.HTMLEscapeString(title), opts.Height, sc.Theme.PanelBorder.Hex(), template.HTMLEscapeString(doc.String()))
	if err != nil {
		return fmt.Errorf("html: write: %w", err)
	}
	return nil
}

// hoverCSS returns the fallback for hosts that strip scripts: for every
// relation, a rule that dims what is not connected to it while it is
// hovered, as the script does. The script removes the pgd-nojs class that
// enables these rules.
func hoverCSS(sc *diagram.Scene) string {
	byID := make(map[string]int, len(sc.Boxes))
	for i := range sc.Boxes {
		byID[sc.Boxes[i].ID] = i
	}
	keep := make([][]string, len(sc.Boxes))
	for i := range sc.Boxes {
		keep[i] = []string{relSel(i)}
	}
	for i := range sc.Edges {
		e := &sc.Edges[i]
		sel := `[id="` + e.ID + `"],[data-edge="` + e.ID + `"]`
		keep[e.From] = append(keep[e.From], sel, relSel(e.To))
		if e.To != e.From {
			keep[e.To] = append(keep[e.To], sel, relSel(e.From))
		}
	}
	// Collapsed references join a table to the one its notes name.
	for i := range sc.Boxes {
		for _, r := range sc.Boxes[i].Rows {
			if t, ok := byID[r.RefTarget]; ok && r.RefTarget != "" && t != i {
				keep[i] = append(keep[i], relSel(t))
				keep[t] = append(keep[t], relSel(i))
			}
		}
	}
	var b strings.Builder
	for i, k := range keep {
		b.WriteString("#R.pgd-nojs:has(.rel" + relSel(i) + ":hover) :is(.rel,.fk,.dep,.lbl):not(")
		b.WriteString(strings.Join(k, ","))
		b.WriteString("){opacity:.12}\n")
	}
	return b.String()
}

func relSel(i int) string { return `[data-i="` + strconv.Itoa(i) + `"]` }

func vars(t theme.Theme, height int) string {
	var b strings.Builder
	b.WriteString("#R{--pgd-h:" + strconv.Itoa(height) + "px;")
	for _, kv := range []struct {
		k string
		c theme.Color
	}{
		{"bg", t.Background}, {"fg", t.Text}, {"muted", t.Tag}, {"panel", t.Panel},
		{"line", t.PanelBorder}, {"accent", t.Accent}, {"type", t.TypeText},
	} {
		b.WriteString("--" + kv.k + ":" + kv.c.Hex() + ";")
	}
	// Colours of what recent migrations changed, as code review tools
	// colour a diff.
	if t.Dark {
		b.WriteString("--add:#3fb950;--chg:#d29922;--ren:#58a6ff;--del:#f85149;")
	} else {
		b.WriteString("--add:#1a7f37;--chg:#bf8700;--ren:#0969da;--del:#cf222e;")
	}
	if t.Dark {
		b.WriteString("color-scheme:dark;")
	} else {
		b.WriteString("color-scheme:light;")
	}
	b.WriteString("}\n")
	return b.String()
}

func stats(sc *diagram.Scene) string {
	fks, deps := 0, 0
	for i := range sc.Edges {
		if sc.Edges[i].Kind == diagram.EdgeDep {
			deps++
		} else {
			fks++
		}
	}
	s := plural(len(sc.Boxes), "relation") + " · " + plural(fks, "reference")
	notes := 0
	for i := range sc.Boxes {
		notes += sc.Boxes[i].RefCount
	}
	if notes > 0 {
		s += " (+" + strconv.Itoa(notes) + " as notes)"
	}
	if deps > 0 {
		s += " · " + plural(deps, "view dependency")
	}
	return s
}

func plural(n int, word string) string {
	if n != 1 {
		if strings.HasSuffix(word, "y") {
			word = strings.TrimSuffix(word, "y") + "ies"
		} else {
			word += "s"
		}
	}
	return strconv.Itoa(n) + " " + word
}

// The JSON the page script reads. Short keys keep large diagrams small.
type jsonData struct {
	W     float64    `json:"w"`
	H     float64    `json:"h"`
	Rels  []jsonRel  `json:"rels"`
	Edges []jsonEdge `json:"edges"`
	Migs  []jsonMig  `json:"migs,omitempty"`
}

// jsonMig is a migration of the history, oldest first.
type jsonMig struct {
	Version string       `json:"v,omitempty"`
	Name    string       `json:"n"`
	File    string       `json:"f"`
	Changes []jsonChange `json:"c,omitempty"`
}

// jsonChange is a change of a migration with the scene elements it is
// about today, found by following later renames: the box, the column row,
// the edge of a foreign key, the row of an index, the rows typed by an
// enum. They are absent when the object is gone or not drawn.
type jsonChange struct {
	Op     string   `json:"o"`
	Object string   `json:"k"`
	Rel    string   `json:"r,omitempty"`
	Name   string   `json:"n,omitempty"`
	Old    string   `json:"w,omitempty"`
	Detail string   `json:"d,omitempty"`
	Box    *int     `json:"b,omitempty"`
	Row    *int     `json:"row,omitempty"`
	Edge   *int     `json:"e,omitempty"`
	Index  *int     `json:"ix,omitempty"`
	Cells  [][2]int `json:"cells,omitempty"`
}

type jsonRel struct {
	ID      string      `json:"id"`
	Kind    string      `json:"kind"`
	Comment string      `json:"comment,omitempty"`
	PartOf  string      `json:"partOf,omitempty"`
	X       float64     `json:"x"`
	Y       float64     `json:"y"`
	W       float64     `json:"w"`
	H       float64     `json:"h"`
	HH      float64     `json:"hh"`
	Hidden  int         `json:"hidden,omitempty"`
	Refs    int         `json:"refs,omitempty"`
	Rows    []jsonRow   `json:"rows,omitempty"`
	Indexes []jsonIndex `json:"ix,omitempty"`
}

type jsonRow struct {
	Name     string   `json:"n"`
	Type     string   `json:"t"`
	NotNull  bool     `json:"nn,omitempty"`
	Default  string   `json:"d,omitempty"`
	Generate string   `json:"g,omitempty"`
	Comment  string   `json:"c,omitempty"`
	Enum     []string `json:"e,omitempty"`
	Keys     string   `json:"k,omitempty"`
	Ref      string   `json:"rf,omitempty"`
	Y        float64  `json:"y"`
	H        float64  `json:"h"`
}

type jsonIndex struct {
	Name string  `json:"n"`
	Def  string  `json:"d"`
	Y    float64 `json:"y"`
	H    float64 `json:"h"`
}

type jsonEdge struct {
	ID       string   `json:"id"`
	Kind     string   `json:"k"`
	From     int      `json:"f"`
	To       int      `json:"t"`
	Name     string   `json:"n,omitempty"`
	Cols     []string `json:"c,omitempty"`
	RefCols  []string `json:"r,omitempty"`
	OnDelete string   `json:"od,omitempty"`
	OnUpdate string   `json:"ou,omitempty"`
	Nullable bool     `json:"nl,omitempty"`
}

func pageData(sc *diagram.Scene) jsonData {
	d := jsonData{W: sc.Width, H: sc.Height, Rels: make([]jsonRel, len(sc.Boxes)), Edges: make([]jsonEdge, len(sc.Edges))}
	for i := range sc.Boxes {
		b := &sc.Boxes[i]
		r := jsonRel{ID: b.ID, Kind: b.Kind.String(), Comment: b.Comment, PartOf: b.PartitionOf,
			X: b.X, Y: b.Y, W: b.W, H: b.H, HH: b.HeaderH, Hidden: b.HiddenColumns, Refs: b.RefCount}
		for _, row := range b.Rows {
			var keys []string
			for _, m := range row.Markers {
				keys = append(keys, m.S)
			}
			r.Rows = append(r.Rows, jsonRow{Name: row.Name, Type: row.Type, NotNull: row.NotNull, Default: row.Default,
				Generate: row.Generate, Comment: row.Comment, Enum: row.Enum, Keys: strings.Join(keys, " "), Ref: row.RefTarget, Y: row.Y, H: row.H})
		}
		for _, ix := range b.Indexes {
			r.Indexes = append(r.Indexes, jsonIndex{Name: ix.Name, Def: ix.Definition, Y: ix.Y, H: ix.H})
		}
		d.Rels[i] = r
	}
	for i := range sc.Edges {
		e := &sc.Edges[i]
		d.Edges[i] = jsonEdge{ID: e.ID, Kind: e.Kind.Class(), From: e.From, To: e.To, Name: e.Name,
			Cols: e.Columns, RefCols: e.RefColumns, OnDelete: e.OnDelete, OnUpdate: e.OnUpdate, Nullable: e.Nullable}
	}
	d.Migs = historyData(sc)
	return d
}

// legend returns the legend items for what the scene contains.
func legend(sc *diagram.Scene) string {
	ends := map[diagram.End]bool{}
	hasDep, hasView, hasNull, hasRef := false, false, false, false
	seen := map[string]bool{}
	for i := range sc.Edges {
		e := &sc.Edges[i]
		ends[e.FromEnd], ends[e.ToEnd] = true, true
		if e.Kind == diagram.EdgeDep {
			hasDep = true
		}
	}
	for i := range sc.Boxes {
		b := &sc.Boxes[i]
		if b.Kind.IsView() {
			hasView = true
		}
		for _, r := range b.Rows {
			if r.TypeText != nil && r.TypeText.Role == diagram.RoleNull {
				hasNull = true
			}
			if r.RefText != nil {
				hasRef = true
			}
			for _, m := range r.Markers {
				seen[m.S] = true
			}
		}
	}
	th := sc.Theme
	var b strings.Builder
	item := func(icon, text string) {
		b.WriteString(`<div class="pgd-li">` + icon + `<span>` + template.HTMLEscapeString(text) + `</span></div>`)
	}
	names := map[string]string{"PK": "primary key", "FK": "foreign key", "UQ": "unique", "IX": "indexed"}
	roles := map[string]diagram.Role{"PK": diagram.RolePK, "FK": diagram.RoleFK, "UQ": diagram.RoleUQ, "IX": diagram.RoleIX}
	for _, m := range []string{"PK", "FK", "UQ", "IX"} {
		if seen[m] {
			c := sc.Style(roles[m]).Color.Hex()
			item(`<b class="pgd-mk" style="color:`+c+`">`+m+`</b>`, names[m])
		}
	}
	if hasNull {
		item(`<b class="pgd-mk pgd-null">int?</b>`, "nullable")
	}
	endNames := []struct {
		e    diagram.End
		text string
	}{
		{diagram.EndMany, "many"},
		{diagram.EndOne, "exactly one"},
		{diagram.EndZeroOrOne, "zero or one"},
		{diagram.EndArrow, "references"},
	}
	for _, en := range endNames {
		if ends[en.e] {
			item(lineIcon(th.Edge, nil, en.e, th.Background), en.text)
		}
	}
	if hasDep {
		item(lineIcon(th.DepEdge, th.DepDash, diagram.EndNone, th.Background), "view depends on")
	}
	if hasRef {
		c := sc.Style(diagram.RoleRef).Color.Hex()
		item(`<b class="pgd-mk pgd-ref" style="color:`+c+`">→ t</b>`, "refers to t (no edge)")
		for i := range sc.Boxes {
			if n := sc.Boxes[i].RefNote; n != nil {
				// The header note of the first collapsed relation, e.g. "← 57".
				glyph, _, _ := strings.Cut(n.S, " ")
				item(`<b class="pgd-mk pgd-ref" style="color:`+sc.Style(n.Role).Color.Hex()+`">`+
					template.HTMLEscapeString(glyph)+` n</b>`, "n such notes refer here")
				break
			}
		}
	}
	if hasView {
		item(`<svg class="pgd-ic" width="36" height="16" viewBox="0 0 36 16"><rect x="4.5" y="2.5" width="27" height="11" rx="2" fill="none" stroke="`+
			th.ViewBorder.Hex()+`" stroke-dasharray="3 2"/></svg>`, "view")
	}
	return b.String()
}

// lineIcon draws a short edge ending at a box side at the right.
func lineIcon(c theme.Color, dash []float64, e diagram.End, bg theme.Color) string {
	var b strings.Builder
	col := c.Hex()
	b.WriteString(`<svg class="pgd-ic" width="36" height="16" viewBox="0 0 36 16">`)
	b.WriteString(`<path d="M2 8H32" stroke="` + col + `" stroke-width="1.1" fill="none"`)
	if len(dash) > 0 {
		b.WriteString(` stroke-dasharray="4 3"`)
	}
	b.WriteString(`/>`)
	if e != diagram.EndNone {
		b.WriteString(`<path d="M32.5 2V14" stroke="` + col + `" stroke-width="1.1"/>`)
	}
	g := diagram.EndGlyph(e, layout.Point{X: 32, Y: 8}, -1)
	for _, l := range g.Lines {
		b.WriteString(`<path d="` + poly(l) + `" stroke="` + col + `" stroke-width="1.1" fill="none"/>`)
	}
	for _, d := range g.Dots {
		fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="%s" stroke="%s" stroke-width="1.1"/>`, d.C.X, d.C.Y, d.R, bg.Hex(), col)
	}
	for _, f := range g.Fills {
		b.WriteString(`<path d="` + poly(f) + `Z" fill="` + col + `"/>`)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func poly(pts []layout.Point) string {
	var b strings.Builder
	for i, p := range pts {
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(strconv.FormatFloat(p.X, 'f', -1, 64) + " " + strconv.FormatFloat(p.Y, 'f', -1, 64))
	}
	return b.String()
}
