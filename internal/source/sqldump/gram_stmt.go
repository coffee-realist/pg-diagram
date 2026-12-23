package sqldump

import pg_query "pgdiagram/internal/pgast"

// statement parses one statement. STUB until gram_stmt.go is written: every
// statement is skipped to its end and ignored.
func (g *gram) statement() (*pg_query.Node, error) {
	for !g.atEOF() && !g.isSelf(";") {
		g.next()
	}
	return nil, nil
}
