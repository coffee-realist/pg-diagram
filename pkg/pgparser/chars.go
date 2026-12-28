package pgparser

// Character classes and comments of scan.l for the lexer. The preprocessor
// of internal/source/sqldump has its own copy.

// skipBlockComment returns the offset after the */ that closes a comment
// whose body starts at i, or -1 when the text ends first; PostgreSQL
// comments nest.
func skipBlockComment(b string, i int) int {
	depth := 1
	for i < len(b) {
		switch {
		case b[i] == '/' && i+1 < len(b) && b[i+1] == '*':
			depth++
			i += 2
		case b[i] == '*' && i+1 < len(b) && b[i+1] == '/':
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return -1
}

// identStart reports whether c may start an unquoted identifier; bytes of
// multi-byte UTF-8 characters count as letters, as in the PostgreSQL scanner.
func identStart(c byte) bool {
	return c == '_' || c >= 0x80 || (c|0x20 >= 'a' && c|0x20 <= 'z')
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}
