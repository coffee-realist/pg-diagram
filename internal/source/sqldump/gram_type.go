package sqldump

import pg_query "pgdiagram/internal/pgast"

// typeName parses Typename. STUB until gram_type.go is written: a possibly
// qualified name with optional modifiers in parentheses and array brackets.
func (g *gram) typeName() (*pg_query.TypeName, error) {
	start := g.peek()
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	tn := &pg_query.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)}
	if g.acceptSelf("(") {
		for depth := 1; depth > 0 && !g.atEOF(); {
			switch t := g.next(); {
			case t.kind == tSelf && t.str == "(":
				depth++
			case t.kind == tSelf && t.str == ")":
				depth--
			}
		}
	}
	for g.acceptSelf("[") {
		for !g.atEOF() && !g.acceptSelf("]") {
			g.next()
		}
		tn.ArrayBounds = append(tn.ArrayBounds, pg_query.MakeIntNode(-1))
	}
	return tn, nil
}
