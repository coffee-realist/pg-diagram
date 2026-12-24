package diagram

import (
	"fmt"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/layout"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

// ColumnMode selects which columns a box lists.
type ColumnMode int

// Column modes. The zero value means ColumnsAll.
const (
	ColumnsAll  ColumnMode = iota + 1 // every column
	ColumnsKeys                       // primary key, foreign key and unique columns
	ColumnsNone                       // the header only
)

var columnModeNames = []string{"all", "keys", "none"}

// ColumnModeValues lists the valid flag values, the default first.
func ColumnModeValues() []string { return clone(columnModeNames) }

// String returns the flag value of the mode.
func (m ColumnMode) String() string { return enumString(int(m), columnModeNames, "ColumnMode") }

// ParseColumnMode parses a flag value.
func ParseColumnMode(s string) (ColumnMode, error) {
	v, err := parseEnum(s, columnModeNames, "column mode")
	return ColumnMode(v), err
}

// IndexMode selects how indexes are shown.
type IndexMode int

// Index modes. The zero value means IndexesNone.
const (
	IndexesNone    IndexMode = iota + 1 // not shown
	IndexesMarks                        // an "IX" marker on columns that lead an index
	IndexesSection                      // a list of indexes under the columns
)

var indexModeNames = []string{"none", "marks", "section"}

// IndexModeValues lists the valid flag values, the default first.
func IndexModeValues() []string { return clone(indexModeNames) }

// String returns the flag value of the mode.
func (m IndexMode) String() string { return enumString(int(m), indexModeNames, "IndexMode") }

// ParseIndexMode parses a flag value.
func ParseIndexMode(s string) (IndexMode, error) {
	v, err := parseEnum(s, indexModeNames, "index mode")
	return IndexMode(v), err
}

// LabelMode selects the text of foreign key labels.
type LabelMode int

// Label modes. The zero value means LabelsFull.
const (
	LabelsFull    LabelMode = iota + 1 // "fk_name: a, b → x, y"
	LabelsColumns                      // "a, b → x, y"
	LabelsName                         // "fk_name"
	LabelsNone                         // no labels
	LabelsAuto                         // like full, without names PostgreSQL generated ("orders_user_id_fkey")
)

var labelModeNames = []string{"full", "columns", "name", "none", "auto"}

// LabelModeValues lists the valid flag values, the default first.
func LabelModeValues() []string { return clone(labelModeNames) }

// String returns the flag value of the mode.
func (m LabelMode) String() string { return enumString(int(m), labelModeNames, "LabelMode") }

// ParseLabelMode parses a flag value.
func ParseLabelMode(s string) (LabelMode, error) {
	v, err := parseEnum(s, labelModeNames, "edge label mode")
	return LabelMode(v), err
}

// Notation selects the end markers of foreign key edges.
type Notation int

// Notations. The zero value means NotationCrowsFoot.
const (
	NotationCrowsFoot Notation = iota + 1 // many at the child, one or zero-or-one at the parent
	NotationArrow                         // an arrowhead at the parent
	NotationNone                          // plain lines
)

var notationNames = []string{"crowsfoot", "arrow", "none"}

// NotationValues lists the valid flag values, the default first.
func NotationValues() []string { return clone(notationNames) }

// String returns the flag value of the notation.
func (n Notation) String() string { return enumString(int(n), notationNames, "Notation") }

// ParseNotation parses a flag value; "crows-foot" and "crowfoot" are
// accepted too.
func ParseNotation(s string) (Notation, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "crows-foot", "crowfoot", "crows_foot":
		return NotationCrowsFoot, nil
	}
	v, err := parseEnum(s, notationNames, "notation")
	return Notation(v), err
}

// DefaultLabelMaxWidth is the label width used when Options.LabelMaxWidth
// is zero.
const DefaultLabelMaxWidth = 240

// Options control what Build draws. The zero value is valid: every enum
// takes its default, the theme is "minimal", types are hidden.
type Options struct {
	Theme   theme.Theme
	Columns ColumnMode
	// Types shows column types.
	Types   bool
	Indexes IndexMode
	// EdgeLabels selects the text of foreign key labels.
	EdgeLabels LabelMode
	// LabelMaxWidth truncates longer labels with "…"; the full text stays
	// in the scene for tooltips.
	LabelMaxWidth float64
	Notation      Notation
	// ViewEdges draws dashed edges from views to the relations they select
	// from.
	ViewEdges bool
	// Title is drawn above the diagram when not empty.
	Title string
	// FallbackFonts tells Build that text will be rendered without the
	// embedded fonts (SVG without font embedding), so it widens measured
	// text a little to leave room for wider substitute fonts.
	FallbackFonts bool
	// CollapseRefs lists globs of relations whose incoming foreign keys are
	// not drawn as edges: each referencing column gets a note with the target
	// instead ("→ users"). Globs match "schema.name" and the bare name, like
	// schema.Filter globs. Self-references are always drawn.
	CollapseRefs []string
	// CollapseThreshold collapses, in the same way, every relation that
	// foreign keys from more than this many distinct other relations refer
	// to; 0 turns it off. It adds to CollapseRefs.
	CollapseThreshold int
	// Layout tunes the layout engine; the zero value means
	// layout.DefaultOptions. PortStub is raised to fit the end markers.
	Layout layout.Options
}

func (o Options) withDefaults() Options {
	if o.Theme.Name == "" {
		o.Theme = theme.Minimal()
	}
	if o.Columns == 0 {
		o.Columns = ColumnsAll
	}
	if o.Indexes == 0 {
		o.Indexes = IndexesNone
	}
	if o.EdgeLabels == 0 {
		o.EdgeLabels = LabelsFull
	}
	if o.Notation == 0 {
		o.Notation = NotationCrowsFoot
	}
	if o.LabelMaxWidth <= 0 {
		o.LabelMaxWidth = DefaultLabelMaxWidth
	}
	if o.Layout == (layout.Options{}) {
		o.Layout = layout.DefaultOptions()
	}
	return o
}

func (o Options) validate() error {
	checks := []struct {
		name string
		v, n int
	}{
		{"column mode", int(o.Columns), len(columnModeNames)},
		{"index mode", int(o.Indexes), len(indexModeNames)},
		{"edge label mode", int(o.EdgeLabels), len(labelModeNames)},
		{"notation", int(o.Notation), len(notationNames)},
	}
	for _, c := range checks {
		if c.v < 1 || c.v > c.n {
			return fmt.Errorf("diagram: invalid %s %d", c.name, c.v)
		}
	}
	if o.CollapseThreshold < 0 {
		return fmt.Errorf("diagram: negative collapse threshold %d", o.CollapseThreshold)
	}
	return nil
}

func enumString(v int, names []string, typ string) string {
	if v < 1 || v > len(names) {
		return fmt.Sprintf("%s(%d)", typ, v)
	}
	return names[v-1]
}

func parseEnum(s string, names []string, what string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, n := range names {
		if n == s {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("invalid %s %q (valid: %s)", what, s, strings.Join(names, ", "))
}

func clone(xs []string) []string { return append([]string(nil), xs...) }
