package pgparser

import (
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// commentObjects maps the words after COMMENT ON that name an object by
// any_name to its object type; the longest phrases come first.
var commentObjects = []struct {
	words []string
	typ   pgast.ObjectType
}{
	{[]string{"materialized", "view"}, pgast.ObjectMatView},
	{[]string{"foreign", "table"}, pgast.ObjectForeignTable},
	{[]string{"text", "search", "parser"}, pgast.ObjectTSParser},
	{[]string{"text", "search", "dictionary"}, pgast.ObjectTSDictionary},
	{[]string{"text", "search", "template"}, pgast.ObjectTSTemplate},
	{[]string{"text", "search", "configuration"}, pgast.ObjectTSConfiguration},
	{[]string{"table"}, pgast.ObjectTable},
	{[]string{"sequence"}, pgast.ObjectSequence},
	{[]string{"view"}, pgast.ObjectView},
	{[]string{"index"}, pgast.ObjectIndex},
	{[]string{"collation"}, pgast.ObjectCollation},
	{[]string{"conversion"}, pgast.ObjectConversion},
	{[]string{"statistics"}, pgast.ObjectStatisticExt},
	{[]string{"column"}, pgast.ObjectColumn},
}

// commentNamedObjects are the object types named by a single name
// (object_type_name).
var commentNamedObjects = []struct {
	words []string
	typ   pgast.ObjectType
}{
	{[]string{"access", "method"}, pgast.ObjectAccessMethod},
	{[]string{"event", "trigger"}, pgast.ObjectEventTrigger},
	{[]string{"foreign", "data", "wrapper"}, pgast.ObjectFDW},
	{[]string{"procedural", "language"}, pgast.ObjectLanguage},
	{[]string{"language"}, pgast.ObjectLanguage},
	{[]string{"extension"}, pgast.ObjectExtension},
	{[]string{"publication"}, pgast.ObjectPublication},
	{[]string{"schema"}, pgast.ObjectSchema},
	{[]string{"server"}, pgast.ObjectForeignServer},
	{[]string{"database"}, pgast.ObjectDatabase},
	{[]string{"role"}, pgast.ObjectRole},
	{[]string{"subscription"}, pgast.ObjectSubscription},
	{[]string{"tablespace"}, pgast.ObjectTablespace},
}

// commentWords are the words that can follow COMMENT ON.
var commentWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`access aggregate cast collation column constraint
		conversion database domain event extension foreign function index language large
		materialized operator policy procedural procedure publication role routine rule
		schema sequence server statistics subscription table tablespace text transform
		trigger type view`) {
		m[w] = true
	}
	return m
}()

// commentPhrases are the object kinds of COMMENT ON that take more than
// one word, with the single words that start no longer phrase.
var commentPhrases = words("materialized view", "foreign table", "foreign data wrapper",
	"text search parser", "text search dictionary", "text search template", "text search configuration",
	"access method", "event trigger", "procedural language", "large object", "operator class",
	"operator family", "operator", "transform for", "cast (")

// commentStmt parses COMMENT ON for the objects named by names, types and
// constraints; comments on functions, operators, casts and the like are
// skipped.
func (g *gram) commentStmt() (pgast.Node, error) {
	start := g.i
	g.next() // COMMENT
	if err := g.expect("on"); err != nil {
		return nil, err
	}
	if t := g.peek(); t.kind == tQIdent || !commentWords[t.str] {
		return nil, g.syntaxError()
	}
	if _, err := g.phrase(commentPhrases...); err != nil {
		return nil, err
	}
	cs := &pgast.CommentStmt{}
	var err error
	switch {
	case g.matchWords(&cs.Objtype, commentObjects):
		var names []string
		if names, err = g.anyName(); err == nil {
			cs.Object = listNode(strNodes(names))
		}
	case g.matchWords(&cs.Objtype, commentNamedObjects):
		var name string
		if name, err = g.colID(); err == nil {
			cs.Object = makeString(name)
		}
	case g.is("type") || g.is("domain"):
		cs.Objtype = pgast.ObjectDataType
		if g.next().str == "domain" {
			cs.Objtype = pgast.ObjectDomain
		}
		var tn *pgast.TypeName
		if tn, err = g.typeName(); err == nil {
			cs.Object = tn
		}
	case g.is("constraint"), g.is("policy"), g.is("rule"), g.is("trigger"):
		err = g.commentOnSubObject(cs)
	default:
		g.i = start
		return g.skipStatement()
	}
	if err != nil {
		return nil, err
	}
	if err := g.expect("is"); err != nil {
		return nil, err
	}
	switch t := g.peek(); {
	case t.kind == tString:
		cs.Comment = t.str
	case !g.is("null"):
		return nil, g.syntaxError()
	}
	g.next()
	return cs, nil
}

