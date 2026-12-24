package source_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/source"
)

// skipped matches the warning of a statement that did not parse.
var skipped = regexp.MustCompile(`^line (\d+): statement skipped: `)

// TestParserGoldens reads every SQL file of testdata and testdata/parser and
// compares the schema with what the cgo build (libpg_query) made of it,
// recorded in testdata/parser/golden by `make goldens`: the JSON of
// `pgdiagram inspect --json` byte for byte, and the warnings. A skipped
// statement must be reported at the same line; the wording of the syntax
// error may differ from PostgreSQL's and is only logged.
func TestParserGoldens(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../testdata/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	corpus, err := filepath.Glob("../../testdata/parser/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, corpus...)
	if len(files) < 10 {
		t.Fatalf("only %d test files", len(files))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sql")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			golden := filepath.Join("../../testdata/parser/golden", name)
			wantJSON, err := os.ReadFile(golden + ".json")
			if err != nil {
				t.Fatalf("no golden file (run make goldens): %v", err)
			}
			wantWarn, err := os.ReadFile(golden + ".warn")
			if err != nil {
				t.Fatal(err)
			}
			var warns []string
			s, err := source.LoadFile(context.Background(), f, source.Options{Warn: func(m string) { warns = append(warns, m) }})
			var got bytes.Buffer
			if err == nil {
				enc := json.NewEncoder(&got)
				enc.SetIndent("", "  ")
				if err := enc.Encode(s); err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(got.Bytes(), wantJSON) {
				t.Errorf("schema differs from the golden file; diff:\n%s", lineDiff(string(wantJSON), got.String(), 20))
			}
			compareWarnings(t, strings.Split(strings.TrimSpace(string(wantWarn)), "\n"), warns)
		})
	}
}

func compareWarnings(t *testing.T, want, got []string) {
	t.Helper()
	if len(want) == 1 && want[0] == "" {
		want = nil
	}
	for i := range want {
		want[i] = strings.TrimPrefix(want[i], "warning: ")
	}
	if len(got) != len(want) {
		t.Errorf("%d warnings, want %d:\n got %q\nwant %q", len(got), len(want), got, want)
		return
	}
	for i := range want {
		wm, gm := skipped.FindStringSubmatch(want[i]), skipped.FindStringSubmatch(got[i])
		switch {
		case wm != nil && gm != nil && wm[1] == gm[1]:
			if want[i] != got[i] {
				t.Logf("same line, other wording:\n got %s\nwant %s", got[i], want[i])
			}
		case want[i] != got[i]:
			t.Errorf("warning %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

// lineDiff shows the first lines where a and b differ, with their numbers.
func lineDiff(a, b string, limit int) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	var out strings.Builder
	for i, n := 0, 0; i < max(len(al), len(bl)) && n < limit; i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			fmt.Fprintf(&out, "  line %d\n    want %s\n    got  %s\n", i+1, x, y)
			n++
		}
	}
	return out.String()
}
