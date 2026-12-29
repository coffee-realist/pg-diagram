package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"pgdiagram/internal/diagram"
	"pgdiagram/internal/layout"
	"pgdiagram/internal/render/html"
	"pgdiagram/internal/render/png"
	"pgdiagram/internal/render/svg"
	"pgdiagram/internal/schema"
	"pgdiagram/internal/source"
	"pgdiagram/internal/theme"
)

// format is an output format.
type format string

const (
	formatSVG  format = "svg"
	formatPNG  format = "png"
	formatHTML format = "html"
	// formatEmbed is HTML to paste into an HTML block of a wiki page.
	formatEmbed format = "embed"
)

var formats = []string{string(formatSVG), string(formatPNG), string(formatHTML), string(formatEmbed)}

// embedSuffix names files of formatEmbed: er.embed.html opens in a browser
// as it is and says what it is for.
const embedSuffix = ".embed.html"

var embedModes = []string{"inline", "iframe"}

func parseFormat(s string) (format, error) {
	switch strings.ToLower(s) {
	case "svg":
		return formatSVG, nil
	case "png":
		return formatPNG, nil
	case "html", "htm":
		return formatHTML, nil
	case "embed":
		return formatEmbed, nil
	}
	return "", fmt.Errorf("unknown format %q (want %s)", s, strings.Join(formats, ", "))
}

// renderFlags are the raw flag values of the render command.
type renderFlags struct {
	outputs []string
	format  string
	quiet   bool
	stats   bool

	// what to draw
	schemas           []string
	include, exclude  []string
	focus             []string
	depth             int
	views             bool
	showPartitions    bool
	title             string
	pageTitle         string // HTML page title: --title or the input file name
	columns           string
	types             bool
	indexes           string
	labels            string
	labelMaxWidth     float64
	notation          string
	viewEdges         bool
	collapseRefs      []string
	collapseThreshold int
	themeName         string
	edgeStyle         string
	embedFonts        bool
	embedMode         string
	embedHeight       int
	changes           int
	scale             float64
	aspect            float64
	effort            int
	mergeEdges        bool
	nodeGap, layerGap float64
	edgeSpacing       float64
}

