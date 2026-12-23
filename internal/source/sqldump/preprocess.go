package sqldump

import (
	"bytes"
)

// preprocess blanks out what the server-side parser cannot read: psql
// meta-commands (\connect, \restrict, ...) and the data of COPY ... FROM stdin.
// It follows the lexical structure of SQL - quoted strings and identifiers,
// dollar quotes, nested comments - so that text which only looks like a COPY
// or a meta-command inside a literal or a comment is kept. A meta-command is a
// line that starts with a backslash outside any literal; COPY ... FROM stdin
// is recognised as a whole statement, in any case and with any options.
// Blanked text is removed up to its line breaks, so line numbers stay right.
// NUL bytes, which would cut the text short at the C boundary, become spaces.
func preprocess(src []byte) string {
	buf := make([]byte, len(src))
	for i, c := range src {
		if c == 0 {
			c = ' '
		}
		buf[i] = c
	}
	pp := preprocessor{buf: buf}
	pp.run()
	return string(pp.compact())
}

// preprocessor scans buf once. Blanked bytes are set to NUL, which cannot
// occur otherwise, and dropped by compact.
type preprocessor struct {
	buf []byte

	// The current statement: offset of its first token (-1 before it),
	// parenthesis depth, number of tokens, and what decides a COPY FROM stdin.
	stmtStart int
	depth     int
	tokens    int
	isCopy    bool // the first token is the word COPY
	prevFrom  bool // the previous token is FROM at depth 0
	fromStdin bool // FROM STDIN appeared at depth 0
}

func (pp *preprocessor) run() {
	b := pp.buf
	pp.reset()
	for i := 0; i < len(b); {
		if i == 0 || b[i-1] == '\n' {
			if end, ok := metaCommand(b, i); ok {
				pp.blank(i, end)
				i = end
				continue
			}
		}
		c := b[i]
		switch {
		case isSpace(c):
			i++
		case c == '-' && i+1 < len(b) && b[i+1] == '-':
			i = lineEnd(b, i)
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			i = skipBlockComment(b, i+2)
		case c == '\'':
			pp.other(i)
			i = skipString(b, i+1, false)
		case c == '"':
			pp.other(i)
			i = skipQuotedIdent(b, i+1)
		case c == '$':
			pp.other(i)
			i = skipDollar(b, i)
		case c == '(':
			pp.other(i)
			pp.depth++
			i++
		case c == ')':
			pp.other(i)
			pp.depth = max(pp.depth-1, 0)
			i++
		case c == ';':
			i = pp.endStatement(i)
		case identStart(c):
			j := i + 1
			for j < len(b) && (identStart(b[j]) || isDigit(b[j]) || b[j] == '$') {
				j++
			}
			if j-i == 1 && (c == 'e' || c == 'E') && j < len(b) && b[j] == '\'' {
				// E'...': a string with backslash escapes.
				pp.other(i)
				i = skipString(b, j+1, true)
				continue
			}
			pp.word(i, b[i:j])
			i = j
		default:
			pp.other(i)
			i++
		}
	}
}

func (pp *preprocessor) reset() {
	pp.stmtStart, pp.depth, pp.tokens = -1, 0, 0
	pp.isCopy, pp.prevFrom, pp.fromStdin = false, false, false
}

func (pp *preprocessor) other(at int) {
	if pp.stmtStart < 0 {
		pp.stmtStart = at
	}
	pp.tokens++
	pp.prevFrom = false
}

func (pp *preprocessor) word(at int, w []byte) {
	first := pp.tokens == 0
	prevFrom := pp.prevFrom
	pp.other(at)
	if first {
		pp.isCopy = bytes.EqualFold(w, []byte("copy"))
	}
	if pp.depth == 0 {
		if prevFrom && bytes.EqualFold(w, []byte("stdin")) {
			pp.fromStdin = true
		}
		pp.prevFrom = bytes.EqualFold(w, []byte("from"))
	}
}

// endStatement handles the semicolon at i and returns where scanning goes
// on. After COPY ... FROM stdin the data starts on the next line and ends
// with a line holding only `\.`; the statement and the data are blanked.
func (pp *preprocessor) endStatement(i int) int {
	next := i + 1
	if pp.isCopy && pp.fromStdin {
		next = copyDataEnd(pp.buf, lineEnd(pp.buf, i))
		pp.blank(pp.stmtStart, next)
	}
	pp.reset()
	return next
}

