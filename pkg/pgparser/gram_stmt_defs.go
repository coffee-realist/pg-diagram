package pgparser

import (
	"strings"

	pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The small rules that several statements share: option lists, numbers,
// role names, column lists.

// defElem is makeDefElem: an option name with an optional argument.
func defElem(name string, arg *pg_query.Node, at int32) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_DefElem{DefElem: &pg_query.DefElem{
		Defname: name, Arg: arg, Defaction: pg_query.DefElemAction_DEFELEM_UNSPEC,
		Location: at, ArgLocation: -1,
	}}}
}

func boolNode(v bool) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_Boolean{Boolean: &pg_query.Boolean{Boolval: v}}}
}

func floatNode(v string) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_Float{Float: &pg_query.Float{Fval: v}}}
}

func listNode(items []*pg_query.Node) *pg_query.Node { return pg_query.MakeListNode(items) }

func rangeVarNode(rv *pg_query.RangeVar) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_RangeVar{RangeVar: rv}}
}

func typeNameNode(tn *pg_query.TypeName) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_TypeName{TypeName: tn}}
}

// isNumberAhead reports whether NumericOnly starts here: a number with an
// optional sign.
func (g *gram) isNumberAhead() bool {
	t := g.peek()
	if t.kind == tSelf && (t.str == "+" || t.str == "-") {
		t = g.peekAt(1)
	}
	return t.kind == tInt || t.kind == tFloat
}

// numericOnly parses NumericOnly into an Integer or a Float value.
func (g *gram) numericOnly() (*pg_query.Node, error) {
	neg := false
	if g.isSelf("+") || g.isSelf("-") {
		neg = g.next().str == "-"
	}
	t := g.peek()
	switch t.kind {
	case tInt:
		g.next()
		if neg {
			return pg_query.MakeIntNode(-t.ival), nil
		}
		return pg_query.MakeIntNode(t.ival), nil
	case tFloat:
		g.next()
		if neg {
			return floatNode(negateFloat(t.str)), nil
		}
		return floatNode(t.str), nil
	}
	return nil, g.syntaxError()
}

// negateFloat is doNegateFloat on the text of a number.
func negateFloat(s string) string {
	if s != "" && s[0] == '-' {
		return s[1:]
	}
	return "-" + s
}

// numericConst is makeAConst on a NumericOnly value: an A_Const at at.
func numericConst(v *pg_query.Node, at int32) *pg_query.Node {
	if f := v.GetFloat(); f != nil {
		return &pg_query.Node{Node: &pg_query.Node_AConst{AConst: &pg_query.A_Const{
			Val: &pg_query.A_Const_Fval{Fval: f}, Location: at,
		}}}
	}
	return pg_query.MakeAConstIntNode(int64(v.GetInteger().GetIval()), at)
}

// signedIconst parses SignedIconst.
func (g *gram) signedIconst() (int64, error) {
	neg := false
	if g.isSelf("+") || g.isSelf("-") {
		neg = g.next().str == "-"
	}
	t := g.peek()
	if t.kind != tInt {
		return 0, g.syntaxError()
	}
	g.next()
	if neg {
		return -t.ival, nil
	}
	return t.ival, nil
}

// isMathOp reports whether t is one of the operators with tokens of their
// own that all_Op accepts.
func isMathOp(t token) bool {
	if t.kind != tSelf {
		return false
	}
	switch t.str {
	case "+", "-", "*", "/", "%", "^", "<", ">", "=", "<=", ">=", "<>":
		return true
	}
	return false
}

// anyOperator parses any_operator: [ColId '.' ...] all_Op.
func (g *gram) anyOperator() ([]*pg_query.Node, error) {
	var names []*pg_query.Node
	for isColID(g.peek()) {
		names = append(names, pg_query.MakeStrNode(g.next().str))
		if err := g.expectSelf("."); err != nil {
			return nil, err
		}
	}
	t := g.peek()
	if t.kind != tOp && !isMathOp(t) {
		return nil, g.syntaxError()
	}
	g.next()
	return append(names, pg_query.MakeStrNode(t.str)), nil
}

