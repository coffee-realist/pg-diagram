package pgparser

// splitStatements cuts input into statements as libpg_query's
// pg_query_split_with_scanner does: a statement ends at a semicolon outside
// parentheses that follows a keyword, and a semicolon after no keyword (an
// empty statement, or one of bare identifiers) only moves the start, so such
// text is dropped. The parts keep their surrounding blanks and exclude the
// semicolons. A scanner error (an unterminated literal) fails the split.
func splitStatements(input string) ([]string, error) {
	l := &lexer{src: input}
	var parts []string
	// parens may go negative after a stray ')', and then no semicolon ends a
	// statement any more, as with the C function's unsigned counter.
	start, parens, keyword := 0, 0, false
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		switch {
		case l.keyword:
			keyword = true
		case t.kind == tSelf && t.str == "(":
			parens++
		case t.kind == tSelf && t.str == ")":
			parens--
		case (t.kind == tSelf && t.str == ";" || t.kind == tEOF) && parens == 0:
			if keyword {
				parts = append(parts, input[start:t.pos])
				keyword = false
			}
			start = t.pos + 1
		}
		if t.kind == tEOF {
			return parts, nil
		}
	}
}