// commentOnSubObject parses CONSTRAINT, POLICY, RULE or TRIGGER name ON
// any_name, and CONSTRAINT name ON DOMAIN any_name.
func (g *gram) commentOnSubObject(cs *pgast.CommentStmt) error {
	kind := g.next().str
	name, err := g.colID()
	if err != nil {
		return err
	}
	if err := g.expect("on"); err != nil {
		return err
	}
	if kind == "constraint" && g.is("domain") && !g.isSelfNext(".") {
		g.next()
		names, err := g.anyName()
		if err != nil {
			return err
		}
		cs.Objtype = pgast.ObjectDomConstraint
		tn := &pgast.TypeName{Names: strNodes(names), Typemod: -1, Location: -1}
		cs.Object = listNode([]pgast.Node{tn, makeString(name)})
		return nil
	}
	names, err := g.anyName()
	if err != nil {
		return err
	}
	switch kind {
	case "constraint":
		cs.Objtype = pgast.ObjectTabConstraint
	case "policy":
		cs.Objtype = pgast.ObjectPolicy
	case "rule":
		cs.Objtype = pgast.ObjectRule
	default:
		cs.Objtype = pgast.ObjectTrigger
	}
	cs.Object = listNode(append(strNodes(names), makeString(name)))
	return nil
}

// matchWords consumes the first phrase of table that comes next and stores
// its object type.
func (g *gram) matchWords(typ *pgast.ObjectType, table []struct {
	words []string
	typ   pgast.ObjectType
},
) bool {
	for _, e := range table {
		if g.acceptSeq(e.words...) {
			*typ = e.typ
			return true
		}
	}
	return false
}

func variableSet(kind pgast.VariableSetKind, name string, args ...pgast.Node) *pgast.VariableSetStmt {
	return &pgast.VariableSetStmt{Kind: kind, Name: name, Args: args}
}

func stringConst(t token) pgast.Node { return makeStringConst(t.str, loc(t)) }

// setStmt parses SET [LOCAL | SESSION] set_rest. SET CONSTRAINTS is
// skipped.
func (g *gram) setStmt() (pgast.Node, error) {
	start := g.i
	g.next() // SET
	local := false
	switch {
	case g.is("session") && (g.isAt(1, "authorization") || g.isAt(1, "characteristics")):
	case g.isAt(1, "to") || g.isSelfNext("="):
		// LOCAL and SESSION before TO or = are the variable's name.
	case g.accept("local"):
		local = true
	case g.accept("session"):
	}
	if g.is("constraints") && !g.isAt(1, "to") && !g.isSelfNext("=") {
		g.i = start
		return g.skipStatement()
	}
	vs, err := g.setRest()
	if err != nil {
		return nil, err
	}
	vs.IsLocal = local
	return vs, nil
}

