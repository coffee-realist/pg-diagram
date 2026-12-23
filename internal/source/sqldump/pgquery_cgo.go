//go:build cgo && !purego

package sqldump

import (
	"errors"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	pgparser "github.com/pganalyze/pg_query_go/v6/parser"
)

// Parser names the PostgreSQL parser of this build: libpg_query linked
// through cgo. Without cgo, or with -tags purego, the same library compiled
// to WebAssembly runs in pure Go instead (pgquery_purego.go).
const Parser = "libpg_query (cgo)"

var pg = newBackend(Parser, pg_query.Parse, pg_query.Deparse, pg_query.Scan, func(err error) (string, int, bool) {
	var pe *pgparser.Error
	if !errors.As(err, &pe) {
		return "", 0, false
	}
	return pe.Message, pe.Cursorpos, true
})
