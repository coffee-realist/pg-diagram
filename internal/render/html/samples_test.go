package html_test

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/render/html"
	"github.com/coffee-realist/pg-diagram/internal/render/png"
	"github.com/coffee-realist/pg-diagram/internal/render/svg"
	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/source"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

var samplesOut = flag.String("samples-out", "", "render the testdata schemas into this directory (for eyeballing)")

// TestRenderSamples renders testdata/shop.sql and testdata/large.sql in
// every theme and format, plus a few option variants of shop.sql. It runs
// only with -samples-out=DIR.
func TestRenderSamples(t *testing.T) {
	if *samplesOut == "" {
		t.Skip("set -samples-out=DIR to render samples")
	}
	if err := os.MkdirAll(*samplesOut, 0o750); err != nil {
		t.Fatal(err)
	}
	load := func(name string) *schema.Schema {
		s, err := source.LoadFile(context.Background(), filepath.Join("..", "..", "..", "testdata", name+".sql"), source.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	shop, large := load("shop"), load("large")
	for _, in := range []struct {
		name string
		s    *schema.Schema
	}{{"shop", shop}, {"large", large}} {
		for _, tn := range theme.Names() {
			th, err := theme.ByName(tn)
			if err != nil {
				t.Fatal(err)
			}
			opts := diagram.Options{Theme: th, Types: true, ViewEdges: true, Title: in.name + ".sql"}
			sample(t, in.name+"-"+tn, in.s, opts)
		}
	}
	variants := map[string]diagram.Options{
		"indexes": {Types: true, Indexes: diagram.IndexesSection, ViewEdges: true},
		"keys":    {Types: true, Columns: diagram.ColumnsKeys, Indexes: diagram.IndexesMarks, Notation: diagram.NotationArrow, EdgeLabels: diagram.LabelsColumns},
		"none":    {Columns: diagram.ColumnsNone, EdgeLabels: diagram.LabelsName, ViewEdges: true},
	}
	for name, opts := range variants {
		sample(t, "shop-variant-"+name, shop, opts)
	}
}

func sample(t *testing.T, base string, s *schema.Schema, opts diagram.Options) {
	t.Helper()
	sc, err := diagram.Build(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %.0fx%.0f %+v", base, sc.Width, sc.Height, sc.Stats)
	write := func(ext string, draw func(f *os.File) error) {
		f, err := os.Create(filepath.Join(*samplesOut, base+ext))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := draw(f); err != nil {
			t.Fatal(err)
		}
	}
	write(".png", func(f *os.File) error {
		return png.Render(f, sc, png.Options{Rounded: true, Warn: func(s string) { t.Log(s) }})
	})
	write(".svg", func(f *os.File) error {
		return svg.Render(f, sc, svg.Options{EmbedFonts: true, Rounded: true, Standalone: true})
	})
	write(".html", func(f *os.File) error {
		return html.Render(f, sc, html.Options{EmbedFonts: true, Rounded: true})
	})
}
