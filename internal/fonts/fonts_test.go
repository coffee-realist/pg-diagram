package fonts

import (
	"math"
	"runtime"
	"testing"

	"golang.org/x/image/font"
)

func TestMeasure(t *testing.T) {
	t.Parallel()
	if w := Measure(Regular, 12, ""); w != 0 {
		t.Errorf("empty text width = %v, want 0", w)
	}
	w12 := Measure(Regular, 12, "customer_id")
	w24 := Measure(Regular, 24, "customer_id")
	if w12 < 40 || w12 > 90 {
		t.Errorf("width of customer_id at 12px = %v, want 40..90", w12)
	}
	if math.Abs(w24-2*w12) > 1e-9 {
		t.Errorf("width does not scale with size: %v vs 2*%v", w24, w12)
	}
	if Measure(Bold, 12, "orders") <= Measure(Regular, 12, "orders") {
		t.Error("bold is not wider than regular")
	}
	// Go Mono is monospaced: every glyph has the same advance.
	if a, b := Measure(Mono, 10, "iiii"), Measure(Mono, 10, "WWWW"); math.Abs(a-b) > 1e-9 {
		t.Errorf("mono widths differ: %v vs %v", a, b)
	}
}

func TestMeasureMatchesFace(t *testing.T) {
	t.Parallel()
	const text = "order_items.product_id → products.id…"
	for _, f := range Faces() {
		face, err := NewFace(f, 13)
		if err != nil {
			t.Fatal(err)
		}
		want := float64(font.MeasureString(face, text)) / 64
		got := Measure(f, 13, text)
		if math.Abs(got-want) > 0.5 {
			t.Errorf("%s: Measure = %.2f, face measures %.2f", f, got, want)
		}
	}
}

func TestGlyphs(t *testing.T) {
	t.Parallel()
	for _, r := range "→…·" {
		for _, f := range Faces() {
			if !Has(f, r) {
				t.Errorf("%s has no glyph for %q", f, r)
			}
		}
	}
}

func TestMetricsOf(t *testing.T) {
	t.Parallel()
	m := MetricsOf(Regular, 10)
	if !(m.CapHeight > 5 && m.CapHeight < m.Ascent && m.XHeight < m.CapHeight && m.Descent > 0) {
		t.Errorf("implausible metrics %+v", m)
	}
}

func TestTruncate(t *testing.T) {
	t.Parallel()
	s, cut := Truncate(Regular, 12, "short", 100)
	if cut || s != "short" {
		t.Errorf("Truncate fitting text = %q, %v", s, cut)
	}
	long := "a_very_long_identifier_that_does_not_fit"
	s, cut = Truncate(Regular, 12, long, 80)
	if !cut || Measure(Regular, 12, s) > 80 || s[len(s)-len("…"):] != "…" {
		t.Errorf("Truncate = %q (%.1f px), %v", s, Measure(Regular, 12, s), cut)
	}
	if s, _ = Truncate(Regular, 12, long, 1); s != "…" {
		t.Errorf("Truncate to 1px = %q, want the ellipsis alone", s)
	}
}

func TestNewFaceInvalid(t *testing.T) {
	t.Parallel()
	if _, err := NewFace(Regular, 0); err == nil {
		t.Error("NewFace(size 0) returned no error")
	}
}

func TestLoadAllocatesLittle(t *testing.T) {
	// A fresh parse of every face, as at program start: it once allocated
	// about 3 GB per face for a glyph cache it never used.
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, f := range Faces() {
		if _, err := parse(TTF(f)); err != nil {
			t.Fatal(err)
		}
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 256<<20 {
		t.Errorf("parsing the fonts allocated %d MB", got>>20)
	}
}