func newRenderCmd(streams IO) *cobra.Command {
	f := renderFlags{}
	cmd := &cobra.Command{
		Use:   "render <schema-file | migrations-dir | ->",
		Short: "Draw a schema as SVG, PNG or interactive HTML",
		Long: `Render reads a schema file (pg_dump --schema-only output, plain DDL, or
catalog JSON from 'pgdiagram query'; '-' reads stdin) and writes a diagram.

A directory is a history of SQL migrations (golang-migrate, goose, Flyway,
dbmate, Prisma, Sqitch and similar layouts), applied in order. The HTML
page then lists the migrations and highlights what the latest ones
changed; --changes says how many it starts with.

The format of each -o file follows its extension (.svg, .png, .html);
-o may be repeated to write several formats from one layout. Without -o
the diagram goes to stdout in --format (svg by default).

A name ending in .embed.html (or --format embed) gets the interactive
diagram as a fragment for an HTML block of a wiki page, such as the
Confluence HTML macro: paste the file's content into the block.`,
		Example: `  pgdiagram render schema.sql -o er.svg
  pgdiagram render schema.sql -o er.html --indexes section
  pgdiagram render schema.sql -o er.png --scale 3 --theme dark
  pgdiagram render schema.sql -o er.embed.html --embed-height 800
  pgdiagram render db/migrations -o er.html --changes 3
  pgdiagram render schema.sql --schema billing --exclude '*_audit' > billing.svg
  pgdiagram render schema.sql -o users.svg --focus auth.users --depth 1 --columns keys`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRender(cmd.Context(), streams, args[0], &f)
		},
	}

	fs := cmd.Flags()
	fs.SortFlags = false
	fs.StringArrayVarP(&f.outputs, "output", "o", nil, "output file; format by extension (.svg, .png, .html, .embed.html); repeatable; '-' is stdout")
	fs.StringVarP(&f.format, "format", "f", "", "output format for stdout or files without a known extension: "+strings.Join(formats, ", "))
	fs.BoolVarP(&f.quiet, "quiet", "q", false, "do not print warnings")
	fs.BoolVar(&f.stats, "stats", false, "print layout statistics to stderr")

	fs.StringArrayVar(&f.schemas, "schema", nil, "draw only these schemas (glob, repeatable)")
	fs.StringArrayVar(&f.include, "include", nil, "draw only relations matching this glob, e.g. 'auth.*' or 'order*' (repeatable)")
	fs.StringArrayVar(&f.exclude, "exclude", nil, "do not draw relations matching this glob (repeatable)")
	fs.StringArrayVar(&f.focus, "focus", nil, "draw only the neighbourhood of relations matching this glob (repeatable)")
	fs.IntVar(&f.depth, "depth", 1, "neighbourhood size for --focus, in references")
	fs.BoolVar(&f.views, "views", true, "draw views and materialized views")
	fs.BoolVar(&f.viewEdges, "view-edges", true, "draw dashed edges from views to the relations they read")
	fs.BoolVar(&f.showPartitions, "partitions", false, "draw partitions as separate tables instead of folding them into their parent")

	fs.StringVar(&f.columns, "columns", "all", "columns to show: "+strings.Join(diagram.ColumnModeValues(), ", "))
	fs.BoolVar(&f.types, "types", true, "show column types")
	fs.StringVar(&f.indexes, "indexes", "none", "indexes: "+strings.Join(diagram.IndexModeValues(), ", "))
	fs.StringVar(&f.labels, "labels", "full", "foreign key labels: "+strings.Join(diagram.LabelModeValues(), ", "))
	fs.Float64Var(&f.labelMaxWidth, "label-max-width", diagram.DefaultLabelMaxWidth, "truncate longer labels, in px (full text stays in tooltips)")
	fs.StringVar(&f.notation, "notation", "crowsfoot", "edge ends: "+strings.Join(diagram.NotationValues(), ", "))
	fs.StringVar(&f.title, "title", "", "title drawn above the diagram")
	fs.StringArrayVar(&f.collapseRefs, "collapse-ref", nil,
		"draw foreign keys into relations matching this glob as column notes instead of edges (repeatable)")
	fs.IntVar(&f.collapseThreshold, "collapse-threshold", 0,
		"draw foreign keys into relations referenced by more than N other relations as column notes; 0 is off")

	fs.StringVar(&f.themeName, "theme", "minimal", "style: "+strings.Join(theme.Names(), ", "))
	fs.StringVar(&f.edgeStyle, "edge-style", "square", "edge bends: square, rounded")
	fs.BoolVar(&f.embedFonts, "embed-fonts", true, "embed fonts into SVG/HTML so text renders exactly as measured")
	fs.Float64Var(&f.scale, "scale", 2, "PNG pixels per diagram pixel")
	fs.StringVar(&f.embedMode, "embed-mode", "inline",
		"embed format: inline (styles and script scoped to the fragment, CSS hover without scripts) or iframe (the page in a sandboxed <iframe srcdoc>)")
	fs.IntVar(&f.embedHeight, "embed-height", html.DefaultHeight, "height of the embed fragment in px")
	fs.IntVar(&f.changes, "changes", 1, "for a migrations directory: highlight in HTML what the last N migrations changed when the page opens; 0 is none")

	def := layout.DefaultOptions()
	fs.Float64Var(&f.aspect, "aspect", def.AspectRatio, "desired width/height ratio of the drawing")
	fs.IntVar(&f.effort, "effort", def.Effort, "layout effort, 1 (fast) to 3 (fewest crossings)")
	fs.BoolVar(&f.mergeEdges, "merge-edges", def.MergeTargets, "merge edges into the same key into one bus")
	fs.Float64Var(&f.nodeGap, "node-gap", def.NodeGap, "vertical gap between tables, px")
	fs.Float64Var(&f.layerGap, "layer-gap", def.LayerGap, "minimum horizontal gap between table columns, px")
	fs.Float64Var(&f.edgeSpacing, "edge-spacing", def.EdgeSpacing, "minimum distance between parallel edges, px")

	completeValues(cmd, "format", formats)
	completeValues(cmd, "columns", diagram.ColumnModeValues())
	completeValues(cmd, "indexes", diagram.IndexModeValues())
	completeValues(cmd, "labels", diagram.LabelModeValues())
	completeValues(cmd, "notation", diagram.NotationValues())
	completeValues(cmd, "theme", theme.Names())
	completeValues(cmd, "edge-style", []string{"square", "rounded"})
	completeValues(cmd, "embed-mode", embedModes)
	return cmd
}

