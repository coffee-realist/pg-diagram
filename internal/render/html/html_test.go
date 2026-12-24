package html_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/render/html"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func render(t *testing.T, s *schema.Schema, opts html.Options) string {
	t.Helper()
	sc, err := diagram.Build(context.Background(), s, diagram.Options{Types: true, ViewEdges: true, Indexes: diagram.IndexesSection})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, sc, opts); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return buf.String()
}

// Loads of external resources: src/href attributes, CSS url() and
// @import with an http(s) or protocol-relative URL.
var remote = regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?\s*(https?:)?//|url\(\s*["']?\s*(https?:)?//|@import`)

func TestRender_SelfContained(t *testing.T) {
	t.Parallel()
	page := render(t, diagramtest.Shop(), html.Options{EmbedFonts: true, PageTitle: "shop.sql"})
	if m := remote.FindString(page); m != "" {
		t.Errorf("page loads an external resource: %q", m)
	}
	// The only URL allowed is the SVG namespace, which loads nothing.
	if n, ns := strings.Count(page, "http"), strings.Count(page, "http://www.w3.org/2000/svg"); n != ns {
		t.Errorf("page mentions %d URLs, %d of them the SVG namespace", n, ns)
	}
	for _, want := range []string{"<title>shop.sql</title>", "@font-face", `class="pgd-data"`, `class="rel"`, `data-i="0"`, `class="hit"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

func TestRender_Data(t *testing.T) {
	t.Parallel()
	page := render(t, diagramtest.Shop(), html.Options{})
	start := strings.Index(page, `<script type="application/json" class="pgd-data">`)
	if start < 0 {
		t.Fatal("no data script")
	}
	rest := page[start:]
	rest = rest[strings.Index(rest, ">")+1:]
	end := strings.Index(rest, "</script>")
	var data struct {
		Rels []struct {
			ID   string `json:"id"`
			Rows []struct {
				Name string `json:"n"`
			} `json:"rows"`
		} `json:"rels"`
		Edges []struct {
			ID   string `json:"id"`
			From int    `json:"f"`
			To   int    `json:"t"`
		} `json:"edges"`
	}
	if err := json.Unmarshal([]byte(rest[:end]), &data); err != nil {
		t.Fatalf("data is not JSON: %v", err)
	}
	if len(data.Rels) != 7 || len(data.Edges) != 7 || data.Rels[0].ID != "public.customers" || len(data.Rels[0].Rows) != 3 {
		t.Errorf("data: %d rels, %d edges, first %+v", len(data.Rels), len(data.Edges), data.Rels[0])
	}
}

func TestRender_Escaping(t *testing.T) {
	t.Parallel()
	page := render(t, diagramtest.HostileSchema(), html.Options{PageTitle: diagramtest.Hostile})
	// Exactly the two scripts of the page; names must not add any.
	if n := strings.Count(strings.ToLower(page), "<script"); n != 2 {
		t.Errorf("page has %d <script tags, want 2", n)
	}
	if strings.Contains(page, "-->]]>") {
		t.Error("raw comment terminator in the page")
	}
}

func TestRender_NilScene(t *testing.T) {
	t.Parallel()
	if err := html.Render(io.Discard, nil, html.Options{}); !errors.Is(err, html.ErrNilScene) {
		t.Errorf("nil scene: %v", err)
	}
}

func TestRender_CollapsedRefs(t *testing.T) {
	t.Parallel()
	sc, err := diagram.Build(context.Background(), diagramtest.Hubs(diagramtest.Hostile), diagram.Options{Types: true, CollapseThreshold: 3})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, sc, html.Options{}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page := buf.String()
	if strings.Contains(page, "<script>alert") {
		t.Error("unescaped hostile name in the page")
	}
	for _, want := range []string{`"refs":5`, `"rf":"public.\u003cscript\u003e`, "refers to t (no edge)", "5 as notes)", `data-ref="public.&lt;script&gt;`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	plain := render(t, diagramtest.Shop(), html.Options{})
	if strings.Contains(plain, "no edge") || strings.Contains(plain, "as notes") {
		t.Error("a diagram without collapsed references mentions them in the legend or stats")
	}
}
