//go:build !cgo || purego

package sqldump

import (
	"errors"

	pgquery "github.com/wasilibs/go-pgquery"
	wasmparser "github.com/wasilibs/go-pgquery/parser"
)

// Parser names the PostgreSQL parser of this build: libpg_query compiled to
// WebAssembly and run by wazero, in pure Go. It fills the same parse tree
// types as the cgo build (pgquery_cgo.go).
const Parser = "libpg_query (WebAssembly, pure Go)"

var pg = newBackend(Parser, pgquery.Parse, pgquery.Deparse, pgquery.Scan, wasmFault)

func wasmFault(err error) (string, int, bool) {
	var pe *wasmparser.Error
	if !errors.As(err, &pe) {
		return "", 0, false
	}
	return pe.Message, pe.Cursorpos, true
}