// setRest parses set_rest: the special forms of SET and generic_set.
func (g *gram) setRest() (*pgast.VariableSetStmt, error) {
	next := g.peekAt(1)
	assign := isWord(next, "to") || (next.kind == tSelf && next.str == "=")
	switch {
	case g.is("transaction") && isWord(next, "snapshot"):
		g.i += 2
		t := g.peek()
		if t.kind != tString {
			return nil, g.syntaxError()
		}
		g.next()
		return variableSet(pgast.VarSetMulti, "TRANSACTION SNAPSHOT", stringConst(t)), nil
	case g.is("transaction") && !assign:
		g.next()
		modes, err := g.transactionModes()
		return variableSet(pgast.VarSetMulti, "TRANSACTION", modes...), err
	case g.is("session") && isWord(next, "characteristics"):
		g.i += 2
		if err := g.expect("as", "transaction"); err != nil {
			return nil, err
		}
		modes, err := g.transactionModes()
		return variableSet(pgast.VarSetMulti, "SESSION CHARACTERISTICS", modes...), err
	case g.is("time") && isWord(next, "zone"):
		g.i += 2
		return g.zoneValue()
	case g.is("catalog") && next.kind == tString:
		return nil, g.errorAt(next, "current database cannot be changed")
	case g.is("schema") && next.kind == tString:
		g.i += 2
		return variableSet(pgast.VarSetValue, "search_path", stringConst(next)), nil
	case g.is("names") && !assign:
		g.next()
		if t := g.peek(); t.kind == tString {
			g.next()
			return variableSet(pgast.VarSetValue, "client_encoding", stringConst(t)), nil
		}
		g.accept("default")
		return variableSet(pgast.VarSetDefault, "client_encoding"), nil
	case g.is("role") && !assign:
		g.next()
		v, err := g.nonReservedWordOrSconst()
		return variableSet(pgast.VarSetValue, "role", v), err
	case g.is("session") && isWord(next, "authorization"):
		g.i += 2
		if g.accept("default") {
			return variableSet(pgast.VarSetDefault, "session_authorization"), nil
		}
		v, err := g.nonReservedWordOrSconst()
		return variableSet(pgast.VarSetValue, "session_authorization", v), err
	case g.is("xml") && isWord(next, "option"):
		g.i += 2
		t := g.peek()
		if !g.accept("document") && !g.accept("content") {
			return nil, g.syntaxError()
		}
		v := makeStringConst(strings.ToUpper(t.str), loc(t))
		return variableSet(pgast.VarSetValue, "xmloption", v), nil
	}
	return g.genericSet()
}

// genericSet parses generic_set and var_name FROM CURRENT.
func (g *gram) genericSet() (*pgast.VariableSetStmt, error) {
	name, err := g.varName()
	if err != nil {
		return nil, err
	}
	if g.accept("from") {
		return variableSet(pgast.VarSetCurrent, name), g.expect("current")
	}
	if !g.accept("to") && !g.acceptSelf("=") {
		return nil, g.syntaxError()
	}
	if g.accept("default") {
		return variableSet(pgast.VarSetDefault, name), nil
	}
	var args []pgast.Node
	for {
		v, err := g.varValue()
		if err != nil {
			return nil, err
		}
		args = append(args, v)
		if !g.acceptSelf(",") {
			return variableSet(pgast.VarSetValue, name, args...), nil
		}
	}
}

// varName parses var_name: ColId ('.' ColId)*, joined with dots.
func (g *gram) varName() (string, error) {
	name, err := g.colID()
	if err != nil {
		return "", err
	}
	for g.acceptSelf(".") {
		part, err := g.colID()
		if err != nil {
			return "", err
		}
		name += "." + part
	}
	return name, nil
}

// varValue parses var_value: TRUE, FALSE, ON, a non-reserved word, a
// string or a number, as a constant.
func (g *gram) varValue() (pgast.Node, error) {
	t := g.peek()
	switch {
	case g.isNumberAhead() || g.isSelf("+") || g.isSelf("-"):
		v, err := g.numericOnly()
		if err != nil {
			return nil, err
		}
		return numericConst(v, loc(t)), nil
	case g.is("true"), g.is("false"), g.is("on"):
		g.next()
		return stringConst(t), nil
	}
	return g.nonReservedWordOrSconst()
}

