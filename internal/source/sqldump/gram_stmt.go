package sqldump

import (
	"strings"

	pg_query "pgdiagram/internal/pgast"
)

// statement parses one statement. It builds the trees of the statements
// the interpreter reads (stmt.go) as libpg_query builds them, with
// PostgreSQL's syntax errors; any other statement is skipped and ignored
// (nil, nil): functions, sequences, grants, owners and the like do not
// shape the diagram.
func (g *gram) statement() (*pg_query.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	switch {
	case g.is("create"):
		return g.createStmt()
	case g.is("alter"):
		return g.alterStmt()
	case g.is("drop"):
		return g.dropStmt()
	case g.is("comment"):
		return g.commentStmt()
	case g.is("set"):
		return g.setStmt()
	case g.is("reset"):
		return g.resetStmt()
	case g.is("select"), g.is("values"), g.is("with"), g.is("table"), g.isSelf("("):
		return g.selectStmt()
	}
	if t := g.peek(); t.kind == tQIdent || !statementWords[t.str] {
		return nil, g.syntaxError()
	}
	return g.skipStatement()
}

// statementWords are the words a statement of PostgreSQL's grammar can
// start with; text that starts otherwise is a syntax error there too.
var statementWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`abort alter analyse analyze begin call
		checkpoint close cluster comment commit copy create deallocate declare
		delete discard do drop end execute explain fetch grant import insert
		listen load lock merge move notify prepare reassign refresh reindex
		release reset revoke rollback savepoint security select set show start
		table truncate unlisten update vacuum values with`) {
		m[w] = true
	}
	return m
}()

// skipStatement consumes an ignored statement up to its semicolon. Rule
// actions in parentheses may hold semicolons, and so may function bodies
// written as BEGIN ATOMIC ... END, so a CREATE FUNCTION or PROCEDURE runs
// to the end of the text (the splitter has cut it).
func (g *gram) skipStatement() (*pg_query.Node, error) {
	k := 1
	if g.isAt(k, "or") && g.isAt(k+1, "replace") {
		k += 2
	}
	toEnd := g.is("create") && (g.isAt(k, "function") || g.isAt(k, "procedure"))
	atomic := false
	var last token
	for depth := 0; !g.atEOF(); g.next() {
		switch {
		case g.isSelf("("):
			depth++
		case g.isSelf(")"):
			depth--
		case g.isSelf(";") && depth <= 0 && !toEnd:
			return nil, nil
		case g.is("begin") && g.isAt(1, "atomic"):
			atomic = true
		}
		if !g.isSelf(";") {
			last = g.peek()
		}
	}
	// A BEGIN ATOMIC body that the splitter cut at an inner semicolon
	// lacks its END.
	if toEnd && atomic && !isWord(last, "end") {
		return nil, g.syntaxError()
	}
	return nil, nil
}

// createStmt parses the CREATE statements the interpreter reads and skips
// the others.
func (g *gram) createStmt() (*pg_query.Node, error) {
	start := g.i
	g.next() // CREATE
	if t := g.peek(); t.kind == tQIdent || !createWords[t.str] {
		return nil, g.syntaxError()
	}
	if g.accept("or") {
		if err := g.expect("replace"); err != nil {
			return nil, err
		}
		persistence, err := g.optTemp()
		if err != nil {
			return nil, err
		}
		if g.is("view") || g.is("recursive") {
			return g.createView(true, persistence)
		}
		g.i = start
		return g.skipStatement()
	}
	persistence, err := g.optTemp()
	if err != nil {
		return nil, err
	}
	switch {
	case g.is("table"):
		return g.createTable(persistence)
	case g.is("view"), g.is("recursive"):
		return g.createView(false, persistence)
	case g.is("materialized") && persistence != "t":
		return g.createMatView(persistence)
	case persistence != "p" && !g.is("sequence"):
		return nil, g.syntaxError()
	case g.is("foreign") && !g.isAt(1, "table") && !g.isAt(1, "data"):
		g.next()
		return nil, g.syntaxError()
	case g.is("foreign") && g.isAt(1, "table"):
		return g.createForeignTable()
	case g.is("unique") && !g.isAt(1, "index"):
		g.next()
		return nil, g.syntaxError()
	case g.is("index"), g.is("unique"):
		return g.createIndex()
	case g.is("type"):
		return g.createType()
	}
	g.i = start
	return g.skipStatement()
}

// createWords are the words that can follow CREATE.
var createWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`access aggregate cast collation constraint conversion
		database default domain event extension foreign function global group index language
		local materialized operator or policy procedural procedure publication recursive role
		rule schema sequence server statistics subscription table tablespace temp temporary
		text transform trigger trusted type unique unlogged user view`) {
		m[w] = true
	}
	return m
}()

// optTemp parses OptTemp and returns the relpersistence it gives: "t" for
// a temporary relation, "u" for an unlogged one, "p" for neither.
func (g *gram) optTemp() (string, error) {
	switch {
	case g.accept("temporary"), g.accept("temp"):
		return "t", nil
	case g.is("local") || g.is("global"):
		if g.isAt(1, "temporary") || g.isAt(1, "temp") {
			g.i += 2
			return "t", nil
		}
		g.next()
		return "", g.syntaxError()
	case g.accept("unlogged"):
		return "u", nil
	}
	return "p", nil
}

// createType parses CREATE TYPE any_name AS ENUM ( [Sconst, ...] ), and
// checks the syntax of the other CREATE TYPE forms, which are ignored.
func (g *gram) createType() (*pg_query.Node, error) {
	g.next() // TYPE
	names, err := g.anyName()
	if err != nil {
		return nil, err
	}
	// The other forms do not shape the diagram, but are checked like
	// PostgreSQL checks them, so that a broken one is reported as by the
	// cgo build: a shell type without anything, AS (attributes),
	// AS RANGE (definition) and (definition).
	switch {
	case g.atEOF(), g.isSelf(";"):
		return nil, nil
	case g.is("as") && g.isSelfNext("("):
		g.next()
		return nil, g.typeAttributes()
	case g.is("as") && g.isAt(1, "range"):
		g.i += 2
		return nil, g.definition()
	case g.isSelf("("):
		return nil, g.definition()
	case !g.accept("as"):
		return nil, g.syntaxError()
	}
	if err := g.expect("enum"); err != nil {
		return nil, err
	}
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var vals []*pg_query.Node
	for !g.isSelf(")") {
		if len(vals) > 0 {
			if err := g.expectSelf(","); err != nil {
				return nil, err
			}
		}
		t := g.peek()
		if t.kind != tString {
			return nil, g.syntaxError()
		}
		g.next()
		vals = append(vals, pg_query.MakeStrNode(t.str))
	}
	g.next()
	return &pg_query.Node{Node: &pg_query.Node_CreateEnumStmt{CreateEnumStmt: &pg_query.CreateEnumStmt{
		TypeName: strNodes(names), Vals: vals,
	}}}, nil
}
