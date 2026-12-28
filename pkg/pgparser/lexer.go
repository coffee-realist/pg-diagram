package pgparser

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// tokKind classifies tokens the way the PostgreSQL scanner (scan.l) does.
type tokKind uint8

const (
	tEOF     tokKind = iota
	tIdent           // unquoted identifier or unreserved keyword, lower-cased
	tKeyword         // reserved, column-name or type/function keyword, lower-cased
	tQIdent          // quoted identifier
	tString          // string constant; str holds the value
	tBitStr          // bit string constant: "b0101" or "x1F"
	tInt             // integer constant that fits int32
	tFloat           // other numeric constant, as written
	tParam           // $n
	tOp              // generic operator such as || or ->>
	tSelf            // punctuation and the operators with tokens of their own
)

// token is one lexical token. pos and end are byte offsets in the text.
type token struct {
	kind tokKind
	kw   kwCategory
	str  string
	ival int64
	pos  int
	end  int
}

// SyntaxError is a scanner or parser error, worded as PostgreSQL words it
// and reported at the token where PostgreSQL reports it.
type SyntaxError struct {
	Pos int    // byte offset of the error in the parsed text; -1 when unknown
	Msg string // such as `syntax error at or near "FROM"`
}

func (e *SyntaxError) Error() string { return e.Msg }

// maxIdentLen is NAMEDATALEN-1: PostgreSQL truncates longer identifiers.
const maxIdentLen = 63

// lexer scans SQL text. It works on the whole text for splitting and on one
// statement for parsing.
type lexer struct {
	src string
	pos int
	// keyword reports whether the last token was a keyword of any category,
	// for the splitter.
	keyword bool
	// raw scans as PostgreSQL's core scanner does, for the splitter: the
	// UESCAPE clause and the escapes of U&'...' and U&"..." are left to the
	// grammar, so UESCAPE is a keyword of its own and a bad escape is no error.
	raw bool
}

// next returns the next token or a scanner error.
func (l *lexer) next() (token, *SyntaxError) {
	l.keyword = false
	if err := l.skipSpace(); err != nil {
		return token{}, err
	}
	s := l.src
	start := l.pos
	if start >= len(s) {
		return token{kind: tEOF, pos: start, end: start}, nil
	}
	c := s[start]
	switch {
	case c == '\'':
		return l.quoted(start, start+1, 'q')
	case c == '"':
		return l.quotedIdent(start, start+1, false)
	case c == '$':
		return l.dollar(start)
	case isDigit(c) || (c == '.' && start+1 < len(s) && isDigit(s[start+1])):
		return l.number(start)
	case identStart(c):
		return l.word(start)
	}
	return l.operator(start)
}

// skipSpace skips white space and comments.
func (l *lexer) skipSpace() *SyntaxError {
	s := l.src
	for l.pos < len(s) {
		c := s[l.pos]
		switch {
		case isSpace(c):
			l.pos++
		case c == '-' && l.pos+1 < len(s) && s[l.pos+1] == '-':
			l.pos = strings.IndexByte(s[l.pos:]+"\n", '\n') + l.pos
		case c == '/' && l.pos+1 < len(s) && s[l.pos+1] == '*':
			end := skipBlockComment(s, l.pos+2)
			if end < 0 {
				return l.errorAt(l.pos, "unterminated /* comment")
			}
			l.pos = end
		default:
			return nil
		}
	}
	return nil
}

// errorAt reports a scanner error. Like scanner_yyerror it quotes the rest of
// the text from the offending token on.
func (l *lexer) errorAt(pos int, msg string) *SyntaxError {
	if pos >= len(l.src) {
		return &SyntaxError{Pos: pos, Msg: msg + " at end of input"}
	}
	return &SyntaxError{Pos: pos, Msg: msg + ` at or near "` + l.src[pos:] + `"`}
}

// errorSpan reports msg at the scanner token s[pos:end], for errors whose
// token the scanner has already delimited.
func (l *lexer) errorSpan(pos, end int, msg string) *SyntaxError {
	return &SyntaxError{Pos: pos, Msg: msg + ` at or near "` + l.src[pos:end] + `"`}
}