func completeValues(cmd *cobra.Command, flag string, values []string) {
	// The error only reports an unknown flag name, a programming error
	// caught by the tests.
	_ = cmd.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
}

// output is one destination of the render command.
type output struct {
	path   string // "-" for stdout
	format format
}

func (f *renderFlags) resolveOutputs(input string) ([]output, error) {
	var def format
	if f.format != "" {
		var err error
		if def, err = parseFormat(f.format); err != nil {
			return nil, usageError{err}
		}
	}
	if len(f.outputs) == 0 {
		if def == "" {
			def = formatSVG
		}
		return []output{{path: "-", format: def}}, nil
	}
	outs := make([]output, 0, len(f.outputs))
	stdout := 0
	for _, p := range f.outputs {
		o := output{path: p, format: def}
		if p == "-" {
			stdout++
			if o.format == "" {
				o.format = formatSVG
			}
		} else if strings.HasSuffix(strings.ToLower(p), embedSuffix) {
			o.format = formatEmbed
		} else if ext := strings.TrimPrefix(filepath.Ext(p), "."); ext != "" {
			if fm, err := parseFormat(ext); err == nil {
				o.format = fm
			}
		}
		if o.format == "" {
			return nil, usagef("cannot tell the format of %q: use a .svg, .png, .html or .embed.html name, or --format", p)
		}
		if p != "-" && sameFile(p, input) {
			return nil, usagef("output %q would overwrite the input", p)
		}
		outs = append(outs, o)
	}
	if stdout > 1 {
		return nil, usagef("stdout ('-') can be given only once")
	}
	return outs, nil
}

func sameFile(a, b string) bool {
	if b == "-" {
		return false
	}
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(sa, sb)
}

func (f *renderFlags) filter() schema.Filter {
	return schema.Filter{
		Schemas:            f.schemas,
		Include:            f.include,
		Exclude:            f.exclude,
		Views:              f.views,
		Focus:              f.focus,
		Depth:              f.depth,
		CollapsePartitions: !f.showPartitions,
	}
}

