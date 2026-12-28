package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// selectStmt prints a SELECT, VALUES or set operation. It is the hook of
// the subqueries of expressions (SubLink) and of printSelect; until the
// statement printer is written it fails.
func (p *printer) selectStmt(s *pgast.SelectStmt) {
	p.failNode(s)
}
