package sqldump

import pg_query "pgdiagram/internal/pgast"

// aExpr parses a_expr. STUB until gram_expr.go is written: it skips tokens
// to a comma, a closing parenthesis or the end at depth zero and returns
// the text as a string constant.
func (g *gram) aExpr() (*pg_query.Node, error) { return g.skipExpr(nil) }

// bExpr parses b_expr, the restricted expression of column DEFAULT clauses.
// STUB: like aExpr, but it also stops before the keywords that may follow a
// DEFAULT in a column definition.
func (g *gram) bExpr() (*pg_query.Node, error) {
	return g.skipExpr(map[string]bool{
		"not": true, "null": true, "constraint": true, "check": true, "default": true,
		"unique": true, "primary": true, "references": true, "generated": true, "collate": true,
	})
}

// selectStmt parses SelectStmt: a SELECT, VALUES or set operation, with
// WITH, ORDER BY, LIMIT and the rest, possibly in parentheses. STUB: it
// skips to the end and returns an empty SelectStmt.
func (g *gram) selectStmt() (*pg_query.Node, error) {
	for !g.atEOF() && !g.isSelf(";") {
		g.next()
	}
	return &pg_query.Node{Node: &pg_query.Node_SelectStmt{SelectStmt: &pg_query.SelectStmt{
		LimitOption: pg_query.LimitOption_LIMIT_OPTION_DEFAULT, Op: pg_query.SetOperation_SETOP_NONE,
	}}}, nil
}

func (g *gram) skipExpr(stop map[string]bool) (*pg_query.Node, error) {
	start := g.peek()
	end := start
	for depth := 0; !g.atEOF(); {
		t := g.peek()
		if depth == 0 && (t.kind == tSelf && (t.str == "," || t.str == ")" || t.str == ";") || stop[t.str] && t.kind != tQIdent) {
			break
		}
		if t.kind == tSelf && (t.str == "(" || t.str == "[") {
			depth++
		}
		if t.kind == tSelf && (t.str == ")" || t.str == "]") {
			depth--
		}
		end = g.next()
	}
	if end == start && g.peek().pos == start.pos {
		return nil, g.syntaxError()
	}
	return pg_query.MakeAConstStrNode(g.src[start.pos:end.end], loc(start)), nil
}
