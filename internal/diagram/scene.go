package diagram

import (
	"github.com/coffee-realist/pg-diagram/internal/fonts"
	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

// Scene is a finished drawing: every box, text and route has its final
// position and colour. Renderers draw it as it is; they never measure text
// or move anything. Coordinates are CSS pixels, X to the right, Y down.
type Scene struct {
	Width, Height float64
	Theme         theme.Theme
	// Styles maps a Role to the font, size and colour of its texts.
	Styles [roleCount]TextStyle
	// Title is nil when the diagram has no title.
	Title *Text
	Boxes []Box
	Edges []Edge
	// FallbackFonts is true when Build widened text for substitute fonts.
	FallbackFonts bool
	Stats         layout.Stats
	// Collapsed lists the IDs of the relations whose incoming foreign keys
	// are drawn as column notes instead of edges (Options.CollapseRefs and
	// CollapseThreshold), in the order of Boxes.
	Collapsed []string
	// Migrations is the history of the schema (schema.Schema.Migrations),
	// for renderers that show what recent migrations changed.
	Migrations []schema.Migration
}

// Style returns the style of texts with role r.
func (sc *Scene) Style(r Role) TextStyle {
	if r < 0 || int(r) >= len(sc.Styles) {
		return sc.Styles[RoleColumn]
	}
	return sc.Styles[r]
}

// Role says what a text is; renderers map it to a style and SVG to a class.
type Role int

// Text roles.
const (
	RoleTitle Role = iota
	RoleHeader
	RoleTag
	RoleColumn
	RoleType
	RoleNull // nullable column types
	RolePK
	RoleFK
	RoleUQ
	RoleIX
	RoleIndexName
	RoleIndexDef
	RoleLabel
	RoleNote // the "+3 more columns" note
	RoleRef  // a collapsed reference after a column name: "→ users"
	roleCount
)

var roleClasses = [roleCount]string{
	"t-title", "t-head", "t-tag", "t-col", "t-type", "t-null",
	"t-pk", "t-fk", "t-uq", "t-ix", "t-ixname", "t-ixdef", "t-lbl", "t-note",
	"t-ref",
}

// Roles lists every role.
func Roles() []Role {
	rs := make([]Role, roleCount)
	for i := range rs {
		rs[i] = Role(i)
	}
	return rs
}

// Class returns a stable CSS class name for the role, e.g. "t-pk".
func (r Role) Class() string {
	if r < 0 || r >= roleCount {
		return "t-col"
	}
	return roleClasses[r]
}

// TextStyle is how texts of one role look.
type TextStyle struct {
	Font  fonts.Face
	Size  float64
	Color theme.Color
}

// Anchor is the horizontal alignment of a text at its X.
type Anchor int

// Anchors.
const (
	AnchorStart Anchor = iota
	AnchorMiddle
	AnchorEnd
)

// Text is one line of text. X, Y is the anchor point on the baseline.
type Text struct {
	X, Y   float64
	Anchor Anchor
	S      string
	Role   Role
	// W is the measured width of S.
	W float64
}

// Box is a relation.
type Box struct {
	// ID is the qualified name "schema.name"; Name is what the header shows.
	ID      string
	Name    string
	Schema  string
	Kind    schema.Kind
	Comment string
	// PartitionOf is the qualified name of the parent of a partition.
	PartitionOf string

	X, Y, W, H float64
	HeaderH    float64

	Fill       theme.Color
	HeaderFill theme.Color
	Border     theme.Color
	// Dash is the border dash pattern; nil draws a solid border.
	Dash []float64

	Header Text
	// Tag is the kind tag ("VIEW", "PARTITIONED", ...) or nil.
	Tag  *Text
	Rows []Row
	// More notes columns hidden by ColumnsKeys; nil when none are hidden.
	More *Text
	// HiddenColumns counts the columns not listed as rows.
	HiddenColumns int
	// RefCount counts the foreign keys into this relation drawn as column
	// notes instead of edges; RefNote shows it in the header ("← 57") and is
	// nil when RefCount is 0.
	RefCount int
	RefNote  *Text
	// IndexRule is the Y of the line above the index section; 0 when there
	// is no section.
	IndexRule float64
	Indexes   []IndexRow
}

// HasBody reports whether the box has anything under its header.
func (b *Box) HasBody() bool { return b.H > b.HeaderH+0.5 }

// Row is a column of a relation.
type Row struct {
	// Y is the top of the row and H its height.
	Y, H float64
	// Column is the column index in the relation.
	Column   int
	Name     string
	Type     string // as PostgreSQL prints it
	NotNull  bool
	Default  string
	Generate string
	Comment  string
	// Enum holds the labels when the type is an enum.
	Enum []string

	PK, FK, UQ, IX bool

	Markers  []Text
	NameText Text
	// TypeText is nil when types are hidden.
	TypeText *Text
	// RefText notes a foreign key whose edge is not drawn because its
	// target is collapsed ("→ users"); it follows the name. RefTarget is the
	// ID of that target. Both are empty when the row has no such note.
	RefText   *Text
	RefTarget string
}

// IndexRow is an index in the index section.
type IndexRow struct {
	Y, H       float64
	Name       string
	Definition string
	Unique     bool
	NameText   Text
	DefText    Text
	// Truncated reports whether the texts were shortened to fit the box.
	Truncated bool
}

// EdgeKind is the kind of an edge.
type EdgeKind int

// Edge kinds.
const (
	EdgeFK  EdgeKind = iota + 1 // foreign key, child → parent
	EdgeDep                     // view → relation it selects from
)

// Class returns the CSS class of the kind: "fk" or "dep".
func (k EdgeKind) Class() string {
	if k == EdgeDep {
		return "dep"
	}
	return "fk"
}

// End is the marker at one end of an edge.
type End int

// End markers.
const (
	EndNone End = iota
	EndMany
	EndOne
	EndZeroOrOne
	EndArrow
	// EndBar is a single bar: "one" where edges merged into one port
	// disagree on optionality.
	EndBar
)

// Edge is a foreign key or a view dependency.
type Edge struct {
	Kind EdgeKind
	// ID is unique in the scene: "e0", "e1", ...
	ID string
	// From and To index Scene.Boxes: the child (or view) and the parent
	// (or dependency).
	From, To   int
	Name       string
	Columns    []string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
	// Nullable is true when some foreign key column may be NULL.
	Nullable bool

	Points   []layout.Point
	FromSide layout.Side
	ToSide   layout.Side
	Color    theme.Color
	Width    float64
	Dash     []float64

	FromEnd, ToEnd End
	// Marks is the geometry of both end markers.
	Marks Glyph
	// Label is nil when the edge has none.
	Label *Label
}

// Label is the text along an edge with a halo behind it.
type Label struct {
	Halo layout.Rect
	Text Text
	// Full is the untruncated text.
	Full      string
	Truncated bool
}

// Glyph is vector geometry of end markers, stroked with the edge colour.
type Glyph struct {
	// Lines are open polylines.
	Lines [][]layout.Point
	// Dots are circles filled with the background and stroked.
	Dots []Dot
	// Fills are closed polygons filled with the edge colour.
	Fills [][]layout.Point
}

// Dot is a circle.
type Dot struct {
	C layout.Point
	R float64
}

func (g *Glyph) add(o Glyph) {
	g.Lines = append(g.Lines, o.Lines...)
	g.Dots = append(g.Dots, o.Dots...)
	g.Fills = append(g.Fills, o.Fills...)
}

// Marker geometry, in pixels along the stub from the node side.
const (
	footLen    = 10  // crow's foot: from the node side to the junction
	footSpread = 5   // half height of the foot at the node side
	barNear    = 5   // first bar of "one"
	barFar     = 9   // second bar of "one"
	barHalf    = 5   // half height of a bar
	ringAt     = 13  // centre of the ring of "zero or one"
	ringR      = 3.5 // its radius
	arrowLen   = 9
	arrowHalf  = 3.5
)

// Reach returns how far the marker extends from the node side.
func (e End) Reach() float64 {
	switch e {
	case EndMany:
		return footLen
	case EndOne:
		return barFar
	case EndBar:
		return barNear
	case EndZeroOrOne:
		return ringAt + ringR
	case EndArrow:
		return arrowLen
	default:
		return 0
	}
}

// EndGlyph returns the geometry of marker e at point p on a node side; dir
// is +1 when the edge leaves the node to the right and -1 to the left.
func EndGlyph(e End, p layout.Point, dir float64) Glyph {
	at := func(d, dy float64) layout.Point { return layout.Point{X: p.X + dir*d, Y: p.Y + dy} }
	bar := func(d float64) []layout.Point { return []layout.Point{at(d, -barHalf), at(d, barHalf)} }
	switch e {
	case EndMany:
		j := at(footLen, 0)
		return Glyph{Lines: [][]layout.Point{
			{at(0, -footSpread), j, at(0, footSpread)},
		}}
	case EndOne:
		return Glyph{Lines: [][]layout.Point{bar(barNear), bar(barFar)}}
	case EndBar:
		return Glyph{Lines: [][]layout.Point{bar(barNear)}}
	case EndZeroOrOne:
		return Glyph{
			Lines: [][]layout.Point{bar(barNear)},
			Dots:  []Dot{{C: at(ringAt, 0), R: ringR}},
		}
	case EndArrow:
		return Glyph{Fills: [][]layout.Point{
			{p, at(arrowLen, -arrowHalf), at(arrowLen, arrowHalf)},
		}}
	default:
		return Glyph{}
	}
}

// SegKind is the kind of a path segment.
type SegKind int

// Path segment kinds.
const (
	SegMove SegKind = iota
	SegLine
	SegQuad // quadratic Bézier with control point C
)

// Seg is one segment of a path.
type Seg struct {
	Kind SegKind
	P    layout.Point
	C    layout.Point
}

// Path turns an orthogonal polyline into path segments, rounding each bend
// with radius r (no rounding when r <= 0). The radius shrinks where
// segments are too short for it.
func Path(pts []layout.Point, r float64) []Seg {
	if len(pts) == 0 {
		return nil
	}
	segs := make([]Seg, 0, 2*len(pts))
	segs = append(segs, Seg{Kind: SegMove, P: pts[0]})
	for i := 1; i < len(pts); i++ {
		p := pts[i]
		if r <= 0 || i == len(pts)-1 {
			segs = append(segs, Seg{Kind: SegLine, P: p})
			continue
		}
		prev, next := pts[i-1], pts[i+1]
		d1, d2 := dist(prev, p), dist(p, next)
		rr := min(r, d1/2, d2/2)
		if rr < 0.5 {
			segs = append(segs, Seg{Kind: SegLine, P: p})
			continue
		}
		a := toward(p, prev, rr)
		b := toward(p, next, rr)
		segs = append(segs, Seg{Kind: SegLine, P: a}, Seg{Kind: SegQuad, P: b, C: p})
	}
	return segs
}

func dist(a, b layout.Point) float64 {
	dx, dy := a.X-b.X, a.Y-b.Y
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	return dx + dy // orthogonal segments: one of them is zero
}

// toward returns the point at distance d from p in the direction of q.
func toward(p, q layout.Point, d float64) layout.Point {
	l := dist(p, q)
	if l == 0 {
		return p
	}
	return layout.Point{X: p.X + (q.X-p.X)*d/l, Y: p.Y + (q.Y-p.Y)*d/l}
}
