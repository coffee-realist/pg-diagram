package sqldump

import (
	"sync"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// backend is the PostgreSQL parser: libpg_query through cgo or compiled to
// WebAssembly (pgquery_cgo.go, pgquery_purego.go). A variable rather than
// plain functions, so a cgo test can run the package on both and compare.
type backend struct {
	name    string
	parse   func(string) (*pg_query.ParseResult, error)
	deparse func(*pg_query.ParseResult) (string, error)
	scan    func(string) (*pg_query.ScanResult, error)
	// fault returns the message of a parse error and the 1-based byte
	// position of the fault in the statement (0 if unknown); ok is false for
	// errors of other kinds.
	fault func(error) (msg string, pos int, ok bool)
	// version is the parse tree version the deparser expects; the library
	// exports it only as part of a parse result.
	version func() int32
}

func newBackend(name string, parse func(string) (*pg_query.ParseResult, error),
	deparse func(*pg_query.ParseResult) (string, error), scan func(string) (*pg_query.ScanResult, error),
	fault func(error) (string, int, bool),
) *backend {
	return &backend{name: name, parse: parse, deparse: deparse, scan: scan, fault: fault, version: sync.OnceValue(func() int32 {
		tree, err := parse("SELECT 1")
		if err != nil {
			return 0
		}
		return tree.GetVersion()
	})}
}
