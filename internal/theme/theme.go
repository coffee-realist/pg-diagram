// Package theme holds the visual styles of a diagram: colours, font sizes,
// row height, paddings and stroke widths. It knows nothing about schemas or
// output formats.
package theme

import (
	"fmt"
	"slices"
	"strconv"
)

// Color is an sRGB colour with straight (not premultiplied) alpha.
type Color struct{ R, G, B, A uint8 }

// RGBA implements color.Color.
func (c Color) RGBA() (r, g, b, a uint32) {
	a = uint32(c.A)
	r = uint32(c.R) * a / 255
	g = uint32(c.G) * a / 255
	b = uint32(c.B) * a / 255
	return r * 0x101, g * 0x101, b * 0x101, a * 0x101
}

// Hex returns "#rrggbb" for an opaque colour and "rgba(r,g,b,a)" otherwise,
// both valid in SVG and CSS.
func (c Color) Hex() string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", c.R, c.G, c.B,
		strconv.FormatFloat(float64(c.A)/255, 'f', 3, 64))
}

// IsZero reports whether the colour is fully transparent, used for "none".
func (c Color) IsZero() bool { return c.A == 0 }

// Hex parses "#rgb" or "#rrggbb". It panics on malformed input: it is meant
// for the colour literals of this package.
func Hex(s string) Color {
	c, err := ParseHex(s)
	if err != nil {
		panic(err)
	}
	return c
}

// ParseHex parses "#rgb" or "#rrggbb".
func ParseHex(s string) (Color, error) {
	if len(s) == 4 && s[0] == '#' {
		s = "#" + string([]byte{s[1], s[1], s[2], s[2], s[3], s[3]})
	}
	if len(s) != 7 || s[0] != '#' {
		return Color{}, fmt.Errorf("theme: bad colour %q", s)
	}
	var rgb [3]uint8
	for i := range rgb {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return Color{}, fmt.Errorf("theme: bad colour %q: %w", s, err)
		}
		rgb[i] = uint8(v)
	}
	return Color{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}, nil
}

// Theme is a complete visual style. All sizes are in CSS pixels.
type Theme struct {
	Name string

	// Page.
	Background Color
	Title      Color

	// Boxes.
	BoxFill     Color
	Border      Color
	HeaderFill  Color // used when Palette is empty
	HeaderText  Color
	HeaderRule  Color // line between header and rows
	Text        Color // column names
	TypeText    Color // NOT NULL column types
	NullText    Color // nullable column types and the "?" mark
	Tag         Color // kind tag of views etc. in the header
	IndexText   Color
	RowRule     Color // separator above the index section
	ViewBorder  Color
	ViewFill    Color
	ViewHeader  Color // header fill of views when Palette is empty
	MarkerPK    Color
	MarkerFK    Color
	MarkerUQ    Color
	MarkerIX    Color
	ViewDash    []float64
	BorderWidth float64
	Radius      float64 // corner radius of boxes

	// Palette, when not empty, gives header fills per schema.
	Palette []Color

	// Edges.
	Edge       Color
	DepEdge    Color
	EdgeWidth  float64
	DepDash    []float64
	LabelText  Color
	LabelHalo  Color
	EdgeRadius float64 // corner radius of rounded bends

	// Font sizes.
	TitleSize  float64
	HeaderSize float64
	TagSize    float64
	ColumnSize float64
	TypeSize   float64
	MarkerSize float64
	IndexSize  float64
	LabelSize  float64

	// Geometry.
	HeaderHeight float64
	RowHeight    float64
	RowPad       float64 // space above the first and below the last row
	PadX         float64 // inner horizontal padding of a box
	ColumnGap    float64 // between the name and the type column
	MarkerGap    float64 // between key markers and the name
	Margin       float64 // around the whole drawing

	// UI colours of the interactive page.
	Panel       Color
	PanelBorder Color
	Accent      Color // highlighted edges and search matches
	Dark        bool
}

// HeaderFor returns the header fill of a box of a schema given its index
// among the schemas of the diagram.
func (t Theme) HeaderFor(schemaIndex int, view bool) Color {
	if len(t.Palette) == 0 || schemaIndex < 0 {
		if view {
			return t.ViewHeader
		}
		return t.HeaderFill
	}
	return t.Palette[schemaIndex%len(t.Palette)]
}

// Names returns the names of the built-in themes, the default first.
func Names() []string { return []string{"minimal", "classic", "dark"} }

// Default is the name of the default theme.
const Default = "minimal"

// ByName returns a copy of the named built-in theme.
func ByName(name string) (Theme, error) {
	switch name {
	case "", "minimal":
		return Minimal(), nil
	case "classic":
		return Classic(), nil
	case "dark":
		return Dark(), nil
	default:
		return Theme{}, fmt.Errorf("theme: unknown theme %q (valid: %v)", name, Names())
	}
}