// defArg parses def_arg: a type name, a reserved word, an operator, a
// number, a string or NONE.
func (g *gram) defArg() (*pg_query.Node, error) {
	t := g.peek()
	switch {
	case t.kind == tString:
		g.next()
		return pg_query.MakeStrNode(t.str), nil
	case g.isNumberAhead():
		return g.numericOnly()
	case t.kind == tKeyword && t.kw == kwReserved:
		g.next()
		return pg_query.MakeStrNode(t.str), nil
	case g.is("none"):
		g.next()
		return pg_query.MakeStrNode("none"), nil
	case t.kind == tOp || isMathOp(t):
		g.next()
		return listNode([]*pg_query.Node{pg_query.MakeStrNode(t.str)}), nil
	case g.is("operator") && g.isSelfNext("("):
		g.i += 2
		op, err := g.anyOperator()
		if err != nil {
			return nil, err
		}
		return listNode(op), g.expectSelf(")")
	}
	tn, err := g.typeName()
	if err != nil {
		return nil, err
	}
	return typeNameNode(tn), nil
}

// reloptions parses reloptions: '(' [ns '.'] name ['=' def_arg], ... ')'.
// definition, the same without namespaces, shares it.
func (g *gram) reloptions() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var opts []*pg_query.Node
	for {
		start := g.peek()
		name, err := g.colLabel()
		if err != nil {
			return nil, err
		}
		ns := ""
		if g.acceptSelf(".") {
			ns = name
			if name, err = g.colLabel(); err != nil {
				return nil, err
			}
		}
		var arg *pg_query.Node
		if g.acceptSelf("=") {
			if arg, err = g.defArg(); err != nil {
				return nil, err
			}
		}
		d := defElem(name, arg, loc(start))
		d.GetDefElem().Defnamespace = ns
		opts = append(opts, d)
		if !g.acceptSelf(",") {
			break
		}
	}
	return opts, g.expectSelf(")")
}

// optWithDefinition parses opt_definition: [WITH definition].
func (g *gram) optWithDefinition() ([]*pg_query.Node, error) {
	if !g.accept("with") {
		return nil, nil
	}
	return g.reloptions()
}

// genericOptions parses create_generic_options: [OPTIONS '(' name Sconst,
// ... ')'].
func (g *gram) genericOptions() ([]*pg_query.Node, error) {
	if !g.accept("options") {
		return nil, nil
	}
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var opts []*pg_query.Node
	for {
		o, err := g.genericOption()
		if err != nil {
			return nil, err
		}
		opts = append(opts, o)
		if !g.acceptSelf(",") {
			break
		}
	}
	return opts, g.expectSelf(")")
}

// genericOption parses generic_option_elem: ColLabel Sconst.
func (g *gram) genericOption() (*pg_query.Node, error) {
	start := g.peek()
	name, err := g.colLabel()
	if err != nil {
		return nil, err
	}
	v := g.peek()
	if v.kind != tString {
		return nil, g.syntaxError()
	}
	g.next()
	d := defElem(name, pg_query.MakeStrNode(v.str), loc(start))
	d.GetDefElem().ArgLocation = loc(v)
	return d, nil
}

// alterGenericOptions parses alter_generic_options: OPTIONS '(' [ADD | SET
// | DROP] option, ... ')'.
func (g *gram) alterGenericOptions() ([]*pg_query.Node, error) {
	if err := g.expect("options"); err != nil {
		return nil, err
	}
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var opts []*pg_query.Node
	for {
		action := pg_query.DefElemAction_DEFELEM_UNSPEC
		// ADD, SET and DROP are also option names: they are actions only
		// before another name.
		if isColLabel(g.peekAt(1)) {
			switch {
			case g.accept("add"):
				action = pg_query.DefElemAction_DEFELEM_ADD
			case g.accept("set"):
				action = pg_query.DefElemAction_DEFELEM_SET
			case g.accept("drop"):
				start := g.peek()
				name, err := g.colLabel()
				if err != nil {
					return nil, err
				}
				d := defElem(name, nil, loc(start))
				d.GetDefElem().Defaction = pg_query.DefElemAction_DEFELEM_DROP
				opts = append(opts, d)
				if !g.acceptSelf(",") {
					return opts, g.expectSelf(")")
				}
				continue
			}
		}
		o, err := g.genericOption()
		if err != nil {
			return nil, err
		}
		o.GetDefElem().Defaction = action
		opts = append(opts, o)
		if !g.acceptSelf(",") {
			break
		}
	}
	return opts, g.expectSelf(")")
}

