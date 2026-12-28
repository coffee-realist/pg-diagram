package pgparser

// splitStatements cuts input into statements with the same result as
// libpg_query's pg_query_split_with_scanner. The rules, as observed on that
// function:
//
//   - The whole input is scanned as PostgreSQL's core scanner scans it, so an
//     unterminated literal or comment, or any other scanner error anywhere in
//     the input, fails the call even after the last statement.
//   - Parentheses are counted as "(" minus ")"; the count may go negative,
//     and square brackets do not count. A semicolon cuts only at count zero.
//   - A part runs from just after the previous cutting semicolon (or the start
//     of the input) to just before the next one, blanks and comments
//     included; the text after the last cutting semicolon is a part too, but
//     only when the count is zero at the end of the input.
//   - A part is kept only when it holds a keyword of any category, reserved
//     or not, anywhere in it, also inside parentheses: parts of identifiers,
//     literals and operators alone, and empty parts, are dropped.
//   - Nothing else is special: BEGIN ATOMIC bodies are cut at their
//     semicolons, and UESCAPE is a keyword of its own.
func splitStatements(input string) ([]string, error) {
	l := &lexer{src: input, raw: true}
	var parts []string
	start, depth, keyword := 0, 0, false
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		switch {
		case t.kind == tEOF:
			if depth == 0 && keyword {
				parts = append(parts, input[start:])
			}
			return parts, nil
		case t.kind != tSelf:
		case t.str == "(":
			depth++
		case t.str == ")":
			depth--
		case t.str == ";" && depth == 0:
			if keyword {
				parts = append(parts, input[start:t.pos])
			}
			start, keyword = t.end, false
			continue
		}
		keyword = keyword || l.keyword
	}
}
