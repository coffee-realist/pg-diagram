// Package diagram turns a schema into a Scene: boxes with measured text and
// ports go to the layout engine, and its result becomes final geometry that
// the renderers draw as it is.
package diagram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/fonts"
	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

// Limits of text widths inside boxes; longer texts are truncated with "…"
// and stay complete in tooltips.
const (
	maxHeaderW = 380
	maxNameW   = 240
	maxTypeW   = 190
	maxIndexW  = 340 // the index section widens a box up to this much
	markerSep  = 3   // between two key markers of one row
	tagGap     = 10  // between the header name and the kind tag
	labelPadX  = 2   // halo around label text
	labelPadY  = 1
	fallbackK  = 1.08 // width factor for substitute fonts
)

// ErrNilSchema is returned by Build for a nil schema.
var ErrNilSchema = errors.New("diagram: nil schema")

// builder carries the state of one Build call.
type builder struct {
	opts   Options
	th     theme.Theme
	styles [roleCount]TextStyle
	widthK float64
}

// Build measures every relation of s, lays the boxes out and returns the
// finished scene. It returns ctx.Err() when ctx is cancelled.
func Build(ctx context.Context, s *schema.Schema, opts Options) (*Scene, error) {
	if s == nil {
		return nil, ErrNilSchema
	}
	opts = opts.withDefaults()
	if err := opts.validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := &builder{opts: opts, th: opts.Theme.Clone(), widthK: 1}
	if opts.FallbackFonts {
		b.widthK = fallbackK
	}
	b.initStyles()

	schemaIdx := schemaIndexes(s)
	boxes := make([]Box, len(s.Relations))
	nodes := make([]layout.Node, len(s.Relations))
	byName := make(map[schema.Name]int, len(s.Relations))
	for i, r := range s.Relations {
		byName[r.Name] = i
	}
	col, err := collapse(s, byName, opts)
	if err != nil {
		return nil, err
	}
	for i, r := range s.Relations {
		box, node := b.box(s, r, schemaIdx[r.Name.Schema], col.notes[i], col.counts[i])
		boxes[i], nodes[i] = box, node
	}

	edges, gedges := b.edges(s, boxes, byName, col)

	lopts := opts.Layout
	reach := 0.0
	for _, e := range edges {
		reach = max(reach, e.FromEnd.Reach(), e.ToEnd.Reach())
	}
	if reach > 0 {
		lopts.PortStub = max(lopts.PortStub, reach+6)
	}
	res, err := layout.Layout(ctx, layout.Graph{Nodes: nodes, Edges: gedges}, lopts)
	if err != nil {
		return nil, fmt.Errorf("diagram: layout: %w", err)
	}

	sc := &Scene{
		Theme:         b.th,
		Styles:        b.styles,
		FallbackFonts: opts.FallbackFonts,
		Stats:         res.Stats,
		Migrations:    s.Migrations,
	}
	ox, oy := b.th.Margin, b.th.Margin
	if t := strings.TrimSpace(opts.Title); t != "" {
		st := b.styles[RoleTitle]
		m := fonts.MetricsOf(st.Font, st.Size)
		sc.Title = &Text{X: ox, Y: oy + m.CapHeight, S: t, Role: RoleTitle, W: b.measure(RoleTitle, t)}
		oy += m.CapHeight + st.Size
	}
	for i := range boxes {
		p := res.Nodes[i]
		boxes[i].translate(p.X+ox, p.Y+oy)
	}
	parentEnds := mergedEnds(edges, res.Edges)
	for i := range edges {
		b.place(&edges[i], res.Edges[i], parentEnds[i], ox, oy)
	}
	sc.Boxes, sc.Edges = boxes, edges
	for i := range boxes {
		if col.hub[i] {
			sc.Collapsed = append(sc.Collapsed, boxes[i].ID)
		}
	}
	sc.Width = res.Width + 2*ox
	sc.Height = res.Height + oy + b.th.Margin
	if sc.Title != nil {
		sc.Width = max(sc.Width, sc.Title.W+2*ox)
	}
	return sc, nil
}