// blank marks buf[from:to] for removal except its line breaks.
func (pp *preprocessor) blank(from, to int) {
	for k := from; k < to; k++ {
		if c := pp.buf[k]; c != '\n' && c != '\r' {
			pp.buf[k] = 0
		}
	}
}

// compact drops the blanked bytes in place.
func (pp *preprocessor) compact() []byte {
	w := 0
	for _, c := range pp.buf {
		if c != 0 {
			pp.buf[w] = c
			w++
		}
	}
	return pp.buf[:w]
}

// metaCommand reports whether the line at start is a psql meta-command and
// returns the offset of its line break (or of the end of the input).
func metaCommand(b []byte, start int) (int, bool) {
	j := start
	for j < len(b) && (b[j] == ' ' || b[j] == '\t') {
		j++
	}
	if j < len(b) && b[j] == '\\' {
		return lineEnd(b, j), true
	}
	return 0, false
}

// lineEnd returns the offset of the first line break at or after i, or
// len(b).
func lineEnd(b []byte, i int) int {
	if j := bytes.IndexByte(b[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(b)
}

// copyDataEnd returns the end of the COPY data that follows the line break
// at nl: the line break of the `\.` line, or len(b) when there is none.
func copyDataEnd(b []byte, nl int) int {
	for pos := nl + 1; pos < len(b); {
		end := lineEnd(b, pos)
		if bytes.Equal(bytes.TrimRight(b[pos:end], "\r"), []byte(`\.`)) {
			return end
		}
		pos = end + 1
	}
	return len(b)
}

// skipBlockComment returns the offset after the */ that closes a comment
// whose body starts at i; PostgreSQL comments nest.
func skipBlockComment(b []byte, i int) int {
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
	return len(b)
}

// skipString returns the offset after the quote that closes a string whose
// body starts at i. A doubled quote stands for one quote; with escapes (in
// E'...') a backslash also escapes the next byte.
func skipString(b []byte, i int, escapes bool) int {
	for i < len(b) {
		switch {
		case escapes && b[i] == '\\':
			i += 2
		case b[i] == '\'':
			if i+1 < len(b) && b[i+1] == '\'' {
				i += 2
				continue
			}
			return i + 1
		default:
			i++
		}
	}
	return len(b)
}

// skipQuotedIdent returns the offset after the quote that closes a quoted
// identifier whose body starts at i.
func skipQuotedIdent(b []byte, i int) int {
	for i < len(b) {
		if b[i] == '"' {
			if i+1 < len(b) && b[i+1] == '"' {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return len(b)
}

// skipDollar skips a dollar-quoted string $tag$...$tag$ starting at i, or
// just the $ of a parameter such as $1.
func skipDollar(b []byte, i int) int {
	j := i + 1
	if j < len(b) && identStart(b[j]) {
		for j < len(b) && (identStart(b[j]) || isDigit(b[j])) {
			j++
		}
	}
	if j >= len(b) || b[j] != '$' {
		return i + 1
	}
	tag := b[i : j+1]
	if k := bytes.Index(b[j+1:], tag); k >= 0 {
		return j + 1 + k + len(tag)
	}
	return len(b)
}

// identStart reports whether c may start an unquoted identifier; bytes of
// multi-byte UTF-8 characters count as letters, as in the PostgreSQL scanner.
func identStart(c byte) bool {
	return c == '_' || c >= 0x80 || (c|0x20 >= 'a' && c|0x20 <= 'z')
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// countTokens counts the tokens of a statement, stopping once it passes
// limit. The count errs upwards: each character of an operator counts.
func countTokens(s []byte, limit int) int {
	n := 0
	for i := 0; i < len(s) && n <= limit; {
		c := s[i]
		switch {
		case isSpace(c):
			i++
			continue
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			i = lineEnd(s, i)
			continue
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i = skipBlockComment(s, i+2)
			continue
		case c == '\'':
			i = skipString(s, i+1, false)
		case c == '"':
			i = skipQuotedIdent(s, i+1)
		case c == '$':
			i = skipDollar(s, i)
		case isDigit(c):
			for i++; i < len(s) && (isDigit(s[i]) || identStart(s[i]) || s[i] == '.'); i++ {
			}
		case identStart(c):
			j := i + 1
			for j < len(s) && (identStart(s[j]) || isDigit(s[j]) || s[j] == '$') {
				j++
			}
			if j-i == 1 && (c == 'e' || c == 'E') && j < len(s) && s[j] == '\'' {
				j = skipString(s, j+1, true)
			}
			i = j
		default:
			i++
		}
		n++
	}
	return n
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}