// base returns the geometry and type sizes shared by all themes.
func base() Theme {
	return Theme{
		BorderWidth:  1,
		Radius:       3,
		EdgeWidth:    1.1,
		EdgeRadius:   5,
		ViewDash:     []float64{4, 3},
		DepDash:      []float64{5, 4},
		TitleSize:    20,
		HeaderSize:   12.5,
		TagSize:      8.5,
		ColumnSize:   11.5,
		TypeSize:     10.5,
		MarkerSize:   7.5,
		IndexSize:    10,
		LabelSize:    9.5,
		HeaderHeight: 28,
		RowHeight:    19,
		RowPad:       4,
		PadX:         10,
		ColumnGap:    18,
		MarkerGap:    6,
		Margin:       32,
	}
}

// Minimal is the default style: white page, near-black text, hairline grey
// borders, no fills. Calm and print-friendly.
func Minimal() Theme {
	t := base()
	t.Name = "minimal"
	t.Background = Hex("#ffffff")
	t.Title = Hex("#111827")
	t.BoxFill = Hex("#ffffff")
	t.Border = Hex("#b9bec7")
	t.HeaderFill = Hex("#ffffff")
	t.HeaderText = Hex("#111827")
	t.HeaderRule = Hex("#d5d9df")
	t.Text = Hex("#1f2937")
	t.TypeText = Hex("#4b5563")
	t.NullText = Hex("#9ca3af")
	t.Tag = Hex("#6b7280")
	t.IndexText = Hex("#6b7280")
	t.RowRule = Hex("#e5e7eb")
	t.ViewBorder = Hex("#9aa1ad")
	t.ViewFill = Hex("#ffffff")
	t.ViewHeader = Hex("#f6f7f9")
	t.MarkerPK = Hex("#374151")
	t.MarkerFK = Hex("#6b7280")
	t.MarkerUQ = Hex("#6b7280")
	t.MarkerIX = Hex("#9ca3af")
	t.Edge = Hex("#5b6370")
	t.DepEdge = Hex("#9aa1ad")
	t.LabelText = Hex("#6b7280")
	t.LabelHalo = Hex("#ffffff")
	t.Panel = Hex("#ffffff")
	t.PanelBorder = Hex("#d5d9df")
	t.Accent = Hex("#2563eb")
	return t
}

// Classic adds soft header fills per schema and coloured key markers.
func Classic() Theme {
	t := Minimal()
	t.Name = "classic"
	t.Border = Hex("#a9b0bb")
	t.HeaderRule = Hex("#a9b0bb")
	t.Radius = 4
	t.Palette = []Color{
		Hex("#dbe8f7"), // blue
		Hex("#dff0e3"), // green
		Hex("#f7e6d3"), // sand
		Hex("#ebe1f5"), // violet
		Hex("#f6dde2"), // rose
		Hex("#d8eff0"), // teal
		Hex("#f2efcf"), // olive
		Hex("#e3e6ea"), // grey
	}
	t.MarkerPK = Hex("#b45309")
	t.MarkerFK = Hex("#1d4ed8")
	t.MarkerUQ = Hex("#047857")
	t.MarkerIX = Hex("#7c3aed")
	t.Edge = Hex("#4b5563")
	t.ViewBorder = Hex("#8b93a1")
	return t
}

// Dark is Minimal on a dark page.
func Dark() Theme {
	t := base()
	t.Name = "dark"
	t.Dark = true
	t.Background = Hex("#15181d")
	t.Title = Hex("#e5e7eb")
	t.BoxFill = Hex("#1c2027")
	t.Border = Hex("#454c58")
	t.HeaderFill = Hex("#1c2027")
	t.HeaderText = Hex("#f3f4f6")
	t.HeaderRule = Hex("#3a404b")
	t.Text = Hex("#d6d9de")
	t.TypeText = Hex("#9ea5b0")
	t.NullText = Hex("#6b7380")
	t.Tag = Hex("#8b93a0")
	t.IndexText = Hex("#8b93a0")
	t.RowRule = Hex("#30353e")
	t.ViewBorder = Hex("#5d6573")
	t.ViewFill = Hex("#1c2027")
	t.ViewHeader = Hex("#222731")
	t.MarkerPK = Hex("#d1d5db")
	t.MarkerFK = Hex("#9ca3af")
	t.MarkerUQ = Hex("#9ca3af")
	t.MarkerIX = Hex("#6b7380")
	t.Edge = Hex("#8a929e")
	t.DepEdge = Hex("#5d6573")
	t.LabelText = Hex("#8b93a0")
	t.LabelHalo = Hex("#15181d")
	t.Panel = Hex("#1c2027")
	t.PanelBorder = Hex("#3a404b")
	t.Accent = Hex("#60a5fa")
	return t
}

// Clone returns a deep copy, so callers may modify slices of the copy.
func (t Theme) Clone() Theme {
	t.ViewDash = slices.Clone(t.ViewDash)
	t.DepDash = slices.Clone(t.DepDash)
	t.Palette = slices.Clone(t.Palette)
	return t
}
