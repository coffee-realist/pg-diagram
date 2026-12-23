package sqldump

import (
	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// splitScan cuts input into statements as pg_query_split_with_scanner of
// libpg_query does, but from the tokens of the scanner: that C function is
// missing from the WebAssembly build, so both builds use this port. A
// statement ends at a semicolon outside parentheses that follows a keyword;
// a semicolon after no keyword (an empty statement) only moves the start.
// The parts keep their surrounding blanks and exclude the semicolons.
func splitScan(input string) ([]string, error) {
	res, err := pg.scan(input)
	if err != nil {
		return nil, err
	}
	var parts []string
	// parens may go negative after a stray ')', and then no semicolon ends
	// a statement any more, as with the C function's unsigned counter.
	start, parens, keyword := 0, 0, false
	for _, t := range res.GetTokens() {
		switch tok := t.GetToken(); {
		case t.GetKeywordKind() != pg_query.KeywordKind_NO_KEYWORD:
			keyword = true
		case tok == pg_query.Token_ASCII_40: // (
			parens++
		case tok == pg_query.Token_ASCII_41: // )
			parens--
		case tok == pg_query.Token_ASCII_59 && parens == 0: // ;
			if keyword {
				parts = append(parts, input[start:t.GetStart()])
				keyword = false
			}
			start = int(t.GetStart()) + 1
		}
	}
	if keyword && parens == 0 {
		parts = append(parts, input[start:])
	}
	return parts, nil
}
