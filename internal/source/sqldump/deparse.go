package sqldump

import (
	"errors"

	pg_query "pgdiagram/internal/pgast"
)

// errNoDeparse is returned for nodes the deparser does not print.
var errNoDeparse = errors.New("sqldump: cannot deparse")

// deparseNode prints an expression as libpg_query's deparser prints it in a
// select list. STUB until deparse.go is written: string constants print as
// their value, everything else fails.
func deparseNode(n *pg_query.Node) (string, error) {
	if c := n.GetAConst(); c != nil && c.GetSval() != nil {
		return c.GetSval().GetSval(), nil
	}
	return "", errNoDeparse
}
