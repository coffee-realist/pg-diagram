package fonts

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strconv"
	"testing"
)

// measureDigest is the SHA-256 of dumpMeasurements' output. It was recorded
// with the freetype-based implementation: SVG, HTML and the layout depend on
// every value staying bit-identical, so a change here is a change of output.
const measureDigest = "b73db8273e8782974b56ce55c5fc6f25c6122ff657ae0d281659d9c589bea7dc"

// TestMeasureGolden compares every value of a fixed corpus with the recorded
// digest. PGD_FONTS_DUMP=file writes the dump there to diff two versions.
func TestMeasureGolden(t *testing.T) {
	t.Parallel()
	h := sha256.New()
	var w io.Writer = h
	if path := os.Getenv("PGD_FONTS_DUMP"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		}()
		w = io.MultiWriter(h, f)
	}
	bw := bufio.NewWriter(w)
	dumpMeasurements(bw)
	if err := bw.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != measureDigest {
		t.Errorf("measurement digest = %s, want %s", got, measureDigest)
	}
}

// dumpMeasurements writes what Measure, Truncate, MetricsOf and Has return
// for a fixed corpus, floats in exact hexadecimal form. Every pair of corpus
// runes covers advances and kerning.
func dumpMeasurements(w io.Writer) {
	x := func(v float64) string { return strconv.FormatFloat(v, 'x', -1, 64) }
	var runes []rune
	for r := rune(0x20); r < 0x7f; r++ {
		runes = append(runes, r)
	}
	runes = append(runes, []rune("→…·—–«»“”‘’äöüÄÖÜßéèàçñøåæœ€£¥©®°±×÷√∞≤≥≠αβγΩЖжЯя中�\t")...)
	texts := []string{
		"", "id", "customer_id", "order_items.product_id → products.id…", "orders",
		"public.very_long_table_name_with_suffix", "timestamp with time zone",
		"numeric(12,2)", "PK", "FK", "UNIQUE (email)", "AVAWAYToTaVaWeYoLTP.",
		"Kerning: AV To Wa Yo", "WWWWWWWWWW", "iiiiiiiiii", "Ünïcödé ÄÖÜ äöü ß",
		"Таблица заказов", "中文名称", "tab\there", "🙂 emoji", "→ ← ↔ · …",
	}
	sizes := []float64{1, 7, 9.5, 10, 11, 11.5, 12, 13, 14, 16, 18.75, 24, 26, 28.5}
	widths := []float64{0, 1, 10, 25.5, 40, 80, 120, 240}
	for _, f := range Faces() {
		fmt.Fprintln(w, "face", f)
		for _, size := range sizes {
			m := MetricsOf(f, size)
			fmt.Fprintln(w, "metrics", x(size), x(m.Ascent), x(m.Descent), x(m.CapHeight), x(m.XHeight))
			for _, s := range texts {
				fmt.Fprintln(w, "measure", x(size), strconv.Quote(s), x(Measure(f, size, s)))
			}
		}
		for _, a := range runes {
			fmt.Fprintln(w, "rune", strconv.QuoteRune(a), x(Measure(f, 1, string(a))))
			for _, b := range runes {
				fmt.Fprintln(w, "pair", strconv.Quote(string([]rune{a, b})), x(Measure(f, 1, string([]rune{a, b}))))
			}
		}
		for _, size := range []float64{11, 12, 13} {
			for _, s := range texts {
				for _, mw := range widths {
					got, cut := Truncate(f, size, s, mw)
					fmt.Fprintln(w, "truncate", x(size), strconv.Quote(s), x(mw), strconv.Quote(got), cut)
				}
			}
		}
		for r := rune(0); r < 0x3000; r++ {
			fmt.Fprintf(w, "has %x %t\n", r, Has(f, r))
		}
		for _, r := range []rune{0x4E2D, 0xFFFD, 0x1F642, 0x10FFFF} {
			fmt.Fprintln(w, "has", strconv.QuoteRune(r), Has(f, r))
		}
	}
}