func (b *builder) initStyles() {
	t := b.th
	set := func(r Role, f fonts.Face, size float64, c theme.Color) {
		b.styles[r] = TextStyle{Font: f, Size: size, Color: c}
	}
	set(RoleTitle, fonts.Bold, t.TitleSize, t.Title)
	set(RoleHeader, fonts.Bold, t.HeaderSize, t.HeaderText)
	set(RoleTag, fonts.Regular, t.TagSize, t.Tag)
	set(RoleColumn, fonts.Regular, t.ColumnSize, t.Text)
	set(RoleType, fonts.Mono, t.TypeSize, t.TypeText)
	set(RoleNull, fonts.Mono, t.TypeSize, t.NullText)
	set(RolePK, fonts.Bold, t.MarkerSize, t.MarkerPK)
	set(RoleFK, fonts.Bold, t.MarkerSize, t.MarkerFK)
	set(RoleUQ, fonts.Bold, t.MarkerSize, t.MarkerUQ)
	set(RoleIX, fonts.Bold, t.MarkerSize, t.MarkerIX)
	set(RoleIndexName, fonts.Regular, t.IndexSize, t.IndexText)
	set(RoleIndexDef, fonts.Mono, t.IndexSize, t.IndexText)
	set(RoleLabel, fonts.Regular, t.LabelSize, t.LabelText)
	set(RoleNote, fonts.Regular, t.LabelSize, t.NullText)
	set(RoleRef, fonts.Regular, t.TagSize, t.Tag)
}

func (b *builder) measure(r Role, s string) float64 {
	st := b.styles[r]
	return fonts.Measure(st.Font, st.Size, s) * b.widthK
}

// text returns a Text of role r, truncated to maxW (when > 0), and whether
// it was truncated.
func (b *builder) text(r Role, s string, maxW float64) (Text, bool) {
	st := b.styles[r]
	cut := false
	if maxW > 0 {
		s, cut = fonts.Truncate(st.Font, st.Size, s, maxW/b.widthK)
	}
	return Text{S: s, Role: r, W: b.measure(r, s)}, cut
}

// baseline returns the baseline that centres capitals of role r on midY.
func (b *builder) baseline(r Role, midY float64) float64 {
	st := b.styles[r]
	return midY + fonts.MetricsOf(st.Font, st.Size).CapHeight/2
}

// schemaIndexes numbers the schemas of s in sorted order, so palette
// colours are stable for a set of schemas and never collide below the
// palette size.
func schemaIndexes(s *schema.Schema) map[string]int {
	var names []string
	for _, r := range s.Relations {
		if !slices.Contains(names, r.Name.Schema) {
			names = append(names, r.Name.Schema)
		}
	}
	slices.Sort(names)
	m := make(map[string]int, len(names))
	for i, n := range names {
		m[n] = i
	}
	return m
}

// kindTag returns the header tag of a relation, or "".
func kindTag(r *schema.Relation) string {
	switch {
	case r.Kind == schema.KindView:
		return "VIEW"
	case r.Kind == schema.KindMaterializedView:
		return "MAT. VIEW"
	case r.Kind == schema.KindPartitionedTable:
		return "PARTITIONED"
	case r.Kind == schema.KindForeignTable:
		return "FOREIGN"
	case r.PartitionOf != nil:
		return "PARTITION"
	default:
		return ""
	}
}