func (f *renderFlags) diagramOptions() (diagram.Options, error) {
	th, err := theme.ByName(f.themeName)
	if err != nil {
		return diagram.Options{}, usageError{err}
	}
	cols, err := diagram.ParseColumnMode(f.columns)
	if err != nil {
		return diagram.Options{}, usageError{err}
	}
	idx, err := diagram.ParseIndexMode(f.indexes)
	if err != nil {
		return diagram.Options{}, usageError{err}
	}
	labels, err := diagram.ParseLabelMode(f.labels)
	if err != nil {
		return diagram.Options{}, usageError{err}
	}
	notation, err := diagram.ParseNotation(f.notation)
	if err != nil {
		return diagram.Options{}, usageError{err}
	}
	if f.effort < 1 || f.effort > 3 {
		return diagram.Options{}, usagef("--effort must be 1, 2 or 3, not %d", f.effort)
	}
	if f.depth < 0 {
		return diagram.Options{}, usagef("--depth must not be negative")
	}
	if f.collapseThreshold < 0 {
		return diagram.Options{}, usagef("--collapse-threshold must not be negative")
	}
	for _, g := range f.collapseRefs {
		if _, err := schema.MatchName(g, schema.Name{}); err != nil {
			return diagram.Options{}, usagef("--collapse-ref: %v", err)
		}
	}
	for _, p := range []struct {
		name string
		v    float64
	}{
		{"aspect", f.aspect}, {"node-gap", f.nodeGap}, {"layer-gap", f.layerGap},
		{"edge-spacing", f.edgeSpacing}, {"label-max-width", f.labelMaxWidth}, {"scale", f.scale},
	} {
		if !(p.v > 0) {
			return diagram.Options{}, usagef("--%s must be positive", p.name)
		}
	}
	switch f.edgeStyle {
	case "square", "rounded":
	default:
		return diagram.Options{}, usagef("--edge-style must be square or rounded, not %q", f.edgeStyle)
	}
	if !slices.Contains(embedModes, f.embedMode) {
		return diagram.Options{}, usagef("--embed-mode must be %s, not %q", strings.Join(embedModes, " or "), f.embedMode)
	}
	if f.changes < 0 {
		return diagram.Options{}, usagef("--changes must not be negative, not %d", f.changes)
	}
	if f.embedHeight < 100 || f.embedHeight > 10000 {
		return diagram.Options{}, usagef("--embed-height must be between 100 and 10000, not %d", f.embedHeight)
	}

	lo := layout.DefaultOptions()
	lo.AspectRatio = f.aspect
	lo.Effort = f.effort
	lo.MergeTargets = f.mergeEdges
	lo.NodeGap = f.nodeGap
	lo.LayerGap = f.layerGap
	lo.EdgeSpacing = f.edgeSpacing
	return diagram.Options{
		Theme:         th,
		Columns:       cols,
		Types:         f.types,
		Indexes:       idx,
		EdgeLabels:    labels,
		LabelMaxWidth: f.labelMaxWidth,
		Notation:      notation,
		ViewEdges:     f.viewEdges && f.views,
		Title:         f.title,
		FallbackFonts: !f.embedFonts,
		Layout:        lo,

		CollapseRefs:      f.collapseRefs,
		CollapseThreshold: f.collapseThreshold,
	}, nil
}

