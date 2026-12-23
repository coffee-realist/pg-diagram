package layout

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var visualOut = flag.String("visual-out", "", "directory for debug SVGs written by TestVisual")

// writeSVG draws a result plainly: boxes with port ticks, routes (one
// colour per merge group), label boxes and the stats in a corner.
func writeSVG(path string, g Graph, o Options, r Result, note string) error {
	var b strings.Builder
	const m = 20
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="%.0f %.0f %.0f %.0f">`+"\n",
		r.Width+2*m, r.Height+2*m+30, -float64(m), -float64(m)-30, r.Width+2*m, r.Height+2*m+30)
	b.WriteString(`<rect x="-100" y="-100" width="100000" height="100000" fill="white"/>` + "\n")
	fmt.Fprintf(&b, `<text x="0" y="-12" font-family="monospace" font-size="14">%s crossings=%d bends=%d layers=%d length=%.0f size=%.0fx%.0f</text>`+"\n",
		note, r.Stats.Crossings, r.Stats.Bends, r.Stats.Layers, r.Stats.EdgeLength, r.Width, r.Height)
	for i, n := range g.Nodes {
		p := r.Nodes[i]
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="#eef3fb" stroke="#4a6fa5"/>`+"\n",
			p.X, p.Y, n.Width, n.Height)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="#c9d8ef"/>`+"\n",
			p.X, p.Y, n.Width, headerH)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-family="sans-serif" font-size="12">%s</text>`+"\n",
			p.X+6, p.Y+18, n.ID)
		for _, pt := range n.Ports {
			fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#4a6fa5"/>`+"\n",
				p.X, p.Y+pt.Y, p.X+4, p.Y+pt.Y)
			fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#4a6fa5"/>`+"\n",
				p.X+n.Width-4, p.Y+pt.Y, p.X+n.Width, p.Y+pt.Y)
		}
	}
	palette := []string{"#c0392b", "#2471a3", "#1e8449", "#7d3c98", "#b9770e", "#148f77", "#5d6d7e", "#a93226"}
	grp := mergeGroup(&g, o)
	for i, rt := range r.Edges {
		var pts []string
		for _, p := range rt.Points {
			pts = append(pts, fmt.Sprintf("%.1f,%.1f", p.X, p.Y))
		}
		col := palette[grp[i]%len(palette)]
		fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="1.3"/>`+"\n", strings.Join(pts, " "), col)
		if len(rt.Points) > 0 {
			e := rt.Points[len(rt.Points)-1]
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="2.5" fill="%s"/>`+"\n", e.X, e.Y, col)
		}
		if lb := rt.Label; lb != (Rect{}) {
			fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="none" stroke="#bbb" stroke-width="0.6"/>`+"\n",
				lb.X, lb.Y, lb.W, lb.H)
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-family="sans-serif" font-size="9" fill="#777">%s</text>`+"\n",
				lb.X+1, lb.Y+lb.H-3, g.Edges[i].ID)
		}
	}
	b.WriteString("</svg>\n")
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// TestVisual writes debug SVGs of the standard cases when -visual-out is
// set: go test ./internal/layout -run TestVisual -args -visual-out=DIR
func TestVisual(t *testing.T) {
	if *visualOut == "" {
		t.Skip("set -visual-out to write SVGs")
	}
	if err := os.MkdirAll(*visualOut, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, c := range invariantCases() {
		o := DefaultOptions()
		start := time.Now()
		r, err := Layout(context.Background(), c.g, o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		el := time.Since(start)
		note := fmt.Sprintf("%s n=%d e=%d %s", c.name, len(c.g.Nodes), len(c.g.Edges), el.Round(time.Millisecond))
		t.Log(note, r.Stats, r.Width, r.Height)
		if err := writeSVG(filepath.Join(*visualOut, c.name+".svg"), c.g, o, r, note); err != nil {
			t.Fatal(err)
		}
	}
}