// word scans an identifier or keyword, or the prefix of E'...', B'...', X'...', N'...'
// and U&'...' / U&"..." literals.
func (l *lexer) word(start int) (token, *SyntaxError) {
	s := l.src
	if start+1 < len(s) && s[start+1] == '\'' {
		switch s[start] | 0x20 {
		case 'e':
			return l.quoted(start, start+2, 'e')
		case 'b':
			return l.quoted(start, start+2, 'b')
		case 'x':
			return l.quoted(start, start+2, 'x')
		case 'n':
			// N'...' is a string preceded by an internal NCHAR keyword.
			l.pos = start + 1
			l.keyword = true
			return token{kind: tKeyword, kw: kwColName, str: "nchar", pos: start, end: start + 1}, nil
		}
	}
	if start+2 < len(s) && s[start]|0x20 == 'u' && s[start+1] == '&' {
		switch s[start+2] {
		case '\'':
			return l.quoted(start, start+3, 'u')
		case '"':
			return l.quotedIdent(start, start+3, true)
		}
	}
	j := start + 1
	for j < len(s) && (identStart(s[j]) || isDigit(s[j]) || s[j] == '$') {
		j++
	}
	l.pos = j
	text := s[start:j]
	lower := downcase(text)
	if cat, ok := keywordCategories[lower]; ok {
		l.keyword = true
		return token{kind: tKeyword, kw: cat, str: lower, pos: start, end: j}, nil
	}
	l.keyword = unreservedKeywords[lower]
	return token{kind: tIdent, str: truncateIdent(lower), pos: start, end: j}, nil
}

