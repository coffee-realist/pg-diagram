package pgparser

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// splitTricky holds the edge cases of the splitter with the output of
// tools/pgoracle split for each; fail marks an input the C scanner rejects.
var splitTricky = []struct {
	in   string
	want []string
	fail bool
}{
	// Parentheses: a semicolon cuts only at depth zero, and the depth may go
	// below zero and come back.
	{in: "SELECT (1; SELECT 2); SELECT 3", want: []string{"SELECT (1; SELECT 2)", " SELECT 3"}},
	{in: "SELECT 1); SELECT 2"},
	{in: "SELECT 1) ; (x; SELECT 2", want: []string{"SELECT 1) ; (x", " SELECT 2"}},
	{in: "SELECT 1; SELECT 2)", want: []string{"SELECT 1"}},
	{in: "SELECT 1; SELECT (2", want: []string{"SELECT 1"}},
	{in: "SELECT 1 ) ) ( ( ; x ) ) ; SELECT 3", want: []string{"SELECT 1 ) ) ( ( "}},
	{in: "SELECT a[1;2]; SELECT 2", want: []string{"SELECT a[1", " SELECT 2"}},
	// Only parts with a keyword of any category are kept.
	{in: "x; SELECT 1; y", want: []string{" SELECT 1"}},
	{in: "x) SELECT; y"},
	{in: "x := 1; y"},
	{in: "1 abort; 2", want: []string{"1 abort"}},
	{in: "(select); x", want: []string{"(select)"}},
	{in: `"select"; SELECT 1`, want: []string{" SELECT 1"}},
	{in: "x.select; SELECT 1", want: []string{"x.select", " SELECT 1"}},
	{in: "between; SELECT 1", want: []string{"between", " SELECT 1"}},
	{in: "x::int; y", want: []string{"x::int"}},
	{in: "n'x'; SELECT 1", want: []string{"n'x'", " SELECT 1"}},
	{in: "e'x'; b'1'; x'1f'; SELECT 1", want: []string{" SELECT 1"}},
	{in: "$$x$$; SELECT 1", want: []string{" SELECT 1"}},
	{in: "SELECT 1; x", want: []string{"SELECT 1"}},
	// UESCAPE is a keyword of its own; Unicode escapes are not checked.
	{in: "U&'x' UESCAPE '!'; SELECT 1", want: []string{"U&'x' UESCAPE '!'", " SELECT 1"}},
	{in: "U&'x' UESCAPE 'xx'; SELECT 1", want: []string{"U&'x' UESCAPE 'xx'", " SELECT 1"}},
	{in: `U&'\zz'; SELECT 1`, want: []string{" SELECT 1"}},
	{in: `SELECT U&'\zz'; SELECT 1`, want: []string{`SELECT U&'\zz'`, " SELECT 1"}},
	// Blanks and comments stay with their part.
	{in: "SELECT 1;   ;  SELECT 2", want: []string{"SELECT 1", "  SELECT 2"}},
	{in: "SELECT 1  ", want: []string{"SELECT 1  "}},
	{in: "  SELECT 1  ;  ", want: []string{"  SELECT 1  "}},
	{in: "SELECT 1;-- c\nx", want: []string{"SELECT 1"}},
	{in: "SELECT 1 -- c", want: []string{"SELECT 1 -- c"}},
	{in: "SELECT 1\r\n;\r\nSELECT 2", want: []string{"SELECT 1\r\n", "\r\nSELECT 2"}},
	{in: "SELECT\x01; SELECT 2", want: []string{"SELECT\x01", " SELECT 2"}},
	// Nothing else is special.
	{
		in:   "CREATE PROCEDURE p() BEGIN ATOMIC SELECT (1; 2); END; SELECT 3",
		want: []string{"CREATE PROCEDURE p() BEGIN ATOMIC SELECT (1; 2)", " END", " SELECT 3"},
	},
	{in: `SELECT 1\; SELECT 2`, want: []string{`SELECT 1\`, " SELECT 2"}},
	{in: "SELECT $q$ $$ ; $q$; SELECT 2", want: []string{"SELECT $q$ $$ ; $q$", " SELECT 2"}},
	{in: "SELECT a$b$ ; SELECT 2", want: []string{"SELECT a$b$ ", " SELECT 2"}},
	{in: `SELECT E'\xZZ'; SELECT 1`, want: []string{`SELECT E'\xZZ'`, " SELECT 1"}},
	{in: "SELECT $1a; SELECT 2", want: []string{"SELECT $1a", " SELECT 2"}},
	{in: "SELECT 1..2; SELECT 2", want: []string{"SELECT 1..2", " SELECT 2"}},
	{in: "SELECT 1$; SELECT 2", want: []string{"SELECT 1$", " SELECT 2"}},
	{in: "SELECT 1_0.5$; SELECT 2", want: []string{"SELECT 1_0.5$", " SELECT 2"}},
	// Scanner errors anywhere fail the call.
	{in: "SELECT 1; 'unterminated", fail: true},
	{in: "SELECT 1) 'unterminated", fail: true},
	{in: "SELECT $q$ ; $Q$; SELECT 2", fail: true},
	{in: "SELECT 1 /* a /* b */ c ; SELECT 2", fail: true},
	{in: "/* open /* a /* ; */ */", fail: true},
	{in: `SELECT E'\uZZ'; SELECT 1`, fail: true},
	{in: `SELECT E'\u0000'; SELECT 1`, fail: true},
	{in: `SELECT ""; SELECT 2`, fail: true},
	{in: `SELECT U&""; SELECT 2`, fail: true},
	{in: "SELECT 1e; SELECT 2", fail: true},
	{in: "SELECT 0x; SELECT 2", fail: true},
	{in: "SELECT 1__0; SELECT 2", fail: true},
	{in: "SELECT 1_000$; SELECT 2", fail: true},
	{in: "SELECT 1e5$; SELECT 2", fail: true},
	{in: "SELECT 0x1F$; SELECT 2", fail: true},
}

func TestSplitTricky(t *testing.T) {
	t.Parallel()
	for _, c := range splitTricky {
		got, err := splitStatements(c.in)
		switch {
		case c.fail:
			if err == nil {
				t.Errorf("%q: no error, got %q", c.in, got)
			}
		case err != nil:
			t.Errorf("%q: %v", c.in, err)
		case !slices.Equal(got, c.want):
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// splitFragments are glued into the corpus of TestSplitLiveOracle, with and
// without blanks between them, so that they also merge into new tokens.
var splitFragments = []string{
	"SELECT 1", "abort", "vacuum", "int", "x.select", "BEGIN ATOMIC", "END",
	"SeLeCt", "between", "nchar", "uescape",
	"x", "1", "1.5", "1_0.5", "1.", "1e5", "1e+5", "0x1F", "0b1", "1_000", "$1", "$a$", "+", "::", "*/", `\`, "привет", "\"q;\"", `"a""b"`,
	`E'\x41'`, `U&"a" UESCAPE '!'`,
	";", " ", "\n", "(", ")", "[", "]",
	"'a;b'", `E'\';'`, "'ü;'", "N'x'", "b'01'", "x'1f'",
	"U&'x' UESCAPE '!'", `U&'\zz'`, `U&"a"`,
	"$$ ; $$", "$q$;$q$", "-- c ;\n", "/* ; */", "/* a /* ; */ */",
	"'open", "/* open", "$$ open", "\"open", `E'\uZZ'`, "1e",
}

// splitCorpus returns the inputs of TestSplitLiveOracle: the tricky cases,
// every pair of fragments, and random sequences of up to eight fragments.
func splitCorpus() []string {
	var in []string
	for _, c := range splitTricky {
		in = append(in, c.in)
	}
	for _, a := range splitFragments {
		for _, b := range splitFragments {
			in = append(in, a+b)
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	seps := []string{"", " ", "; ", "\n"}
	for range 2000 {
		var b strings.Builder
		for range 1 + r.IntN(8) {
			b.WriteString(splitFragments[r.IntN(len(splitFragments))])
			b.WriteString(seps[r.IntN(len(seps))])
		}
		in = append(in, b.String())
	}
	return in
}

// runSplitOracle returns the statements pgoracle split prints for in, or
// ok=false when it fails.
func runSplitOracle(t *testing.T, bin, in string) (parts []string, ok bool) {
	t.Helper()
	cmd := exec.Command(bin, "split")
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	for line := range bytes.Lines(out) {
		var p string
		if err := json.Unmarshal(line, &p); err != nil {
			t.Fatalf("%q: bad oracle line %q: %v", in, line, err)
		}
		parts = append(parts, p)
	}
	return parts, true
}

// TestSplitLiveOracle compares splitStatements with libpg_query's splitter
// on a generated corpus. It runs only with PGORACLE set to a build of
// tools/pgoracle.
func TestSplitLiveOracle(t *testing.T) {
	bin := os.Getenv("PGORACLE")
	if bin == "" {
		t.Skip("set PGORACLE to a build of tools/pgoracle")
	}
	corpus := splitCorpus()
	var (
		mu         sync.Mutex
		mismatches int
		wg         sync.WaitGroup
	)
	jobs := make(chan string)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for in := range jobs {
				want, ok := runSplitOracle(t, bin, in)
				got, err := splitStatements(in)
				if ok == (err == nil) && slices.Equal(got, want) {
					continue
				}
				mu.Lock()
				mismatches++
				if mismatches <= 20 {
					t.Errorf("%q:\n got %q (err %v)\nwant %q (ok %v)", in, got, err, want, ok)
				}
				mu.Unlock()
			}
		})
	}
	for _, in := range corpus {
		jobs <- in
	}
	close(jobs)
	wg.Wait()
	t.Logf("compared %d inputs, %d mismatches", len(corpus), mismatches)
}
