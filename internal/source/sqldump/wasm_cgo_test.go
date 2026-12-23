//go:build cgo && !purego

package sqldump

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pgquery "github.com/wasilibs/go-pgquery"
	wasmparser "github.com/wasilibs/go-pgquery/parser"
)

// TestWASMParserMatchesCgo reads every test schema with the cgo parser and
// with the WebAssembly one of the pure-Go build, and compares the schemas
// and warnings. The two embed libpg_query of different releases (17-6.2 and
// 17-6.1), whose trees differ in details this package does not read, such
// as sequence options; so the check is on the result, not on the trees.
//
// It swaps the package parser, so it must not run in parallel.
func TestWASMParserMatchesCgo(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the WebAssembly runtime")
	}
	// The same as pgquery_purego.go, which this build does not compile.
	wasm := newBackend("wasm", pgquery.Parse, pgquery.Deparse, pgquery.Scan, func(err error) (string, int, bool) {
		var pe *wasmparser.Error
		if !errors.As(err, &pe) {
			return "", 0, false
		}
		return pe.Message, pe.Cursorpos, true
	})
	files, err := filepath.Glob("../../../testdata/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test schemas: %v", err)
	}
	read := func(be *backend, src []byte) (string, []string) {
		saved := pg
		pg = be
		defer func() { pg = saved }()
		var warns []string
		s, err := Parse(context.Background(), src, Options{Warn: func(m string) { warns = append(warns, m) }})
		if err != nil {
			t.Fatal(err)
		}
		js, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(js), warns
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		want, wantWarns := read(pg, src)
		got, gotWarns := read(wasm, src)
		if got != want {
			t.Errorf("%s: the schemas differ", f)
		}
		if !slices.Equal(gotWarns, wantWarns) {
			t.Errorf("%s: warnings differ:\ncgo  %q\nwasm %q", f, wantWarns, gotWarns)
		}
	}
}