// downcase lower-cases ASCII letters only, as PostgreSQL does for
// identifiers in multi-byte encodings.
func downcase(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for k := i; k < len(b); k++ {
				if b[k] >= 'A' && b[k] <= 'Z' {
					b[k] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// truncateIdent cuts an identifier to maxIdentLen bytes without splitting a
// UTF-8 character.
func truncateIdent(s string) string {
	if len(s) <= maxIdentLen {
		return s
	}
	n := maxIdentLen
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// quoted scans a string constant whose body starts at body. kind is 'q'
// (plain), 'e' (backslash escapes), 'b', 'x' (bit strings) or 'u' (Unicode
// escapes). Strings separated by white space that holds a line break are
// one constant, as in SQL.
func (l *lexer) quoted(start, body int, kind byte) (token, *SyntaxError) {
	s := l.src
	var val strings.Builder
	i := body
	for {
		closed := false
		for i < len(s) {
			c := s[i]
			if c == '\'' {
				// A doubled quote stands for one, except in a bit string,
				// which the first quote ends, as in PostgreSQL.
				if i+1 < len(s) && s[i+1] == '\'' && kind != 'b' && kind != 'x' {
					val.WriteByte('\'')
					i += 2
					continue
				}
				i++
				closed = true
				break
			}
			if c == '\\' && kind == 'e' {
				n, err := unescape(s, i, &val)
				if err != "" {
					return token{}, l.errorAt(i, err)
				}
				i = n
				continue
			}
			val.WriteByte(c)
			i++
		}
		if !closed {
			msg := "unterminated quoted string"
			switch kind {
			case 'b':
				msg = "unterminated bit string literal"
			case 'x':
				msg = "unterminated hexadecimal string literal"
			}
			return token{}, l.errorAt(start, msg)
		}
		next, ok := continuation(s, i)
		if !ok {
			break
		}
		i = next + 1
	}
	l.pos = i
	v := val.String()
	switch kind {
	case 'b', 'x':
		return token{kind: tBitStr, str: string(kind) + v, pos: start, end: i}, nil
	case 'e':
		if !utf8.ValidString(v) {
			return token{}, l.errorAt(start, "invalid byte sequence for encoding \"UTF8\"")
		}
	case 'u':
		if l.raw {
			break
		}
		esc, err := l.uescape()
		if err != nil {
			return token{}, err
		}
		dec, msg := decodeUnicode(v, esc)
		if msg != "" {
			return token{}, l.errorAt(start, msg)
		}
		v = dec
	}
	return token{kind: tString, str: v, pos: start, end: l.pos}, nil
}

// continuation returns the offset of the quote that continues a string
// ending at i: only white space, with at least one line break, and "--"
// comments may come between.
func continuation(s string, i int) (int, bool) {
	newline := false
	for i < len(s) {
		switch c := s[i]; {
		case c == '\n' || c == '\r':
			newline = true
			i++
		case c == ' ' || c == '\t' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-' && newline:
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				return 0, false
			}
			i += j
		case c == '\'' && newline:
			return i, true
		default:
			return 0, false
		}
	}
	return 0, false
}

// unescape decodes the backslash escape at s[i] of an E'...' string into val
// and returns the offset after it, or an error message.
func unescape(s string, i int, val *strings.Builder) (int, string) {
	if i+1 >= len(s) {
		val.WriteByte('\\')
		return i + 1, ""
	}
	c := s[i+1]
	switch c {
	case 'b':
		val.WriteByte('\b')
	case 'f':
		val.WriteByte('\f')
	case 'n':
		val.WriteByte('\n')
	case 'r':
		val.WriteByte('\r')
	case 't':
		val.WriteByte('\t')
	case 'v':
		val.WriteByte('\v')
	case '0', '1', '2', '3', '4', '5', '6', '7':
		n, j := 0, i+1
		for ; j < len(s) && j < i+4 && s[j] >= '0' && s[j] <= '7'; j++ {
			n = n*8 + int(s[j]-'0')
		}
		if byte(n) == 0 {
			return 0, "invalid byte sequence for encoding \"UTF8\": 0x00"
		}
		val.WriteByte(byte(n))
		return j, ""
	case 'x':
		n, j := 0, i+2
		for ; j < len(s) && j < i+4 && isHex(s[j]); j++ {
			n = n*16 + hexVal(s[j])
		}
		if j == i+2 {
			val.WriteByte('x')
			return j, ""
		}
		if n == 0 {
			return 0, "invalid byte sequence for encoding \"UTF8\": 0x00"
		}
		val.WriteByte(byte(n))
		return j, ""
	case 'u', 'U':
		width := 4
		if c == 'U' {
			width = 8
		}
		j := i + 2
		if j+width > len(s) {
			return 0, "invalid Unicode escape"
		}
		r, err := strconv.ParseUint(s[j:j+width], 16, 32)
		if err != nil {
			return 0, "invalid Unicode escape"
		}
		j += width
		if r >= 0xD800 && r <= 0xDBFF {
			// A surrogate pair: the low half must follow as \uXXXX.
			if j+6 > len(s) || s[j] != '\\' || s[j+1] != 'u' {
				return 0, "invalid Unicode surrogate pair"
			}
			lo, err := strconv.ParseUint(s[j+2:j+6], 16, 32)
			if err != nil || lo < 0xDC00 || lo > 0xDFFF {
				return 0, "invalid Unicode surrogate pair"
			}
			r = (r-0xD800)<<10 + (lo - 0xDC00) + 0x10000
			j += 6
		}
		if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
			return 0, "invalid Unicode escape value"
		}
		val.WriteRune(rune(r))
		return j, ""
	default:
		val.WriteByte(c)
	}
	return i + 2, ""
}

// uescape reads an optional UESCAPE 'c' clause after a U&'...' or U&"..." literal
// and returns the escape character.
func (l *lexer) uescape() (byte, *SyntaxError) {
	save := l.pos
	if l.skipSpace() != nil {
		l.pos = save
		return '\\', nil
	}
	s := l.src
	if len(s)-l.pos < 7 || downcase(s[l.pos:l.pos+7]) != "uescape" ||
		(l.pos+7 < len(s) && (identStart(s[l.pos+7]) || isDigit(s[l.pos+7]))) {
		l.pos = save
		return '\\', nil
	}
	at := l.pos
	l.pos += 7
	if l.skipSpace() != nil || l.pos+2 >= len(s) || s[l.pos] != '\'' || s[l.pos+2] != '\'' {
		return 0, l.errorAt(at, "invalid Unicode escape character")
	}
	esc := s[l.pos+1]
	if isHex(esc) || esc == '+' || esc == '\'' || esc == '"' || isSpace(esc) {
		return 0, l.errorAt(at, "invalid Unicode escape character")
	}
	l.pos += 3
	return esc, nil
}

// decodeUnicode decodes the escapes of a U&'...' or U&"..." body: esc followed by
// four hex digits, esc + and six hex digits, or a doubled esc.
func decodeUnicode(v string, esc byte) (string, string) {
	var b strings.Builder
	for i := 0; i < len(v); {
		if v[i] != esc {
			b.WriteByte(v[i])
			i++
			continue
		}
		if i+1 < len(v) && v[i+1] == esc {
			b.WriteByte(esc)
			i += 2
			continue
		}
		width, j := 4, i+1
		if j < len(v) && v[j] == '+' {
			width, j = 6, j+1
		}
		if j+width > len(v) {
			return "", "invalid Unicode escape"
		}
		r, err := strconv.ParseUint(v[j:j+width], 16, 32)
		if err != nil {
			return "", "invalid Unicode escape"
		}
		j += width
		if r >= 0xD800 && r <= 0xDBFF {
			if j+5 > len(v) || v[j] != esc {
				return "", "invalid Unicode surrogate pair"
			}
			lo, err := strconv.ParseUint(v[j+1:j+5], 16, 32)
			if err != nil || lo < 0xDC00 || lo > 0xDFFF {
				return "", "invalid Unicode surrogate pair"
			}
			r = (r-0xD800)<<10 + (lo - 0xDC00) + 0x10000
			j += 5
		}
		if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
			return "", "invalid Unicode escape value"
		}
		b.WriteRune(rune(r))
		i = j
	}
	return b.String(), ""
}

// quotedIdent scans a quoted identifier whose body starts at body.
func (l *lexer) quotedIdent(start, body int, unicode bool) (token, *SyntaxError) {
	s := l.src
	var val strings.Builder
	i := body
	for {
		if i >= len(s) {
			return token{}, l.errorAt(start, "unterminated quoted identifier")
		}
		if s[i] == '"' {
			if i+1 < len(s) && s[i+1] == '"' {
				val.WriteByte('"')
				i += 2
				continue
			}
			i++
			break
		}
		val.WriteByte(s[i])
		i++
	}
	l.pos = i
	v := val.String()
	if v == "" {
		// The scanner quotes the text of the token, not the rest of the
		// input: flex has cut yytext after the closing quote.
		return token{}, &SyntaxError{Pos: start, Msg: `zero-length delimited identifier at or near "` + s[start:i] + `"`}
	}
	if unicode && !l.raw {
		esc, err := l.uescape()
		if err != nil {
			return token{}, err
		}
		dec, msg := decodeUnicode(v, esc)
		if msg != "" {
			return token{}, l.errorAt(start, msg)
		}
		v = dec
	}
	return token{kind: tQIdent, str: truncateIdent(v), pos: start, end: l.pos}, nil
}

// dollar scans a dollar-quoted string, a parameter $n, or a lone $.
func (l *lexer) dollar(start int) (token, *SyntaxError) {
	s := l.src
	j := start + 1
	if j < len(s) && isDigit(s[j]) {
		for j < len(s) && isDigit(s[j]) {
			j++
		}
		// libpg_query 17 does not check for junk after a parameter as
		// PostgreSQL's scanner does: "$1a" is $1 followed by a.
		n, err := strconv.ParseInt(s[start+1:j], 10, 32)
		if err != nil {
			return token{}, l.errorAt(start, "parameter number too large")
		}
		l.pos = j
		return token{kind: tParam, ival: n, str: s[start:j], pos: start, end: j}, nil
	}
	if j < len(s) && identStart(s[j]) {
		for j < len(s) && (identStart(s[j]) || isDigit(s[j])) {
			j++
		}
	}
	if j >= len(s) || s[j] != '$' {
		// Not a delimiter: the scanner returns the $ alone.
		l.pos = start + 1
		return token{kind: tSelf, str: "$", pos: start, end: start + 1}, nil
	}
	tag := s[start : j+1]
	k := strings.Index(s[j+1:], tag)
	if k < 0 {
		return token{}, l.errorAt(start, "unterminated dollar-quoted string")
	}
	l.pos = j + 1 + k + len(tag)
	return token{kind: tString, str: s[j+1 : j+1+k], pos: start, end: l.pos}, nil
}

// number scans a numeric constant. Integers that fit int32 become tInt; the
// rest keep their text as tFloat, as the PostgreSQL scanner does.
func (l *lexer) number(start int) (token, *SyntaxError) {
	s := l.src
	j := start
	isInt := true
	base := 10
	if s[j] == '0' && j+1 < len(s) && strings.IndexByte("xXoObB", s[j+1]) >= 0 {
		switch s[j+1] | 0x20 {
		case 'x':
			base = 16
		case 'o':
			base = 8
		default:
			base = 2
		}
		k := scanDigits(s, j+2, base)
		if k == j+2 {
			return token{}, l.errorAt(start, "invalid "+map[int]string{16: "hexadecimal", 8: "octal", 2: "binary"}[base]+" integer")
		}
		j = k
	} else {
		j = scanDigits(s, j, 10)
		if j < len(s) && s[j] == '.' && (j+1 >= len(s) || s[j+1] != '.') {
			isInt = false
			j = scanDigits(s, j+1, 10)
		}
		if j < len(s) && (s[j] == 'e' || s[j] == 'E') {
			k := j + 1
			if k < len(s) && (s[k] == '+' || s[k] == '-') {
				k++
			}
			if e := scanDigits(s, k, 10); e > k {
				isInt = false
				j = e
			} else if k > j+1 {
				// realfail: the scanner's token ends at the sign.
				return token{}, l.errorSpan(start, k, "trailing junk after numeric literal")
			}
		}
	}
	if e := junkEnd(s, start, j); e > 0 {
		return token{}, l.errorSpan(start, e, "trailing junk after numeric literal")
	}
	l.pos = j
	text := s[start:j]
	if isInt {
		digits := strings.ReplaceAll(text, "_", "")
		if base != 10 {
			digits = digits[2:]
		}
		if n, err := strconv.ParseInt(digits, base, 32); err == nil {
			return token{kind: tInt, ival: n, str: text, pos: start, end: j}, nil
		}
	}
	return token{kind: tFloat, str: text, pos: start, end: j}, nil
}

// junkEnd returns the end of integer_junk and its kin, a decimal number with
// an identifier after it, when that match is longer than the number scanned
// from start to j, or -1. As flex takes the longest match, the identifier may
// start inside the number: at the _ of 1_000$, the e of 1e5$ or the x of
// 0x1F$, but not past the dot of 1_0.5$.
func junkEnd(s string, start, j int) int {
	for p := start + 1; p <= j && p < len(s); p++ {
		if !identStart(s[p]) || (p < j && !isDigit(s[p-1])) {
			continue
		}
		e := p
		for e < len(s) && (identStart(s[e]) || isDigit(s[e]) || s[e] == '$') {
			e++
		}
		if e > j {
			return e
		}
	}
	return -1
}

// scanDigits returns the end of a run of digits of base starting at i, with
// single underscores allowed between digits.
func scanDigits(s string, i, base int) int {
	ok := func(c byte) bool {
		switch base {
		case 16:
			return isHex(c)
		case 8:
			return c >= '0' && c <= '7'
		case 2:
			return c == '0' || c == '1'
		}
		return isDigit(c)
	}
	j := i
	for j < len(s) {
		switch {
		case ok(s[j]):
			j++
		case s[j] == '_' && j > i && j+1 < len(s) && ok(s[j+1]):
			j += 2
		default:
			return j
		}
	}
	return j
}

func isHex(c byte) bool {
	return isDigit(c) || (c|0x20 >= 'a' && c|0x20 <= 'f')
}

func hexVal(c byte) int {
	if isDigit(c) {
		return int(c - '0')
	}
	return int(c|0x20-'a') + 10
}

const opChars = "~!@#^&|`?+-*/%<>="

// operator scans punctuation and operators following the rules of scan.l:
// the longest run of operator characters, cut before an embedded comment
// start, and without trailing + or - unless the operator has a character
// that SQL operators do not use.
func (l *lexer) operator(start int) (token, *SyntaxError) {
	s := l.src
	c := s[start]
	two := ""
	if start+1 < len(s) {
		two = s[start : start+2]
	}
	switch two {
	case "::", "..", ":=":
		l.pos = start + 2
		return token{kind: tSelf, str: two, pos: start, end: start + 2}, nil
	}
	if strings.IndexByte(opChars, c) < 0 {
		// Punctuation, and any other byte, which the grammar then rejects.
		l.pos = start + 1
		return token{kind: tSelf, str: s[start : start+1], pos: start, end: start + 1}, nil
	}
	j := start
	for j < len(s) && strings.IndexByte(opChars, s[j]) >= 0 {
		j++
	}
	op := s[start:j]
	if k := commentStart(op); k > 0 {
		op = op[:k]
	}
	if len(op) > 1 && (op[len(op)-1] == '+' || op[len(op)-1] == '-') &&
		!strings.ContainsAny(op[:len(op)-1], "~!@#^&|`?%") {
		for len(op) > 1 && (op[len(op)-1] == '+' || op[len(op)-1] == '-') {
			op = op[:len(op)-1]
		}
	}
	l.pos = start + len(op)
	tok := token{kind: tOp, str: op, pos: start, end: l.pos}
	switch op {
	case "+", "-", "*", "/", "%", "^", "<", ">", "=", "<=", ">=", "<>", "=>":
		tok.kind = tSelf
	case "!=":
		tok.kind, tok.str = tSelf, "<>"
	}
	if len(op) >= 64 {
		return token{}, l.errorAt(start, "operator too long")
	}
	return tok, nil
}

// commentStart returns the offset of the first "/*" or "--" in an operator,
// or -1.
func commentStart(op string) int {
	a, b := strings.Index(op, "/*"), strings.Index(op, "--")
	switch {
	case a < 0:
		return b
	case b < 0:
		return a
	}
	return min(a, b)
}

// tokenize scans a whole statement.
func tokenize(src string) ([]token, *SyntaxError) {
	l := &lexer{src: src}
	var toks []token
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		toks = append(toks, t)
		if t.kind == tEOF {
			return toks, nil
		}
	}
}