func runRender(ctx context.Context, streams IO, input string, f *renderFlags) error {
	f.pageTitle = f.title
	if f.pageTitle == "" && input != "-" {
		f.pageTitle = filepath.Base(input)
	}
	outs, err := f.resolveOutputs(input)
	if err != nil {
		return err
	}
	opts, err := f.diagramOptions()
	if err != nil {
		return err
	}
	warn := func(msg string) {
		if !f.quiet {
			fmt.Fprintf(streams.Err, "warning: %s\n", msg)
		}
	}

	start := time.Now()
	s, err := loadSchema(ctx, streams, input, warn)
	if err != nil {
		return err
	}
	parsed := time.Since(start)

	s, err = s.Apply(f.filter())
	if err != nil {
		return usageError{err}
	}
	if len(s.Relations) == 0 {
		return fmt.Errorf("nothing to draw: no relations left after filtering")
	}
	if !f.quiet && len(f.collapseRefs) == 0 && f.collapseThreshold == 0 {
		if name, n := diagram.MostReferenced(s); n > hubHint {
			fmt.Fprintf(streams.Err, "hint: %s is referenced by %d tables; --collapse-threshold %d draws such references as column notes\n",
				name, n, hubHint)
		}
	}

	start = time.Now()
	sc, err := diagram.Build(ctx, s, opts)
	if err != nil {
		return fmt.Errorf("build diagram: %w", err)
	}
	laidOut := time.Since(start)

	start = time.Now()
	for _, o := range outs {
		if err := writeOutput(streams, o, sc, f, warn); err != nil {
			return err
		}
	}
	if f.stats {
		st := sc.Stats
		fmt.Fprintf(streams.Err,
			"relations %d, edges %d, layers %d, crossings %d, bends %d, size %.0fx%.0f px\nparse %v, layout %v, render %v\n",
			len(sc.Boxes), len(sc.Edges), st.Layers, st.Crossings, st.Bends, sc.Width, sc.Height,
			parsed.Round(time.Millisecond), laidOut.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		if line := collapsedStats(sc); line != "" {
			fmt.Fprintln(streams.Err, line)
		}
	}
	return nil
}

// hubHint is the number of referring relations above which render suggests
// --collapse-threshold.
const hubHint = 25

// collapsedStats describes the collapsed relations of sc for --stats, most
// referenced first, or returns "" when there are none.
func collapsedStats(sc *diagram.Scene) string {
	if len(sc.Collapsed) == 0 {
		return ""
	}
	type hub struct {
		id string
		n  int
	}
	byID := make(map[string]int, len(sc.Boxes))
	for i := range sc.Boxes {
		byID[sc.Boxes[i].ID] = sc.Boxes[i].RefCount
	}
	hubs := make([]hub, 0, len(sc.Collapsed))
	total := 0
	for _, id := range sc.Collapsed {
		hubs = append(hubs, hub{id, byID[id]})
		total += byID[id]
	}
	slices.SortStableFunc(hubs, func(a, b hub) int { return cmp.Compare(b.n, a.n) })
	parts := make([]string, len(hubs))
	for i, h := range hubs {
		parts[i] = fmt.Sprintf("%s (%d)", h.id, h.n)
	}
	word := "relations"
	if len(hubs) == 1 {
		word = "relation"
	}
	return fmt.Sprintf("collapsed %d references into %d %s: %s", total, len(hubs), word, strings.Join(parts, ", "))
}

func loadSchema(ctx context.Context, streams IO, input string, warn func(string)) (*schema.Schema, error) {
	opts := source.Options{Warn: warn}
	if input == "-" {
		s, err := source.Load(ctx, streams.In, opts)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}
		return s, nil
	}
	// LoadFile names the file in its errors.
	return source.LoadFile(ctx, input, opts)
}

func writeOutput(streams IO, o output, sc *diagram.Scene, f *renderFlags, warn func(string)) error {
	draw := func(w io.Writer) error {
		rounded := f.edgeStyle == "rounded"
		switch o.format {
		case formatSVG:
			return svg.Render(w, sc, svg.Options{EmbedFonts: f.embedFonts, Rounded: rounded, Standalone: true})
		case formatPNG:
			return png.Render(w, sc, png.Options{Scale: f.scale, Rounded: rounded, Warn: warn})
		case formatHTML:
			return html.Render(w, sc, html.Options{PageTitle: f.pageTitle, EmbedFonts: f.embedFonts, Rounded: rounded,
				Recent: f.changes})
		case formatEmbed:
			mode := html.ModeInline
			if f.embedMode == "iframe" {
				mode = html.ModeFrame
			}
			return html.Render(w, sc, html.Options{PageTitle: f.pageTitle, EmbedFonts: f.embedFonts, Rounded: rounded,
				Mode: mode, Height: f.embedHeight, Recent: f.changes})
		}
		return fmt.Errorf("unsupported format %q", o.format)
	}
	if o.path == "-" {
		if err := draw(streams.Out); err != nil {
			return fmt.Errorf("write %s to stdout: %w", o.format, err)
		}
		return nil
	}
	if err := writeFileAtomic(o.path, draw); err != nil {
		return fmt.Errorf("write %s: %w", o.path, err)
	}
	return nil
}

// writeFileAtomic writes through a temporary file in the target directory
// and renames it, so a failed or interrupted render never leaves a
// truncated diagram in place of a good one.
func writeFileAtomic(path string, draw func(io.Writer) error) (err error) {
	// Keep the mode of a diagram being replaced; a new one gets the usual
	// mode of generated files.
	mode := os.FileMode(0o644)
	if fi, statErr := os.Stat(path); statErr == nil {
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("not a regular file")
		}
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = draw(tmp); err != nil {
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