// roleSpec parses RoleSpec.
func (g *gram) roleSpec() (*pg_query.RoleSpec, error) {
	t := g.peek()
	rs := &pg_query.RoleSpec{Location: loc(t)}
	switch {
	case g.is("current_role"):
		rs.Roletype = pg_query.RoleSpecType_ROLESPEC_CURRENT_ROLE
	case g.is("current_user"):
		rs.Roletype = pg_query.RoleSpecType_ROLESPEC_CURRENT_USER
	case g.is("session_user"):
		rs.Roletype = pg_query.RoleSpecType_ROLESPEC_SESSION_USER
	case !isNonReservedWord(t):
		return nil, g.syntaxError()
	case t.kind != tQIdent && t.str == "public":
		rs.Roletype = pg_query.RoleSpecType_ROLESPEC_PUBLIC
	case t.kind != tQIdent && t.str == "none":
		return nil, g.errorAt(t, `role name "none" is reserved`)
	default:
		rs.Roletype, rs.Rolename = pg_query.RoleSpecType_ROLESPEC_CSTRING, t.str
	}
	g.next()
	return rs, nil
}

// columnList parses '(' ColId, ... ')' into String nodes.
func (g *gram) columnList() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var cols []*pg_query.Node
	for {
		c, err := g.colID()
		if err != nil {
			return nil, err
		}
		cols = append(cols, pg_query.MakeStrNode(c))
		if !g.acceptSelf(",") {
			break
		}
	}
	return cols, g.expectSelf(")")
}

// optColumnList parses opt_column_list: [columnList].
func (g *gram) optColumnList() ([]*pg_query.Node, error) {
	if !g.isSelf("(") {
		return nil, nil
	}
	return g.columnList()
}

// qualifiedNameList parses qualified_name, ... into RangeVar nodes.
func (g *gram) qualifiedNameList() ([]*pg_query.Node, error) {
	var out []*pg_query.Node
	for {
		rv, err := g.qualifiedName()
		if err != nil {
			return nil, err
		}
		out = append(out, rangeVarNode(rv))
		if !g.acceptSelf(",") {
			return out, nil
		}
	}
}

// optDropBehavior parses opt_drop_behavior: [CASCADE | RESTRICT].
func (g *gram) optDropBehavior() pg_query.DropBehavior {
	if g.accept("cascade") {
		return pg_query.DropBehavior_DROP_CASCADE
	}
	g.accept("restrict")
	return pg_query.DropBehavior_DROP_RESTRICT
}

// optTableSpace parses [TABLESPACE name].
func (g *gram) optTableSpace() (string, error) {
	if !g.accept("tablespace") {
		return "", nil
	}
	return g.colID()
}

// seqOptList parses OptParenthesizedSeqOptList: the sequence options of an
// identity column, in parentheses, if any.
func (g *gram) seqOptList() ([]*pg_query.Node, error) {
	if !g.acceptSelf("(") {
		return nil, nil
	}
	var opts []*pg_query.Node
	for {
		o, err := g.seqOptElem()
		if err != nil {
			return nil, err
		}
		opts = append(opts, o)
		if g.acceptSelf(")") {
			return opts, nil
		}
	}
}

// seqOptPhrases start the alternatives of SeqOptElem.
var seqOptPhrases = words("as", "cache", "cycle", "no cycle", "no maxvalue", "no minvalue", "increment",
	"maxvalue", "minvalue", "owned by", "sequence name", "start", "restart")

