package html_test

import (
	"bytes"
	"context"
	stdhtml "html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/render/html"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func build(t *testing.T, s *schema.Schema) *diagram.Scene {
	t.Helper()
	sc, err := diagram.Build(context.Background(), s, diagram.Options{Types: true, ViewEdges: true, CollapseThreshold: 3})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return sc
}

func renderScene(t *testing.T, sc *diagram.Scene, opts html.Options) string {
	t.Helper()
	var buf bytes.Buffer
	if err := html.Render(&buf, sc, opts); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return buf.String()
}

var (
	styleRe = regexp.MustCompile(`<style>([^<]*)</style>`)
	ruleRe  = regexp.MustCompile(`([^{}]+)\{[^{}]*\}`)
	rootRe  = regexp.MustCompile(`^<div id="(pgd-[0-9a-f]+)" class="pgd-root pgd-inline pgd-nojs"`)
)

// selectors splits a selector list at the commas outside parentheses.
func selectors(list string) []string {
	var out []string
	depth, start := 0, 0
	for i, c := range list {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(list[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(list[start:]))
}

func TestRender_InlineIsScoped(t *testing.T) {
	t.Parallel()
	sc := build(t, diagramtest.Hubs("users"))
	frag := renderScene(t, sc, html.Options{Mode: html.ModeInline, EmbedFonts: true, Height: 720})
	m := rootRe.FindStringSubmatch(frag)
	if m == nil {
		t.Fatalf("fragment does not start with the root element: %.120q", frag)
	}
	scope := "#" + m[1]
	for _, tag := range []string{"<!DOCTYPE", "<html", "<head", "<body", "<title", "<meta"} {
		if strings.Contains(frag, tag) {
			t.Errorf("fragment contains %s", tag)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(frag), "</div>") {
		t.Error("fragment does not end with the root element")
	}
	styles := styleRe.FindAllStringSubmatch(frag, -1)
	if len(styles) != 2 {
		t.Fatalf("want the page and the SVG style sheets, got %d", len(styles))
	}
	// Every rule must select inside the root, so nothing styles the host
	// page; @font-face only names fonts, @media wraps scoped rules.
	rules := 0
	for _, st := range styles {
		css := regexp.MustCompile(`@font-face\{[^}]*\}`).ReplaceAllString(st[1], "")
		css = strings.ReplaceAll(css, "@media print{", "")
		for _, r := range ruleRe.FindAllStringSubmatch(css, -1) {
			for _, sel := range selectors(r[1]) {
				rules++
				if !strings.HasPrefix(sel, scope) {
					t.Errorf("selector %q is not scoped to %s", sel, scope)
				}
			}
		}
	}
	if rules < 50 {
		t.Errorf("only %d selectors found: the style sheets were not parsed", rules)
	}
	for _, want := range []string{
		`--pgd-h:720px`, `tabindex="0"`, `Ctrl + wheel`,
		// The script finds its root by this id.
		`({{ID}});</script>`,
	} {
		want = strings.ReplaceAll(want, "{{ID}}", strconv.Quote(m[1]))
		if !strings.Contains(frag, want) {
			t.Errorf("fragment lacks %s", want)
		}
	}
	if n := strings.Count(frag, ".pgd-nojs:has(.rel[data-i="); n != len(sc.Boxes) {
		t.Errorf("%d CSS hover rules, want one per relation (%d)", n, len(sc.Boxes))
	}
}

func TestRender_InlineHoverFallback(t *testing.T) {
	t.Parallel()
	sc := build(t, diagramtest.Hubs("users"))
	frag := renderScene(t, sc, html.Options{Mode: html.ModeInline})
	rule := func(i int) string {
		start := strings.Index(frag, `.pgd-nojs:has(.rel[data-i="`+strconv.Itoa(i)+`"]:hover)`)
		if start < 0 {
			t.Fatalf("no hover rule for relation %d", i)
		}
		return frag[start : start+strings.Index(frag[start:], "{")]
	}
	sel := func(i int) string { return `[data-i="` + strconv.Itoa(i) + `"]` }
	for i := range sc.Edges {
		e := &sc.Edges[i]
		for _, end := range []struct{ at, other int }{{e.From, e.To}, {e.To, e.From}} {
			r := rule(end.at)
			for _, want := range []string{sel(end.other), `[id="` + e.ID + `"]`, `[data-edge="` + e.ID + `"]`} {
				if !strings.Contains(r, want) {
					t.Errorf("hovering %s does not keep %s lit: %s", sc.Boxes[end.at].ID, want, r)
				}
			}
		}
	}
	// users is collapsed: its notes join it to the tables that refer to it.
	users := -1
	for i := range sc.Boxes {
		if sc.Boxes[i].ID == "public.users" {
			users = i
		}
	}
	for i := range sc.Boxes {
		for _, row := range sc.Boxes[i].Rows {
			if row.RefTarget == "public.users" && !strings.Contains(rule(users), sel(i)) {
				t.Errorf("hovering users dims %s, whose notes refer to it", sc.Boxes[i].ID)
			}
		}
	}
	// The page has no fallback: its script always runs.
	page := renderScene(t, sc, html.Options{})
	if strings.Contains(page, "pgd-nojs:has(") || strings.Contains(page, ` pgd-nojs"`) {
		t.Error("page carries the CSS-only fallback")
	}
}

func TestRender_Frame(t *testing.T) {
	t.Parallel()
	sc := build(t, diagramtest.HostileSchema())
	out := renderScene(t, sc, html.Options{Mode: html.ModeFrame, Height: 500, PageTitle: diagramtest.Hostile})
	m := regexp.MustCompile(`^<iframe [^<>]*srcdoc="([^"<>]*)"></iframe>\n$`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("not one iframe with an escaped srcdoc: %.200q", out)
	}
	for _, want := range []string{`sandbox="allow-scripts"`, `allowfullscreen`, `height:500px`} {
		if !strings.Contains(out, want) {
			t.Errorf("iframe lacks %s", want)
		}
	}
	if strings.Contains(out, "allow-same-origin") {
		t.Error("the sandbox must keep the page in an opaque origin")
	}
	doc := stdhtml.UnescapeString(m[1])
	page := renderScene(t, sc, html.Options{PageTitle: diagramtest.Hostile})
	if doc != page {
		t.Error("srcdoc is not the page")
	}
}

func TestRender_RootIDs(t *testing.T) {
	t.Parallel()
	id := func(s *schema.Schema) string {
		frag := renderScene(t, build(t, s), html.Options{Mode: html.ModeInline})
		m := rootRe.FindStringSubmatch(frag)
		if m == nil {
			t.Fatal("no root element")
		}
		return m[1]
	}
	shop, again, hubs := id(diagramtest.Shop()), id(diagramtest.Shop()), id(diagramtest.Hubs("users"))
	if shop != again {
		t.Errorf("the same diagram got ids %s and %s: output is not reproducible", shop, again)
	}
	if shop == hubs {
		t.Errorf("two diagrams share the id %s and would style each other on one page", shop)
	}
}

func TestRender_InlineEscaping(t *testing.T) {
	t.Parallel()
	frag := renderScene(t, build(t, diagramtest.HostileSchema()), html.Options{Mode: html.ModeInline, PageTitle: diagramtest.Hostile})
	if n := strings.Count(strings.ToLower(frag), "<script"); n != 2 {
		t.Errorf("fragment has %d <script tags, want 2", n)
	}
}

func TestRender_NegativeHeight(t *testing.T) {
	t.Parallel()
	if err := html.Render(io.Discard, build(t, diagramtest.Shop()), html.Options{Mode: html.ModeInline, Height: -1}); err == nil {
		t.Error("negative height: no error")
	}
}
