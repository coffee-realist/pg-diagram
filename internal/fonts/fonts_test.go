package fonts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"runtime"
	"testing"
)

// TestTTF pins the embedded files to the TTF data of x/image v0.49.0's
// gofont/goregular, gobold and gomono packages: SVG and HTML embed them, and
// all metrics come from them.
func TestTTF(t *testing.T) {
	t.Parallel()
	for f, want := range map[Face]string{
		Regular: "197d9f3703b4c00af609178876a8d73e396f64fe438b2c871778566632374be3",
		Bold:    "c18494baa7ea35b8dbfac3861787d360b9c0ab91232562371a09e6fbf09aaa40",
		Mono:    "8bc66a0154bbf69cd24e5bde41a12ec9495c8a242c5def2255e4a164900f1ed7",
	} {
		sum := sha256.Sum256(TTF(f))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s: sha256 %s, want %s", f, got, want)
		}
	}
}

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
		face, err := NewDrawer(f, 13)
		if err != nil {
			t.Fatal(err)
		}
		want := face.Measure(text)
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

func TestNewDrawerInvalid(t *testing.T) {
	t.Parallel()
	for _, size := range []float64{0, -1, math.NaN(), math.Inf(1), 1e9} {
		if _, err := NewDrawer(Regular, size); err == nil {
			t.Errorf("NewDrawer(size %v) returned no error", size)
		}
	}
}

func TestFaceGlyph(t *testing.T) {
	t.Parallel()
	for _, f := range Faces() {
		face, err := NewDrawer(f, 20)
		if err != nil {
			t.Fatal(err)
		}
		dot := point{10 << 6, 40 << 6}
		dr, mask, adv, ok := face.glyph(dot, 'H')
		if !ok || mask == nil {
			t.Fatalf("%s: no glyph for H", f)
		}
		if want := face.advance('H'); adv != want || adv <= 0 {
			t.Errorf("%s: advance %v, want %v", f, adv, want)
		}
		// H stands on the baseline and is as tall as the cap height.
		if cap := MetricsOf(f, 20).CapHeight; dr.Max.Y != 40 || math.Abs(float64(40-dr.Min.Y)-cap) > 1 {
			t.Errorf("%s: H covers rows %d..%d, want up to 40 and %.1f high", f, dr.Min.Y, dr.Max.Y, cap)
		}
		var ink uint32
		for y := dr.Min.Y; y < dr.Max.Y; y++ {
			for x := dr.Min.X; x < dr.Max.X; x++ {
				_, _, _, a := mask.At(x-dr.Min.X, y-dr.Min.Y).RGBA()
				ink = max(ink, a)
			}
		}
		if ink != 0xffff {
			t.Errorf("%s: H has no fully covered pixel", f)
		}
		if dr, _, _, ok := face.glyph(dot, ' '); !ok || !dr.Empty() {
			t.Errorf("%s: space = %v, %v; want an empty glyph", f, dr, ok)
		}
	}
}

func TestCompoundGlyph(t *testing.T) {
	t.Parallel()
	p := get(Regular)
	a, err := p.font.outline(nil, p.font.index('A'))
	if err != nil {
		t.Fatal(err)
	}
	// Ä is a compound glyph: A and a dieresis above the cap height.
	ad, err := p.font.outline(nil, p.font.index('Ä'))
	if err != nil {
		t.Fatal(err)
	}
	top := 0.0
	for _, q := range ad {
		top = max(top, q.y)
	}
	if len(ad) <= len(a) || top <= p.metrics.CapHeight*p.upem {
		t.Errorf("Ä has %d points up to %v, A has %d; cap height %v", len(ad), top, len(a), p.metrics.CapHeight*p.upem)
	}
}

func TestParseTTFErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"no tables", make([]byte, 12)},
		{"truncated", goRegular[:4096]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseTTF(tt.data); !errors.Is(err, errFormat) {
				t.Errorf("parseTTF error = %v, want errFormat", err)
			}
		})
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