// seqOptElem parses SeqOptElem.
func (g *gram) seqOptElem() (*pg_query.Node, error) {
	if _, err := g.phrase(seqOptPhrases...); err != nil {
		return nil, err
	}
	start := g.peek()
	at := loc(start)
	numeric := func(name string) (*pg_query.Node, error) {
		v, err := g.numericOnly()
		if err != nil {
			return nil, err
		}
		return defElem(name, v, at), nil
	}
	nameList := func(name string) (*pg_query.Node, error) {
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		return defElem(name, listNode(strNodes(names)), at), nil
	}
	switch {
	case g.accept("as"):
		tn, err := g.simpleTypeName()
		if err != nil {
			return nil, err
		}
		return defElem("as", typeNameNode(tn), at), nil
	case g.accept("cache"):
		return numeric("cache")
	case g.accept("cycle"):
		return defElem("cycle", boolNode(true), at), nil
	case g.acceptSeq("no", "cycle"):
		return defElem("cycle", boolNode(false), at), nil
	case g.acceptSeq("no", "maxvalue"):
		return defElem("maxvalue", nil, at), nil
	case g.acceptSeq("no", "minvalue"):
		return defElem("minvalue", nil, at), nil
	case g.accept("increment"):
		g.accept("by")
		return numeric("increment")
	case g.accept("maxvalue"):
		return numeric("maxvalue")
	case g.accept("minvalue"):
		return numeric("minvalue")
	case g.acceptSeq("owned", "by"):
		return nameList("owned_by")
	case g.acceptSeq("sequence", "name"):
		return nameList("sequence_name")
	case g.accept("start"):
		g.accept("with")
		return numeric("start")
	case g.accept("restart"):
		g.accept("with")
		if !g.isNumberAhead() {
			return defElem("restart", nil, at), nil
		}
		return numeric("restart")
	}
	return nil, g.syntaxError()
}

// isSelfNext reports whether the token after the current one is the
// punctuation s.
func (g *gram) isSelfNext(s string) bool {
	t := g.peekAt(1)
	return t.kind == tSelf && t.str == s
}

// tokIs reports whether t is the word or the punctuation w.
func tokIs(t token, w string) bool {
	return isWord(t, w) || (t.kind == tSelf && t.str == w)
}

// phrase checks the alternatives of a rule that start with fixed words:
// it looks ahead for the longest of phrases that comes next, without
// consuming anything, and returns its index, or -1 when none starts here.
// When phrases start here but none comes complete, it fails at the first
// token that continues none of them, where PostgreSQL's parser fails too.
func (g *gram) phrase(phrases ...[]string) (int, error) {
	best, bestLen, deepest := -1, 0, 0
	for i, p := range phrases {
		k := 0
		for k < len(p) && tokIs(g.peekAt(k), p[k]) {
			k++
		}
		if k == len(p) && k > bestLen {
			best, bestLen = i, k
		}
		deepest = max(deepest, k)
	}
	if best >= 0 || deepest == 0 {
		return best, nil
	}
	return -1, g.syntaxErrorAt(g.peekAt(deepest))
}

// words splits phrases written as strings: "set not null" is the phrase
// set, not, null.
func words(phrases ...string) [][]string {
	out := make([][]string, len(phrases))
	for i, p := range phrases {
		out[i] = strings.Fields(p)
	}
	return out
}

// optPhrase consumes the phrase p if it comes next, failing where
// PostgreSQL does when it comes only in part.
func (g *gram) optPhrase(p string) (bool, error) {
	ws := strings.Fields(p)
	if i, err := g.phrase(ws); i < 0 || err != nil {
		return false, err
	}
	g.i += len(ws)
	return true, nil
}

// ifNotExists consumes IF NOT EXISTS. IF is an unreserved word that can
// name a relation, so it starts the clause only before NOT.
func (g *gram) ifNotExists() (bool, error) {
	if !g.is("if") || !g.isAt(1, "not") {
		return false, nil
	}
	g.i += 2
	return true, g.expect("exists")
}

// ifExistsAfter consumes IF EXISTS where IF cannot be a name.
func (g *gram) ifExistsAfter() (bool, error) {
	if !g.accept("if") {
		return false, nil
	}
	return true, g.expect("exists")
}

// ifExists consumes IF EXISTS, with IF as in ifNotExists.
func (g *gram) ifExists() bool {
	return g.is("if") && g.isAt(1, "exists") && g.acceptSeq("if", "exists")
}
