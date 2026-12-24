package svg_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/render/svg"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

var update = flag.Bool("update", false, "rewrite golden files")

func render(t *testing.T, s *schema.Schema, dopts diagram.Options, opts svg.Options) []byte {
	t.Helper()
	sc, err := diagram.Build(context.Background(), s, dopts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var buf bytes.Buffer
	if err := svg.Render(&buf, sc, opts); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return buf.Bytes()
}

// wellFormed decodes the whole document and returns the text of all
// character data.
func wellFormed(t *testing.T, doc []byte) string {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(doc))
	var text strings.Builder
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("not well-formed XML: %v", err)
		}
		if cd, ok := tok.(xml.CharData); ok {
			text.Write(cd)
		}
	}
	return text.String()
}

func TestRender_WellFormed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		dopts diagram.Options
		opts  svg.Options
	}{
		{"defaults", diagram.Options{}, svg.Options{}},
		{"everything", diagram.Options{Types: true, ViewEdges: true, Indexes: diagram.IndexesSection, Title: "Shop & co"},
			svg.Options{EmbedFonts: true, Rounded: true, Standalone: true}},
		{"interactive", diagram.Options{Types: true, Columns: diagram.ColumnsKeys}, svg.Options{Interactive: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := render(t, diagramtest.Shop(), tt.dopts, tt.opts)
			wellFormed(t, doc)
			if tt.opts.Standalone != bytes.HasPrefix(doc, []byte("<?xml")) {
				t.Errorf("XML declaration present = %v, want %v", !tt.opts.Standalone, tt.opts.Standalone)
			}
			if tt.opts.EmbedFonts != bytes.Contains(doc, []byte("@font-face")) {
				t.Errorf("@font-face present = %v, want %v", !tt.opts.EmbedFonts, tt.opts.EmbedFonts)
			}
			if tt.opts.Interactive == bytes.Contains(doc, []byte("<title>")) {
				t.Errorf("titles present with Interactive = %v", tt.opts.Interactive)
			}
		})
	}
}

func TestRender_Structure(t *testing.T) {
	t.Parallel()
	doc := string(render(t, diagramtest.Shop(), diagram.Options{Types: true, ViewEdges: true}, svg.Options{}))
	for _, want := range []string{
		`<g class="rel" id="rel-public.orders" data-rel="public.orders">`,
		`<g class="rel view" id="rel-public.order__summary" data-rel="public.order_summary">`,
		`data-from="public.orders" data-to="public.customers" data-name="orders_customer_id_fkey"`,
		`<g class="dep"`,
		`class="t-lbl"`,
		`stroke-dasharray=`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("SVG lacks %s", want)
		}
	}
	// Edges come before boxes, labels between them.
	if e, l, b := strings.Index(doc, `class="edges"`), strings.Index(doc, `class="labels"`), strings.Index(doc, `class="boxes"`); e >= l || l >= b {
		t.Errorf("draw order edges %d, labels %d, boxes %d", e, l, b)
	}
}

func TestRender_Escaping(t *testing.T) {
	t.Parallel()
	for _, interactive := range []bool{false, true} {
		doc := render(t, diagramtest.HostileSchema(), diagram.Options{Types: true}, svg.Options{Interactive: interactive, Standalone: true})
		text := wellFormed(t, doc)
		if bytes.Contains(doc, []byte("<script")) {
			t.Errorf("interactive=%v: raw <script> in the SVG", interactive)
		}
		if bytes.Contains(doc, []byte("\x01")) {
			t.Errorf("interactive=%v: control character in the SVG", interactive)
		}
		if !interactive && !strings.Contains(text, `<script>alert("x")</script>`) {
			t.Error("escaped name does not decode back to the original text")
		}
	}
}

func TestRender_NilScene(t *testing.T) {
	t.Parallel()
	if err := svg.Render(io.Discard, nil, svg.Options{}); !errors.Is(err, svg.ErrNilScene) {
		t.Errorf("nil scene: %v", err)
	}
}

func TestRender_Golden(t *testing.T) {
	t.Parallel()
	doc := render(t, diagramtest.Shop(),
		diagram.Options{Types: true, ViewEdges: true, Indexes: diagram.IndexesSection, Title: "Shop"},
		svg.Options{Rounded: true, Standalone: true})
	path := filepath.Join("testdata", "shop.golden.svg")
	if *update {
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, doc, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(doc, want) {
		t.Errorf("SVG differs from %s; if the change is intended, run go test -run Golden -update", path)
	}
}

func TestEscape(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{`a<b>&"c'`, "a&lt;b&gt;&amp;&quot;c&#39;"},
		{"line\nbreak", "line&#10;break"},
		{"bell\x07", "bell�"},
		{"bad\xffutf8", "bad�utf8"},
		{"ünïcode →", "ünïcode →"},
	}
	for _, tt := range tests {
		if got := svg.Escape(tt.in); got != tt.want {
			t.Errorf("Escape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestID(t *testing.T) {
	t.Parallel()
	if a, b := svg.ID("public.a_b"), svg.ID("public.a b"); a == b || strings.ContainsAny(b, " ") {
		t.Errorf("ID collision or unsafe: %q %q", a, b)
	}
	if got := svg.ID(`x"<>`); got != "x_22_3c_3e" {
		t.Errorf("ID = %q", got)
	}
}

func TestRender_CollapsedRefs(t *testing.T) {
	t.Parallel()
	dopts := diagram.Options{Types: true, CollapseThreshold: 3}
	plain := string(render(t, diagramtest.Hubs("users"), diagram.Options{Types: true}, svg.Options{}))
	if strings.Contains(plain, "t-ref") {
		t.Error("a diagram without collapsed references mentions t-ref")
	}
	for _, interactive := range []bool{false, true} {
		doc := render(t, diagramtest.Hubs(diagramtest.Hostile), dopts, svg.Options{Interactive: interactive})
		text := wellFormed(t, doc)
		s := string(doc)
		if bytes.Contains(doc, []byte("<script")) {
			t.Errorf("interactive=%v: raw <script> in the SVG", interactive)
		}
		if got := strings.Count(s, `<text class="t-ref"`); got != 5 {
			t.Errorf("interactive=%v: %d reference notes, want 5", interactive, got)
		}
		if !strings.Contains(s, ".t-ref{") {
			t.Errorf("interactive=%v: no style for the notes", interactive)
		}
		if !strings.Contains(text, "→ "+diagramtest.Hostile) {
			t.Errorf("interactive=%v: the escaped note does not decode back to the target name", interactive)
		}
		escaped := svg.Escape("public." + diagramtest.Hostile)
		if interactive && !strings.Contains(s, `data-ref="`+escaped+`" data-row="`) {
			t.Error("interactive notes lack escaped data-ref and data-row attributes")
		}
		if !interactive && !strings.Contains(text, "foreign keys shown as column notes") {
			t.Error("the hub tooltip does not count its collapsed references")
		}
	}
}