// nonReservedWordOrSconst parses NonReservedWord_or_Sconst as a string
// constant.
func (g *gram) nonReservedWordOrSconst() (pgast.Node, error) {
	t := g.peek()
	if t.kind != tString && !isNonReservedWord(t) {
		return nil, g.syntaxError()
	}
	g.next()
	return stringConst(t), nil
}

// zoneValue parses zone_value after SET TIME ZONE: a string, an
// identifier, a number, DEFAULT or LOCAL.
func (g *gram) zoneValue() (*pgast.VariableSetStmt, error) {
	t := g.peek()
	switch {
	case g.accept("default"), g.accept("local"):
		return variableSet(pgast.VarSetDefault, "timezone"), nil
	case t.kind == tString || t.kind == tQIdent || (t.kind == tIdent && !unreservedKeywords[t.str]):
		g.next()
		return variableSet(pgast.VarSetValue, "timezone", stringConst(t)), nil
	case g.isNumberAhead():
		v, err := g.numericOnly()
		if err != nil {
			return nil, err
		}
		return variableSet(pgast.VarSetValue, "timezone", numericConst(v, loc(t))), nil
	}
	return nil, g.syntaxError()
}

// transactionModes parses transaction_mode_list: modes separated by commas
// or spaces.
func (g *gram) transactionModes() ([]pgast.Node, error) {
	var modes []pgast.Node
	for {
		if _, err := g.phrase(words("isolation level", "read only", "read write", "deferrable", "not deferrable")...); err != nil {
			return nil, err
		}
		start := g.peek()
		at := loc(start)
		switch {
		case g.acceptSeq("isolation", "level"):
			lvl := g.peek()
			if _, err := g.phrase(words("read uncommitted", "read committed", "repeatable read", "serializable")...); err != nil {
				return nil, err
			}
			var name string
			switch {
			case g.acceptSeq("read", "uncommitted"):
				name = "read uncommitted"
			case g.acceptSeq("read", "committed"):
				name = "read committed"
			case g.acceptSeq("repeatable", "read"):
				name = "repeatable read"
			case g.accept("serializable"):
				name = "serializable"
			default:
				return nil, g.syntaxError()
			}
			modes = append(modes, defElem("transaction_isolation", makeStringConst(name, loc(lvl)), at))
		case g.acceptSeq("read", "only"):
			modes = append(modes, defElem("transaction_read_only", makeIntConst(1, at), at))
		case g.acceptSeq("read", "write"):
			modes = append(modes, defElem("transaction_read_only", makeIntConst(0, at), at))
		case g.accept("deferrable"):
			modes = append(modes, defElem("transaction_deferrable", makeIntConst(1, at), at))
		case g.acceptSeq("not", "deferrable"):
			modes = append(modes, defElem("transaction_deferrable", makeIntConst(0, at), at))
		default:
			return nil, g.syntaxError()
		}
		g.acceptSelf(",")
		if g.atEOF() || g.isSelf(";") {
			return modes, nil
		}
	}
}

// resetStmt parses RESET: a variable, ALL, TIME ZONE, TRANSACTION ISOLATION
// LEVEL or SESSION AUTHORIZATION.
func (g *gram) resetStmt() (pgast.Node, error) {
	g.next() // RESET
	var vs *pgast.VariableSetStmt
	switch {
	case g.accept("all"):
		vs = variableSet(pgast.VarResetAll, "")
	case g.acceptSeq("time", "zone"):
		vs = variableSet(pgast.VarReset, "timezone")
	case g.acceptSeq("transaction", "isolation", "level"):
		vs = variableSet(pgast.VarReset, "transaction_isolation")
	case g.acceptSeq("session", "authorization"):
		vs = variableSet(pgast.VarReset, "session_authorization")
	default:
		name, err := g.varName()
		if err != nil {
			return nil, err
		}
		vs = variableSet(pgast.VarReset, name)
	}
	return vs, nil
}