// visible reports whether a column is listed under the column mode.
func (b *builder) visible(r *schema.Relation, col string, referenced map[string]bool) bool {
	switch b.opts.Columns {
	case ColumnsNone:
		return false
	case ColumnsKeys:
		if r.IsPrimaryKey(col) || r.IsForeignKey(col) || r.IsUnique(col) || referenced[col] {
			return true
		}
		for _, u := range r.Uniques {
			if slices.Contains(u.Columns, col) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// referencedColumns returns the columns of r that foreign keys of s point to.
func referencedColumns(s *schema.Schema, r *schema.Relation) map[string]bool {
	m := map[string]bool{}
	for _, o := range s.Relations {
		for _, fk := range o.ForeignKeys {
			if fk.RefTable == r.Name {
				for _, c := range fk.RefColumns {
					m[c] = true
				}
			}
		}
	}
	return m
}

// box measures relation r and returns its box in coordinates relative to
// the box's top-left corner, with the layout node. notes maps columns to the
// collapsed relations their foreign keys point to; refCount is the number of
// collapsed foreign keys into r.
func (b *builder) box(s *schema.Schema, r *schema.Relation, schemaIdx int, notes map[string][]int, refCount int) (Box, layout.Node) {
	t := b.th
	view := r.Kind.IsView()
	box := Box{
		ID:      r.Name.String(),
		Name:    r.Name.Display(),
		Schema:  r.Name.Schema,
		Kind:    r.Kind,
		Comment: r.Comment,
		HeaderH: t.HeaderHeight,
		Fill:    t.BoxFill,
		Border:  t.Border,
	}
	if r.PartitionOf != nil {
		box.PartitionOf = r.PartitionOf.String()
	}
	box.HeaderFill = t.HeaderFor(schemaIdx, view)
	if view {
		box.Fill = t.ViewFill
		box.Border = t.ViewBorder
		box.Dash = slices.Clone(t.ViewDash)
	}

	// Header.
	box.Header, _ = b.text(RoleHeader, box.Name, maxHeaderW)
	headerW := t.PadX + box.Header.W + t.PadX
	if tag := kindTag(r); tag != "" {
		tt, _ := b.text(RoleTag, tag, 0)
		box.Tag = &tt
		headerW += tagGap + tt.W
	}
	if refCount > 0 {
		box.RefCount = refCount
		nt, _ := b.text(RoleTag, refArrow+" "+strconv.Itoa(refCount), 0)
		box.RefNote = &nt
		headerW += tagGap + nt.W
	}

	// Rows.
	referenced := referencedColumns(s, r)
	var gutterW, nameW, typeW float64
	for ci, c := range r.Columns {
		if !b.visible(r, c.Name, referenced) {
			box.HiddenColumns++
			continue
		}
		row := Row{
			Column:   ci,
			Name:     c.Name,
			Type:     c.Type,
			NotNull:  c.NotNull,
			Default:  c.Default,
			Generate: c.Generated,
			Comment:  c.Comment,
			Enum:     slices.Clone(s.EnumLabels(c.Type)),
			PK:       r.IsPrimaryKey(c.Name),
			FK:       r.IsForeignKey(c.Name),
		}
		row.UQ = !row.PK && r.IsUnique(c.Name)
		row.IX = b.opts.Indexes == IndexesMarks && !row.PK && !row.UQ && r.IsIndexed(c.Name)
		w := 0.0
		for _, m := range rowMarkers(row) {
			mt, _ := b.text(m.role, m.s, 0)
			if len(row.Markers) > 0 {
				w += markerSep
			}
			w += mt.W
			row.Markers = append(row.Markers, mt)
		}
		gutterW = max(gutterW, w)
		row.NameText, _ = b.text(RoleColumn, c.Name, maxNameW)
		nameW = max(nameW, row.NameText.W)
		if targets := notes[c.Name]; len(targets) > 0 {
			rt, _ := b.text(RoleRef, refNote(s, targets), maxNameW)
			row.RefText = &rt
			row.RefTarget = s.Relations[targets[0]].Name.String()
			nameW = max(nameW, row.NameText.W+refGap+rt.W)
		}
		if b.opts.Types && c.Type != "" {
			ts, role := shortType(c.Type), RoleType
			// View columns are always nullable in the catalog: marking
			// them says nothing.
			if !c.NotNull && !view {
				ts, role = ts+"?", RoleNull
			}
			tt, _ := b.text(role, ts, maxTypeW)
			row.TypeText = &tt
			typeW = max(typeW, tt.W)
		}
		box.Rows = append(box.Rows, row)
	}
	if box.HiddenColumns > 0 && b.opts.Columns == ColumnsKeys {
		n := box.HiddenColumns
		word := "columns"
		if n == 1 {
			word = "column"
		}
		mt, _ := b.text(RoleNote, "+"+strconv.Itoa(n)+" more "+word, 0)
		box.More = &mt
		nameW = max(nameW, mt.W)
	}
	if gutterW > 0 {
		gutterW += t.MarkerGap
	}
	contentW := t.PadX + gutterW + nameW + t.PadX
	if typeW > 0 {
		contentW += t.ColumnGap + typeW
	}

	// Indexes.
	type ixText struct {
		ix    schema.Index
		name  string
		def   string
		fullW float64
	}
	var ixs []ixText
	if b.opts.Indexes == IndexesSection {
		for _, ix := range r.Indexes {
			def := ix.Definition()
			fullW := b.measure(RoleIndexName, ix.Name+"  ") + b.measure(RoleIndexDef, def)
			ixs = append(ixs, ixText{ix: ix, name: ix.Name, def: def, fullW: fullW})
		}
	}
	w := max(headerW, contentW)
	for _, it := range ixs {
		w = max(w, min(it.fullW+2*t.PadX, maxIndexW))
	}
	w = ceilHalf(w)
	box.W = w

	// Vertical placement, relative to the box.
	headMid := t.HeaderHeight / 2
	box.Header.X, box.Header.Y = t.PadX, b.baseline(RoleHeader, headMid)
	tagX := w - t.PadX
	if box.Tag != nil {
		box.Tag.X, box.Tag.Y, box.Tag.Anchor = tagX, b.baseline(RoleTag, headMid), AnchorEnd
		tagX -= box.Tag.W + tagGap
	}
	if box.RefNote != nil {
		box.RefNote.X, box.RefNote.Y, box.RefNote.Anchor = tagX, b.baseline(RoleTag, headMid), AnchorEnd
	}
	ports := []layout.Port{{Y: headMid}}
	y := t.HeaderHeight
	nRows := len(box.Rows)
	if box.More != nil {
		nRows++
	}
	if nRows > 0 {
		y += t.RowPad
	}
	typeX := w - t.PadX - typeW
	nameX := t.PadX + gutterW
	for i := range box.Rows {
		row := &box.Rows[i]
		row.Y, row.H = y, t.RowHeight
		mid := y + t.RowHeight/2
		x := t.PadX
		for k := range row.Markers {
			m := &row.Markers[k]
			m.X, m.Y = x, b.baseline(m.Role, mid)
			x += m.W + markerSep
		}
		row.NameText.X, row.NameText.Y = nameX, b.baseline(RoleColumn, mid)
		if row.RefText != nil {
			// On the name's baseline: the note reads as a smaller
			// continuation of the name.
			row.RefText.X, row.RefText.Y = nameX+row.NameText.W+refGap, row.NameText.Y
		}
		if row.TypeText != nil {
			row.TypeText.X, row.TypeText.Y = typeX, b.baseline(row.TypeText.Role, mid)
		}
		ports = append(ports, layout.Port{Y: mid})
		y += t.RowHeight
	}
	if box.More != nil {
		box.More.X, box.More.Y = nameX, b.baseline(RoleNote, y+t.RowHeight/2)
		y += t.RowHeight
	}
	if nRows > 0 {
		y += t.RowPad
	}
	if len(ixs) > 0 {
		box.IndexRule = y
		y += t.RowPad
		avail := w - 2*t.PadX
		sep := b.measure(RoleIndexName, "  ")
		for _, it := range ixs {
			ir := IndexRow{Y: y, H: t.RowHeight, Name: it.name, Definition: it.def, Unique: it.ix.Unique}
			mid := y + t.RowHeight/2
			var cut1, cut2 bool
			ir.NameText, cut1 = b.text(RoleIndexName, it.name, avail*0.6)
			ir.DefText, cut2 = b.text(RoleIndexDef, it.def, avail-ir.NameText.W-sep)
			ir.Truncated = cut1 || cut2
			ir.NameText.X, ir.NameText.Y = t.PadX, b.baseline(RoleIndexName, mid)
			ir.DefText.X, ir.DefText.Y = t.PadX+ir.NameText.W+sep, b.baseline(RoleIndexDef, mid)
			box.Indexes = append(box.Indexes, ir)
			y += t.RowHeight
		}
		y += t.RowPad
	}
	box.H = y
	return box, layout.Node{ID: box.ID, Width: box.W, Height: box.H, Ports: ports}
}

type marker struct {
	role Role
	s    string
}

func rowMarkers(r Row) []marker {
	var ms []marker
	if r.PK {
		ms = append(ms, marker{RolePK, "PK"})
	}
	if r.FK {
		ms = append(ms, marker{RoleFK, "FK"})
	}
	if r.UQ {
		ms = append(ms, marker{RoleUQ, "UQ"})
	}
	if r.IX {
		ms = append(ms, marker{RoleIX, "IX"})
	}
	return ms
}

// ceilHalf rounds up to a multiple of 0.5 so boxes sit on crisp pixels.
func ceilHalf(v float64) float64 {
	n := float64(int(v * 2))
	if n < v*2 {
		n++
	}
	return n / 2
}

// portOf returns the port of a column of box, or the header port when the
// column has no row.
func portOf(box *Box, rel *schema.Relation, col string) int {
	ci := rel.Column(col)
	for i, row := range box.Rows {
		if row.Column == ci {
			return i + 1
		}
	}
	return 0
}

// edges builds the foreign key and view dependency edges with their layout
// counterparts.
func (b *builder) edges(s *schema.Schema, boxes []Box, byName map[schema.Name]int, col *collapsing) ([]Edge, []layout.Edge) {
	var edges []Edge
	var gedges []layout.Edge
	add := func(e Edge, ge layout.Edge) {
		e.ID = "e" + strconv.Itoa(len(edges))
		ge.ID = e.ID
		edges = append(edges, e)
		gedges = append(gedges, ge)
	}
	for ci, r := range s.Relations {
		for _, fk := range r.ForeignKeys {
			pi, ok := byName[fk.RefTable]
			if !ok || len(fk.Columns) == 0 || col.collapsed(ci, pi) {
				continue
			}
			parent := s.Relations[pi]
			e := Edge{
				Kind:       EdgeFK,
				From:       ci,
				To:         pi,
				Name:       fk.Name,
				Columns:    slices.Clone(fk.Columns),
				RefColumns: slices.Clone(fk.RefColumns),
				OnDelete:   fk.OnDelete,
				OnUpdate:   fk.OnUpdate,
				Nullable:   fkNullable(r, fk),
				Color:      b.th.Edge,
				Width:      b.th.EdgeWidth,
			}
			e.FromEnd, e.ToEnd = b.ends(r, fk, e.Nullable)
			ge := layout.Edge{
				From:     ci,
				FromPort: portOf(&boxes[ci], r, fk.Columns[0]),
				To:       pi,
				ToPort:   0,
			}
			if len(fk.RefColumns) > 0 {
				ge.ToPort = portOf(&boxes[pi], parent, fk.RefColumns[0])
			}
			if lbl := b.labelText(r.Name.Name, fk); lbl != "" {
				t, cut := b.text(RoleLabel, lbl, b.opts.LabelMaxWidth)
				e.Label = &Label{Text: t, Full: lbl, Truncated: cut}
				st := b.styles[RoleLabel]
				m := fonts.MetricsOf(st.Font, st.Size)
				inset := 0.0
				if e.FromEnd != EndNone {
					inset = e.FromEnd.Reach() + 3
				}
				ge.LabelWidth = inset + t.W + 2*labelPadX
				ge.LabelHeight = min(m.Ascent+m.Descent+2*labelPadY, b.th.RowHeight)
			}
			add(e, ge)
		}
	}
	if b.opts.ViewEdges {
		for vi, r := range s.Relations {
			if !r.Kind.IsView() {
				continue
			}
			for _, dep := range r.DependsOn {
				di, ok := byName[dep]
				if !ok || di == vi {
					continue
				}
				e := Edge{
					Kind:  EdgeDep,
					From:  vi,
					To:    di,
					Color: b.th.DepEdge,
					Width: b.th.EdgeWidth,
					Dash:  slices.Clone(b.th.DepDash),
				}
				add(e, layout.Edge{From: vi, FromPort: 0, To: di, ToPort: 0})
			}
		}
	}
	return edges, gedges
}

// ends returns the markers at the child and parent end of a foreign key.
func (b *builder) ends(child *schema.Relation, fk schema.ForeignKey, nullable bool) (from, to End) {
	switch b.opts.Notation {
	case NotationArrow:
		return EndNone, EndArrow
	case NotationNone:
		return EndNone, EndNone
	}
	from = EndMany
	if uniqueSet(child, fk.Columns) {
		// At most one child row per parent row: a one-to-one link.
		from = EndZeroOrOne
	}
	to = EndOne
	if nullable {
		to = EndZeroOrOne
	}
	return from, to
}

// fkNullable reports whether some column of the foreign key may be NULL.
func fkNullable(r *schema.Relation, fk schema.ForeignKey) bool {
	for _, c := range fk.Columns {
		if i := r.Column(c); i >= 0 && !r.Columns[i].NotNull {
			return true
		}
	}
	return false
}

// uniqueSet reports whether cols are exactly the columns of the primary key,
// a unique constraint or a unique index without predicate.
func uniqueSet(r *schema.Relation, cols []string) bool {
	same := func(xs []string) bool {
		if len(xs) != len(cols) {
			return false
		}
		for _, c := range cols {
			if !slices.Contains(xs, c) {
				return false
			}
		}
		return true
	}
	if len(r.PrimaryKey) > 0 && same(r.PrimaryKey) {
		return true
	}
	for _, u := range r.Uniques {
		if same(u.Columns) {
			return true
		}
	}
	for _, ix := range r.Indexes {
		if ix.Unique && ix.Predicate == "" && same(ix.Columns) {
			return true
		}
	}
	return false
}

func (b *builder) labelText(table string, fk schema.ForeignKey) string {
	cols := strings.Join(fk.Columns, ", ") + " → " + strings.Join(fk.RefColumns, ", ")
	switch b.opts.EdgeLabels {
	case LabelsAuto:
		if fk.Name == "" || isGeneratedFKName(table, fk) {
			return cols
		}
		return fk.Name + ": " + cols
	case LabelsNone:
		return ""
	case LabelsName:
		return fk.Name
	case LabelsColumns:
		return cols
	default:
		if fk.Name == "" {
			return cols
		}
		return fk.Name + ": " + cols
	}
}

// isGeneratedFKName reports whether name is the one PostgreSQL gives an
// unnamed foreign key: "<table>_<col>[_<col>...]_fkey", cut to 63 bytes
// before the suffix and possibly followed by a digit to make it unique.
func isGeneratedFKName(table string, fk schema.ForeignKey) bool {
	name := strings.TrimRight(fk.Name, "0123456789")
	base, ok := strings.CutSuffix(name, "_fkey")
	if !ok {
		return false
	}
	want := table + "_" + strings.Join(fk.Columns, "_")
	return base == want || (len(fk.Name) >= 60 && len(base) > len(table) && strings.HasPrefix(want, base))
}

// mergedEnds returns the marker to draw at the parent end of each edge.
// Edges that end at the same port share the last stretch of line, so they
// must draw the same marker there: their common kind, or a single bar when
// they disagree on optionality.
func mergedEnds(edges []Edge, routes []layout.Route) []End {
	type portKey struct {
		box  int
		x, y float64
	}
	kinds := map[portKey]End{}
	keys := make([]portKey, len(edges))
	for i := range edges {
		pts := routes[i].Points
		if len(pts) == 0 || edges[i].Kind != EdgeFK {
			continue
		}
		p := pts[len(pts)-1]
		k := portKey{edges[i].To, p.X, p.Y}
		keys[i] = k
		e := edges[i].ToEnd
		if prev, ok := kinds[k]; ok && prev != e {
			if (prev == EndOne || prev == EndZeroOrOne || prev == EndBar) && (e == EndOne || e == EndZeroOrOne) {
				e = EndBar
			} else if prev != EndNone {
				e = prev
			}
		}
		kinds[k] = e
	}
	out := make([]End, len(edges))
	for i := range edges {
		out[i] = edges[i].ToEnd
		if len(routes[i].Points) > 0 && edges[i].Kind == EdgeFK {
			out[i] = kinds[keys[i]]
		}
	}
	return out
}

// place copies a route into e, shifted by ox, oy, and computes the end
// markers (toEnd at the parent end) and the label position.
func (b *builder) place(e *Edge, r layout.Route, toEnd End, ox, oy float64) {
	e.Points = make([]layout.Point, len(r.Points))
	for i, p := range r.Points {
		e.Points[i] = layout.Point{X: p.X + ox, Y: p.Y + oy}
	}
	e.FromSide, e.ToSide = r.FromSide, r.ToSide
	if n := len(e.Points); n >= 2 {
		e.Marks.add(EndGlyph(e.FromEnd, e.Points[0], sideDir(r.FromSide)))
		e.Marks.add(EndGlyph(toEnd, e.Points[n-1], sideDir(r.ToSide)))
	}
	if e.Label == nil {
		return
	}
	if r.Label == (layout.Rect{}) {
		e.Label = nil
		return
	}
	lr := layout.Rect{X: r.Label.X + ox, Y: r.Label.Y + oy, W: r.Label.W, H: r.Label.H}
	tw := e.Label.Text.W
	// The label rect starts at the node side; the marker inset is on the
	// node's side of the rect, the text on the far side.
	x := lr.X + labelPadX
	if r.FromSide == layout.SideRight {
		x = lr.X + lr.W - labelPadX - tw
	}
	st := b.styles[RoleLabel]
	m := fonts.MetricsOf(st.Font, st.Size)
	e.Label.Text.X = x
	e.Label.Text.Y = lr.Y + lr.H - labelPadY - m.Descent
	e.Label.Halo = layout.Rect{X: x - labelPadX, Y: lr.Y, W: tw + 2*labelPadX, H: lr.H}
}

func sideDir(s layout.Side) float64 {
	if s == layout.SideLeft {
		return -1
	}
	return 1
}

// translate moves a box built at the origin to x, y.
func (b *Box) translate(x, y float64) {
	b.X, b.Y = x, y
	mv := func(t *Text) {
		t.X += x
		t.Y += y
	}
	mv(&b.Header)
	if b.Tag != nil {
		mv(b.Tag)
	}
	if b.RefNote != nil {
		mv(b.RefNote)
	}
	if b.More != nil {
		mv(b.More)
	}
	for i := range b.Rows {
		r := &b.Rows[i]
		r.Y += y
		for k := range r.Markers {
			mv(&r.Markers[k])
		}
		mv(&r.NameText)
		if r.TypeText != nil {
			mv(r.TypeText)
		}
		if r.RefText != nil {
			mv(r.RefText)
		}
	}
	if b.IndexRule > 0 {
		b.IndexRule += y
	}
	for i := range b.Indexes {
		ir := &b.Indexes[i]
		ir.Y += y
		mv(&ir.NameText)
		mv(&ir.DefText)
	}
}
