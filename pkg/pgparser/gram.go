package pgparser

import (
	"strings"

	pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The parser is a recursive-descent rendering of the parts of PostgreSQL's
// grammar (src/backend/parser/gram.y) that schema dumps use. It builds the
// same parse trees as libpg_query, so the code that interprets them is
// shared with the builds that use libpg_query itself. Its files:
//
//	gram.go        the token cursor, names and errors shared by all rules
//	gram_stmt*.go  statements: CREATE TABLE/INDEX/VIEW/TYPE, ALTER TABLE, COMMENT, SET, ...
//	gram_type.go   type names (Typename)
//	gram_expr*.go  expressions (a_expr, b_expr, c_expr), SQL/JSON and XML, SELECT
//	deparse*.go    expressions printed back as libpg_query's deparser prints them

// maxParseDepth bounds the nesting of rules, like PostgreSQL's stack depth
// check, so hostile input cannot exhaust the goroutine stack.
const maxParseDepth = 1000

// gram is the state of parsing one statement.
type gram struct {
	src   string
	toks  []token // always ends with a tEOF token
	i     int
	depth int
	// windowless is set while a func_expr_windowless is parsed, where
	// the SQL/JSON aggregates take no FILTER or OVER.
	windowless bool
	// shiftStop is 1 + the index of a keyword that ended an expression
	// without being part of it (see binaryPrec), or 0.
	shiftStop int
}

// parseSQL parses statements into a parse result as libpg_query would
// return it. Statements the parser does not know are skipped rather than
// refused: they do not describe a schema.
func parseSQL(src string) (*pg_query.ParseResult, error) {
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	g := &gram{src: src, toks: toks}
	res := &pg_query.ParseResult{Version: parserVersion}
	// As gram.y's stmtmulti: a statement starts at 0 or after the previous
	// semicolon, blanks included, and its length runs to the next semicolon
	// (0 for the last one without it).
	begin := 0
	var last *pg_query.RawStmt
	for !g.atEOF() {
		if t := g.peek(); g.acceptSelf(";") {
			if last != nil && last.StmtLen == 0 {
				last.StmtLen = int32(t.pos) - last.StmtLocation //nolint:gosec // bounded by MaxInputBytes
			}
			last, begin = nil, t.pos+1
			continue
		}
		n, err := g.statement()
		if err != nil {
			return nil, err
		}
		if !g.atEOF() && !g.isSelf(";") {
			return nil, g.syntaxError()
		}
		if n != nil {
			last = &pg_query.RawStmt{Stmt: n, StmtLocation: int32(begin)}
			res.Stmts = append(res.Stmts, last)
		}
	}
	return res, nil
}

// parserVersion is PG_VERSION_NUM of the grammar the parser follows, as
// libpg_query 17-6.2 reports it.
const parserVersion = 170007

// peek returns the current token; peekAt(1) the one after it.
func (g *gram) peek() token { return g.toks[g.i] }

func (g *gram) peekAt(n int) token {
	if g.i+n >= len(g.toks) {
		return g.toks[len(g.toks)-1]
	}
	return g.toks[g.i+n]
}

// peekFrom returns the token at index k, or the tEOF token past the end.
func (g *gram) peekFrom(k int) token {
	if k >= len(g.toks) {
		return g.toks[len(g.toks)-1]
	}
	return g.toks[k]
}

// next consumes and returns the current token; at the end it keeps
// returning the tEOF token.
func (g *gram) next() token {
	t := g.toks[g.i]
	if t.kind != tEOF {
		g.i++
	}
	return t
}

func (g *gram) atEOF() bool { return g.peek().kind == tEOF }

// isWord reports whether t is the keyword or unquoted identifier w (lower
// case). Unreserved keywords are plain identifiers to the lexer, so this
// matches them too; a quoted identifier never matches.
func isWord(t token, w string) bool {
	return (t.kind == tKeyword || t.kind == tIdent) && t.str == w
}

// is reports whether the current token is the word w; isAt looks n ahead.
func (g *gram) is(w string) bool          { return isWord(g.peek(), w) }
func (g *gram) isAt(n int, w string) bool { return isWord(g.peekAt(n), w) }

// isSelf reports whether the current token is the punctuation or operator
// s, such as "(" or "::".
func (g *gram) isSelf(s string) bool {
	t := g.peek()
	return t.kind == tSelf && t.str == s
}

// accept consumes the word w if it is next.
func (g *gram) accept(w string) bool {
	if g.is(w) {
		g.i++
		return true
	}
	return false
}

// acceptSeq consumes the words ws if they all come next, else nothing.
func (g *gram) acceptSeq(ws ...string) bool {
	for k, w := range ws {
		if !g.isAt(k, w) {
			return false
		}
	}
	g.i += len(ws)
	return true
}

func (g *gram) acceptSelf(s string) bool {
	if g.isSelf(s) {
		g.i++
		return true
	}
	return false
}

// expect consumes the words ws or fails with a syntax error at the first
// one missing.
func (g *gram) expect(ws ...string) error {
	for _, w := range ws {
		if !g.accept(w) {
			return g.syntaxError()
		}
	}
	return nil
}

func (g *gram) expectSelf(s string) error {
	if !g.acceptSelf(s) {
		return g.syntaxError()
	}
	return nil
}

// enter counts one level of rule nesting; call leave when the rule returns.
func (g *gram) enter() error {
	g.depth++
	if g.depth > maxParseDepth {
		return &SyntaxError{Pos: g.peek().pos, Msg: "stack depth limit exceeded"}
	}
	return nil
}

func (g *gram) leave() { g.depth-- }

// syntaxError reports a syntax error at the current token, worded as
// PostgreSQL words it.
func (g *gram) syntaxError() *SyntaxError { return g.syntaxErrorAt(g.peek()) }

func (g *gram) syntaxErrorAt(t token) *SyntaxError {
	if k := g.shiftStop - 1; k >= 0 && (g.toks[k].pos == t.pos || isWord(g.toks[k], "is") && isWord(t, "not") && g.peekFrom(k+1).pos == t.pos) {
		// A keyword PostgreSQL has shifted as an operator that no rule
		// took, or the NOT after an IS taken as a column label: PostgreSQL
		// fails after them (after IS NOT, for IS).
		t = g.peekFrom(k + 1)
		if isWord(g.toks[k], "is") && isWord(t, "not") {
			t = g.peekFrom(k + 2)
		}
	}
	if t.kind == tEOF {
		return &SyntaxError{Pos: t.pos, Msg: "syntax error at end of input"}
	}
	return &SyntaxError{Pos: t.pos, Msg: `syntax error at or near "` + g.src[t.pos:t.end] + `"`}
}

// errorAt reports another error at token t, such as "zero-length delimited
// identifier".
func (g *gram) errorAt(t token, msg string) *SyntaxError {
	return &SyntaxError{Pos: t.pos, Msg: msg}
}

// Names. The categories follow gram.y: an identifier, a quoted identifier
// and an unreserved keyword are allowed everywhere; the keyword categories
// add to that where the grammar allows them.

// isColID reports whether t can be a ColId: an identifier, an unreserved
// keyword or a col_name_keyword.
func isColID(t token) bool {
	return t.kind == tIdent || t.kind == tQIdent || (t.kind == tKeyword && t.kw == kwColName)
}

// isTypeFuncName reports whether t can be a type_function_name: an
// identifier, an unreserved keyword or a type_func_name_keyword.
func isTypeFuncName(t token) bool {
	return t.kind == tIdent || t.kind == tQIdent || (t.kind == tKeyword && t.kw == kwTypeFunc)
}

// isColLabel reports whether t can be a ColLabel: any identifier or keyword.
func isColLabel(t token) bool {
	return t.kind == tIdent || t.kind == tQIdent || t.kind == tKeyword
}

// isNonReservedWord: any identifier or keyword but a reserved one.
func isNonReservedWord(t token) bool {
	return isColLabel(t) && (t.kind != tKeyword || t.kw != kwReserved)
}

// isLookahead reports whether the word at the current token is one that
// PostgreSQL's lexer turns into a lookahead token by the word after it:
// NULLS_LA before FIRST or LAST, WITHOUT_LA before TIME and FORMAT_LA
// before JSON (WITH_LA and NOT_LA come from reserved words). Those tokens
// are no names, so a name cannot start with them.
func (g *gram) isLookahead() bool {
	t, n := g.peek(), g.peekAt(1)
	switch {
	case isWord(t, "nulls"):
		return isWord(n, "first") || isWord(n, "last")
	case isWord(t, "without"):
		return isWord(n, "time")
	case isWord(t, "format"):
		return isWord(n, "json")
	}
	return false
}

// colID consumes a ColId.
func (g *gram) colID() (string, error) {
	if !isColID(g.peek()) || g.isLookahead() {
		return "", g.syntaxError()
	}
	return g.next().str, nil
}

// colLabel consumes a ColLabel.
func (g *gram) colLabel() (string, error) {
	if !isColLabel(g.peek()) || g.isLookahead() {
		return "", g.syntaxError()
	}
	return g.next().str, nil
}

// attrs consumes ("." ColLabel)* after a first name, as in any_name and
// qualified_name.
func (g *gram) attrs(first string) ([]string, error) {
	names := []string{first}
	for g.isSelf(".") {
		g.next()
		s, err := g.colLabel()
		if err != nil {
			return nil, err
		}
		names = append(names, s)
	}
	return names, nil
}

// anyName consumes any_name: ColId attrs.
func (g *gram) anyName() ([]string, error) {
	first, err := g.colID()
	if err != nil {
		return nil, err
	}
	return g.attrs(first)
}

// qualifiedName consumes qualified_name and returns it as a RangeVar, as
// makeRangeVarFromQualifiedName does: one to three parts.
func (g *gram) qualifiedName() (*pg_query.RangeVar, error) {
	start := g.peek()
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	rv := &pg_query.RangeVar{Inh: true, Relpersistence: "p", Location: int32(start.pos)} //nolint:gosec // bounded by MaxInputBytes
	switch len(names) {
	case 1:
		rv.Relname = names[0]
	case 2:
		rv.Schemaname, rv.Relname = names[0], names[1]
	case 3:
		rv.Catalogname, rv.Schemaname, rv.Relname = names[0], names[1], names[2]
	default:
		return nil, g.errorAt(start, "improper qualified name (too many dotted names): "+strings.Join(names, "."))
	}
	return rv, nil
}

// strNodes turns names into the String nodes of a name list.
func strNodes(names []string) []*pg_query.Node {
	out := make([]*pg_query.Node, len(names))
	for i, s := range names {
		out[i] = pg_query.MakeStrNode(s)
	}
	return out
}

// loc returns the location of token t for a parse tree.
func loc(t token) int32 { return int32(t.pos) } //nolint:gosec // bounded by MaxInputBytes
