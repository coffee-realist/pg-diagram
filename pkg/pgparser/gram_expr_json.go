package pgparser

import (
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The SQL/JSON functions of PostgreSQL 16 and 17 (func_expr_common_subexpr
// and json_aggregate_func in gram.y) and JSON_TABLE in FROM. The enum
// fields are set to the values that a zeroed C node has, as libpg_query
// prints them.

// jsonFunc parses the SQL/JSON function at the current keyword, which a
// "(" follows. ok is false for a keyword that is not one of them.
func (g *gram) jsonFunc() (n *pgast.Node, ok bool, err error) {
	t := g.peek()
	switch t.str {
	case "json":
		n, err = g.jsonParse()
	case "json_scalar":
		g.i += 2
		var e *pgast.Node
		if e, err = g.aExpr(); err == nil {
			err = g.expectSelf(")")
		}
		n = &pgast.Node{Node: &pgast.Node_JsonScalarExpr{JsonScalarExpr: &pgast.JsonScalarExpr{Expr: e, Location: loc(t)}}}
	case "json_serialize":
		g.i += 2
		s := &pgast.JsonSerializeExpr{Location: loc(t)}
		if s.Expr, err = g.jsonValueExpr(); err == nil {
			if s.Output, err = g.jsonReturningOpt(); err == nil {
				err = g.expectSelf(")")
			}
		}
		n = &pgast.Node{Node: &pgast.Node_JsonSerializeExpr{JsonSerializeExpr: s}}
	case "json_object":
		n, err = g.jsonObject()
	case "json_array":
		n, err = g.jsonArray()
	case "json_objectagg", "json_arrayagg":
		n, err = g.jsonAgg()
	case "json_exists", "json_value", "json_query":
		n, err = g.jsonQueryFunc()
	case "merge_action":
		g.i += 2
		// msftype is TEXTOID.
		n = &pgast.Node{Node: &pgast.Node_MergeSupportFunc{MergeSupportFunc: &pgast.MergeSupportFunc{Msftype: 25, Location: loc(t)}}}
		err = g.expectSelf(")")
	default:
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	return n, true, nil
}

// jsonFormatDefault is makeJsonFormat(JS_FORMAT_DEFAULT, JS_ENC_DEFAULT, -1).
func jsonFormatDefault() *pgast.JsonFormat {
	return &pgast.JsonFormat{FormatType: pgast.JsonFormatType_JS_FORMAT_DEFAULT, Encoding: pgast.JsonEncoding_JS_ENC_DEFAULT, Location: -1}
}

// isFormatJSON reports whether FORMAT_LA starts here: FORMAT before JSON.
func (g *gram) isFormatJSON() bool { return g.is("format") && g.isAt(1, "json") }

// jsonFormatOpt parses json_format_clause_opt: [FORMAT JSON [ENCODING
// name]].
func (g *gram) jsonFormatOpt() (*pgast.JsonFormat, error) {
	if !g.isFormatJSON() {
		return jsonFormatDefault(), nil
	}
	t := g.next()
	g.next() // JSON
	f := &pgast.JsonFormat{FormatType: pgast.JsonFormatType_JS_FORMAT_JSON, Encoding: pgast.JsonEncoding_JS_ENC_DEFAULT, Location: loc(t)}
	if g.accept("encoding") {
		name, err := g.colID()
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(name) {
		case "utf8":
			f.Encoding = pgast.JsonEncoding_JS_ENC_UTF8
		case "utf16":
			f.Encoding = pgast.JsonEncoding_JS_ENC_UTF16
		case "utf32":
			f.Encoding = pgast.JsonEncoding_JS_ENC_UTF32
		default:
			return nil, g.errorAt(t, "unrecognized JSON encoding: "+name)
		}
	}
	return f, nil
}

// jsonValueExpr parses json_value_expr: a_expr json_format_clause_opt.
func (g *gram) jsonValueExpr() (*pgast.JsonValueExpr, error) {
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	f, err := g.jsonFormatOpt()
	if err != nil {
		return nil, err
	}
	return &pgast.JsonValueExpr{RawExpr: e, Format: f}, nil
}

func jsonValueNode(v *pgast.JsonValueExpr) *pgast.Node {
	return &pgast.Node{Node: &pgast.Node_JsonValueExpr{JsonValueExpr: v}}
}

// jsonReturningOpt parses json_returning_clause_opt: [RETURNING Typename
// json_format_clause_opt].
func (g *gram) jsonReturningOpt() (*pgast.JsonOutput, error) {
	if !g.accept("returning") {
		return nil, nil
	}
	tn, err := g.typeName()
	if err != nil {
		return nil, err
	}
	f, err := g.jsonFormatOpt()
	if err != nil {
		return nil, err
	}
	return &pgast.JsonOutput{TypeName: tn, Returning: &pgast.JsonReturning{Format: f}}, nil
}

// jsonUniqueOpt parses json_key_uniqueness_constraint_opt: [WITH | WITHOUT
// UNIQUE [KEYS]].
func (g *gram) jsonUniqueOpt() (bool, error) {
	with := g.is("with")
	if !with && !g.is("without") {
		return false, nil
	}
	g.next()
	if err := g.expect("unique"); err != nil {
		return false, err
	}
	g.accept("keys")
	return with, nil
}

// jsonNullOpt parses the NULL ON NULL or ABSENT ON NULL of the
// constructors and returns absent_on_null, which is def without the clause.
func (g *gram) jsonNullOpt(def bool) (bool, error) {
	absent := g.is("absent")
	if !absent && !g.is("null") {
		return def, nil
	}
	g.next()
	return absent, g.expect("on", "null")
}

// jsonParse parses JSON '(' json_value_expr json_key_uniqueness_constraint_opt ')'.
func (g *gram) jsonParse() (*pgast.Node, error) {
	t := g.next()
	g.next() // (
	v, err := g.jsonValueExpr()
	if err != nil {
		return nil, err
	}
	unique, err := g.jsonUniqueOpt()
	if err != nil {
		return nil, err
	}
	return &pgast.Node{Node: &pgast.Node_JsonParseExpr{JsonParseExpr: &pgast.JsonParseExpr{
		Expr: v, UniqueKeys: unique, Location: loc(t),
	}}}, g.expectSelf(")")
}

// jsonKeyValue parses json_name_and_value: c_expr VALUE json_value_expr or
// a_expr ':' json_value_expr. first, if not nil, is the key already read.
func (g *gram) jsonKeyValue(first *pgast.Node) (*pgast.Node, error) {
	key := first
	if key == nil {
		var err error
		if key, err = g.jsonKey(); err != nil {
			return nil, err
		}
	}
	if !g.accept("value") {
		if err := g.expectSelf(":"); err != nil {
			return nil, err
		}
	}
	v, err := g.jsonValueExpr()
	if err != nil {
		return nil, err
	}
	return &pgast.Node{Node: &pgast.Node_JsonKeyValue{JsonKeyValue: &pgast.JsonKeyValue{Key: key, Value: v}}}, nil
}

// jsonKey parses the key of json_name_and_value: a c_expr that VALUE
// follows, or else an a_expr that ':' follows.
func (g *gram) jsonKey() (*pgast.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	start := g.peek()
	if start.kind == tSelf && start.str != "(" || g.isQualOp() || g.is("not") || g.is("default") {
		// A prefix operator: no c_expr, so the key is an a_expr.
		return g.aExpr()
	}
	key, err := g.cExpr()
	if err != nil || g.is("value") {
		return key, err
	}
	return g.exprRest(key, start, precOr, false)
}

// jsonObject parses JSON_OBJECT: the legacy json_object(func_arg_list),
// the key/value form with its clauses, or only a RETURNING clause.
func (g *gram) jsonObject() (*pgast.Node, error) {
	t := g.next()
	g.next() // (
	c := &pgast.JsonObjectConstructor{Location: loc(t)}
	node := &pgast.Node{Node: &pgast.Node_JsonObjectConstructor{JsonObjectConstructor: c}}
	if g.isSelf(")") || g.is("returning") {
		var err error
		if c.Output, err = g.jsonReturningOpt(); err != nil {
			return nil, err
		}
		return node, g.expectSelf(")")
	}
	if n := g.peekAt(1); isTypeFuncName(g.peek()) && n.kind == tSelf && (n.str == ":=" || n.str == "=>") {
		return g.jsonObjectLegacy(t, nil)
	}
	key, err := g.jsonKey()
	if err != nil {
		return nil, err
	}
	if !g.is("value") && !g.isSelf(":") {
		return g.jsonObjectLegacy(t, key)
	}
	for {
		kv, err := g.jsonKeyValue(key)
		if err != nil {
			return nil, err
		}
		key = nil
		c.Exprs = append(c.Exprs, kv)
		if !g.acceptSelf(",") {
			break
		}
	}
	if c.AbsentOnNull, err = g.jsonNullOpt(false); err != nil {
		return nil, err
	}
	if c.Unique, err = g.jsonUniqueOpt(); err != nil {
		return nil, err
	}
	if c.Output, err = g.jsonReturningOpt(); err != nil {
		return nil, err
	}
	return node, g.expectSelf(")")
}

// jsonObjectLegacy parses the rest of json_object(func_arg_list), whose
// first argument, if not nil, has been read.
func (g *gram) jsonObjectLegacy(t token, first *pgast.Node) (*pgast.Node, error) {
	var args []*pgast.Node
	if first != nil {
		args = append(args, first)
		if !g.acceptSelf(",") {
			return sqlLegacyJSONObject(args, t), g.expectSelf(")")
		}
	}
	for {
		a, err := g.funcArgExpr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if !g.acceptSelf(",") {
			break
		}
	}
	return sqlLegacyJSONObject(args, t), g.expectSelf(")")
}

func sqlLegacyJSONObject(args []*pgast.Node, t token) *pgast.Node {
	return funcCallNode(makeFuncCall(systemFuncName("json_object"), args, pgast.CoercionForm_COERCE_EXPLICIT_CALL, loc(t)))
}

// jsonArray parses JSON_ARRAY: a list of values, a query, or only a
// RETURNING clause.
func (g *gram) jsonArray() (*pgast.Node, error) {
	t := g.next()
	g.next() // (
	var err error
	if g.isSelf(")") || g.is("returning") {
		c := &pgast.JsonArrayConstructor{AbsentOnNull: true, Location: loc(t)}
		if c.Output, err = g.jsonReturningOpt(); err != nil {
			return nil, err
		}
		return &pgast.Node{Node: &pgast.Node_JsonArrayConstructor{JsonArrayConstructor: c}}, g.expectSelf(")")
	}
	if g.startsSelect() {
		sel, err := g.selectBody()
		if err != nil {
			return nil, err
		}
		return g.jsonArrayQuery(t, sel)
	}
	c := &pgast.JsonArrayConstructor{Location: loc(t)}
	var first *pgast.JsonValueExpr
	if g.isSelf("(") {
		// A parenthesised query may go on as select_no_parens, as in
		// JSON_ARRAY((SELECT 1) UNION (SELECT 2)).
		start := g.peek()
		r, err := g.parenOrSelect(true)
		if err != nil {
			return nil, err
		}
		if r.sel != nil && g.isSelectTail() {
			sel, err := g.selectContinue(r.sel)
			if err != nil {
				return nil, err
			}
			return g.jsonArrayQuery(t, sel)
		}
		e, err := g.parenAsCExpr(r)
		if err != nil {
			return nil, err
		}
		if e, err = g.exprRest(e, start, precOr, false); err != nil {
			return nil, err
		}
		f, err := g.jsonFormatOpt()
		if err != nil {
			return nil, err
		}
		first = &pgast.JsonValueExpr{RawExpr: e, Format: f}
	}
	for {
		v := first
		first = nil
		var err error
		if v == nil {
			v, err = g.jsonValueExpr()
		}
		if err != nil {
			return nil, err
		}
		c.Exprs = append(c.Exprs, jsonValueNode(v))
		if !g.acceptSelf(",") {
			break
		}
	}
	if c.AbsentOnNull, err = g.jsonNullOpt(true); err != nil {
		return nil, err
	}
	if c.Output, err = g.jsonReturningOpt(); err != nil {
		return nil, err
	}
	return &pgast.Node{Node: &pgast.Node_JsonArrayConstructor{JsonArrayConstructor: c}}, g.expectSelf(")")
}

// jsonArrayQuery parses the rest of JSON_ARRAY '(' select_no_parens
// json_format_clause_opt json_returning_clause_opt ')' after the query.
func (g *gram) jsonArrayQuery(t token, sel *pgast.SelectStmt) (*pgast.Node, error) {
	q := &pgast.JsonArrayQueryConstructor{Query: selectNode(sel), AbsentOnNull: true, Location: loc(t)}
	var err error
	if q.Format, err = g.jsonFormatOpt(); err != nil {
		return nil, err
	}
	if q.Output, err = g.jsonReturningOpt(); err != nil {
		return nil, err
	}
	return &pgast.Node{Node: &pgast.Node_JsonArrayQueryConstructor{JsonArrayQueryConstructor: q}}, g.expectSelf(")")
}

// jsonAgg parses JSON_OBJECTAGG and JSON_ARRAYAGG with, outside
// func_expr_windowless, their FILTER and OVER clauses.
func (g *gram) jsonAgg() (*pgast.Node, error) {
	windowless := g.windowless
	t := g.next()
	g.next() // (
	ac := &pgast.JsonAggConstructor{Location: loc(t)}
	var node *pgast.Node
	var err error
	if t.str == "json_objectagg" {
		agg := &pgast.JsonObjectAgg{Constructor: ac}
		kv, err := g.jsonKeyValue(nil)
		if err != nil {
			return nil, err
		}
		agg.Arg = kv.GetJsonKeyValue()
		if agg.AbsentOnNull, err = g.jsonNullOpt(false); err != nil {
			return nil, err
		}
		if agg.Unique, err = g.jsonUniqueOpt(); err != nil {
			return nil, err
		}
		node = &pgast.Node{Node: &pgast.Node_JsonObjectAgg{JsonObjectAgg: agg}}
	} else {
		agg := &pgast.JsonArrayAgg{Constructor: ac}
		if agg.Arg, err = g.jsonValueExpr(); err != nil {
			return nil, err
		}
		if g.is("order") {
			if ac.AggOrder, err = g.sortClause(); err != nil {
				return nil, err
			}
		}
		if agg.AbsentOnNull, err = g.jsonNullOpt(true); err != nil {
			return nil, err
		}
		node = &pgast.Node{Node: &pgast.Node_JsonArrayAgg{JsonArrayAgg: agg}}
	}
	if ac.Output, err = g.jsonReturningOpt(); err != nil {
		return nil, err
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	if !windowless {
		if ac.AggFilter, ac.Over, err = g.filterOver(); err != nil {
			return nil, err
		}
	}
	return node, nil
}

// jsonQueryFunc parses JSON_EXISTS, JSON_VALUE and JSON_QUERY: the context
// item, the path and the clauses each takes.
func (g *gram) jsonQueryFunc() (*pgast.Node, error) {
	t := g.next()
	g.next() // (
	f := &pgast.JsonFuncExpr{Wrapper: pgast.JsonWrapper_JSW_UNSPEC, Quotes: pgast.JsonQuotes_JS_QUOTES_UNSPEC, Location: loc(t)}
	switch t.str {
	case "json_exists":
		f.Op = pgast.JsonExprOp_JSON_EXISTS_OP
	case "json_value":
		f.Op = pgast.JsonExprOp_JSON_VALUE_OP
	default:
		f.Op = pgast.JsonExprOp_JSON_QUERY_OP
	}
	var err error
	if f.ContextItem, err = g.jsonValueExpr(); err != nil {
		return nil, err
	}
	if err := g.expectSelf(","); err != nil {
		return nil, err
	}
	if f.Pathspec, err = g.aExpr(); err != nil {
		return nil, err
	}
	if f.Passing, err = g.jsonPassingOpt(); err != nil {
		return nil, err
	}
	if f.Op == pgast.JsonExprOp_JSON_EXISTS_OP {
		if f.OnError, err = g.jsonOnErrorOpt(); err != nil {
			return nil, err
		}
	} else {
		if f.Output, err = g.jsonReturningOpt(); err != nil {
			return nil, err
		}
		if f.Op == pgast.JsonExprOp_JSON_QUERY_OP {
			if f.Wrapper, err = g.jsonWrapper(); err != nil {
				return nil, err
			}
			if f.Quotes, err = g.jsonQuotes(); err != nil {
				return nil, err
			}
		}
		if f.OnEmpty, f.OnError, err = g.jsonBehaviorClause(); err != nil {
			return nil, err
		}
	}
	return &pgast.Node{Node: &pgast.Node_JsonFuncExpr{JsonFuncExpr: f}}, g.expectSelf(")")
}

// jsonPassingOpt parses json_passing_clause_opt: [PASSING json_value_expr
// AS ColLabel, ...].
func (g *gram) jsonPassingOpt() ([]*pgast.Node, error) {
	if !g.accept("passing") {
		return nil, nil
	}
	var list []*pgast.Node
	for {
		v, err := g.jsonValueExpr()
		if err != nil {
			return nil, err
		}
		if err := g.expect("as"); err != nil {
			return nil, err
		}
		name, err := g.colLabel()
		if err != nil {
			return nil, err
		}
		list = append(list, &pgast.Node{Node: &pgast.Node_JsonArgument{JsonArgument: &pgast.JsonArgument{Val: v, Name: name}}})
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// jsonWrapper parses json_wrapper_behavior: [WITHOUT [ARRAY] WRAPPER |
// WITH [CONDITIONAL | UNCONDITIONAL] [ARRAY] WRAPPER].
func (g *gram) jsonWrapper() (pgast.JsonWrapper, error) {
	switch {
	case g.accept("without"):
		g.accept("array")
		return pgast.JsonWrapper_JSW_NONE, g.expect("wrapper")
	case g.accept("with"):
		w := pgast.JsonWrapper_JSW_UNCONDITIONAL
		if g.accept("conditional") {
			w = pgast.JsonWrapper_JSW_CONDITIONAL
		} else {
			g.accept("unconditional")
		}
		g.accept("array")
		return w, g.expect("wrapper")
	}
	return pgast.JsonWrapper_JSW_UNSPEC, nil
}

// jsonQuotes parses json_quotes_clause_opt: [KEEP | OMIT QUOTES [ON SCALAR
// STRING]].
func (g *gram) jsonQuotes() (pgast.JsonQuotes, error) {
	q := pgast.JsonQuotes_JS_QUOTES_KEEP
	switch {
	case g.accept("keep"):
	case g.accept("omit"):
		q = pgast.JsonQuotes_JS_QUOTES_OMIT
	default:
		return pgast.JsonQuotes_JS_QUOTES_UNSPEC, nil
	}
	if err := g.expect("quotes"); err != nil {
		return 0, err
	}
	if g.accept("on") {
		if err := g.expect("scalar", "string"); err != nil {
			return 0, err
		}
	}
	return q, nil
}

// startsJSONBehavior reports whether a json_behavior starts here.
func (g *gram) startsJSONBehavior() bool {
	for _, w := range []string{"default", "error", "null", "true", "false", "unknown", "empty"} {
		if g.is(w) {
			return true
		}
	}
	return false
}

// jsonBehavior parses json_behavior: DEFAULT a_expr, ERROR, NULL, TRUE,
// FALSE, UNKNOWN, EMPTY [ARRAY | OBJECT].
func (g *gram) jsonBehavior() (*pgast.JsonBehavior, error) {
	t := g.next()
	b := &pgast.JsonBehavior{Location: loc(t)}
	switch t.str {
	case "default":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_DEFAULT
		var err error
		if b.Expr, err = g.aExpr(); err != nil {
			return nil, err
		}
	case "error":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_ERROR
	case "null":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_NULL
	case "true":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_TRUE
	case "false":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_FALSE
	case "unknown":
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_UNKNOWN
	default: // EMPTY
		b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_EMPTY_ARRAY
		if g.accept("object") {
			b.Btype = pgast.JsonBehaviorType_JSON_BEHAVIOR_EMPTY_OBJECT
		} else {
			g.accept("array")
		}
	}
	return b, nil
}

// jsonBehaviorClause parses json_behavior_clause_opt: [json_behavior ON
// EMPTY] [json_behavior ON ERROR].
func (g *gram) jsonBehaviorClause() (onEmpty, onError *pgast.JsonBehavior, err error) {
	if !g.startsJSONBehavior() {
		return nil, nil, nil
	}
	b, err := g.jsonBehavior()
	if err != nil {
		return nil, nil, err
	}
	if err := g.expect("on"); err != nil {
		return nil, nil, err
	}
	if g.accept("error") {
		return nil, b, nil
	}
	if err := g.expect("empty"); err != nil {
		return nil, nil, err
	}
	if !g.startsJSONBehavior() {
		return b, nil, nil
	}
	e, err := g.jsonBehavior()
	if err != nil {
		return nil, nil, err
	}
	return b, e, g.expect("on", "error")
}

// jsonOnErrorOpt parses json_on_error_clause_opt: [json_behavior ON ERROR].
func (g *gram) jsonOnErrorOpt() (*pgast.JsonBehavior, error) {
	if !g.startsJSONBehavior() {
		return nil, nil
	}
	b, err := g.jsonBehavior()
	if err != nil {
		return nil, err
	}
	return b, g.expect("on", "error")
}

// jsonPathSpec is makeJsonTablePathSpec.
func jsonPathSpec(s token, name string, nameLoc int32) *pgast.JsonTablePathSpec {
	return &pgast.JsonTablePathSpec{
		String_: pgast.MakeAConstStrNode(s.str, loc(s)), Name: name, NameLocation: nameLoc, Location: loc(s),
	}
}

// jsonTable parses json_table in FROM: JSON_TABLE '(' json_value_expr ','
// a_expr [AS name] [PASSING ...] COLUMNS '(' ... ')' [json_behavior ON
// ERROR] ')', with its alias.
func (g *gram) jsonTable(lateral bool) (*pgast.Node, error) {
	t := g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	jt := &pgast.JsonTable{Lateral: lateral, Location: loc(t)}
	var err error
	if jt.ContextItem, err = g.jsonValueExpr(); err != nil {
		return nil, err
	}
	if err := g.expectSelf(","); err != nil {
		return nil, err
	}
	pathTok := g.peek()
	path, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	// The name's location is that of json_table_path_name_opt, at AS.
	name, nameLoc := "", int32(-1)
	if as := g.peek(); g.accept("as") {
		if name, err = g.colID(); err != nil {
			return nil, err
		}
		nameLoc = loc(as)
	}
	if jt.Passing, err = g.jsonPassingOpt(); err != nil {
		return nil, err
	}
	if err := g.expect("columns"); err != nil {
		return nil, err
	}
	if jt.Columns, err = g.jsonTableColumns(); err != nil {
		return nil, err
	}
	if jt.OnError, err = g.jsonOnErrorOpt(); err != nil {
		return nil, err
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	// The action checks the path once the whole JSON_TABLE is read.
	c := path.GetAConst()
	if c == nil || c.GetSval() == nil {
		return nil, g.errorAt(pathTok, "only string constants are supported in JSON_TABLE path specification")
	}
	jt.Pathspec = jsonPathSpec(token{str: c.GetSval().GetSval(), pos: int(c.GetLocation())}, name, nameLoc)
	if jt.Alias, _, err = g.aliasClause(false); err != nil {
		return nil, err
	}
	return &pgast.Node{Node: &pgast.Node_JsonTable{JsonTable: jt}}, nil
}

// jsonTableColumns parses '(' json_table_column_definition_list ')'.
func (g *gram) jsonTableColumns() ([]*pgast.Node, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	defer g.leave()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var cols []*pgast.Node
	for {
		c, err := g.jsonTableColumn()
		if err != nil {
			return nil, err
		}
		cols = append(cols, &pgast.Node{Node: &pgast.Node_JsonTableColumn{JsonTableColumn: c}})
		if !g.acceptSelf(",") {
			return cols, g.expectSelf(")")
		}
	}
}

// jsonTableColumn parses json_table_column_definition.
func (g *gram) jsonTableColumn() (*pgast.JsonTableColumn, error) {
	start := g.peek()
	c := &pgast.JsonTableColumn{Location: loc(start)}
	// NESTED is unreserved: before PATH or a string it starts a nested
	// column list, otherwise it names a column.
	if g.is("nested") && (g.isAt(1, "path") || g.peekAt(1).kind == tString) {
		g.next()
		g.accept("path")
		s := g.peek()
		if s.kind != tString {
			return nil, g.syntaxError()
		}
		g.next()
		name, nameLoc := "", int32(-1)
		if g.accept("as") {
			nt := g.peek()
			var err error
			if name, err = g.colID(); err != nil {
				return nil, err
			}
			nameLoc = loc(nt)
		}
		if err := g.expect("columns"); err != nil {
			return nil, err
		}
		cols, err := g.jsonTableColumns()
		if err != nil {
			return nil, err
		}
		c.Coltype, c.Pathspec, c.Columns = pgast.JsonTableColumnType_JTC_NESTED, jsonPathSpec(s, name, nameLoc), cols
		c.Wrapper, c.Quotes = pgast.JsonWrapper_JSW_UNSPEC, pgast.JsonQuotes_JS_QUOTES_UNSPEC
		return c, nil
	}
	var err error
	if c.Name, err = g.colID(); err != nil {
		return nil, err
	}
	if g.accept("for") {
		c.Coltype = pgast.JsonTableColumnType_JTC_FOR_ORDINALITY
		c.Wrapper, c.Quotes = pgast.JsonWrapper_JSW_UNSPEC, pgast.JsonQuotes_JS_QUOTES_UNSPEC
		return c, g.expect("ordinality")
	}
	if c.TypeName, err = g.typeName(); err != nil {
		return nil, err
	}
	c.Coltype, c.Format = pgast.JsonTableColumnType_JTC_REGULAR, jsonFormatDefault()
	exists := g.accept("exists")
	if exists {
		c.Coltype, c.Wrapper, c.Quotes = pgast.JsonTableColumnType_JTC_EXISTS, pgast.JsonWrapper_JSW_NONE, pgast.JsonQuotes_JS_QUOTES_UNSPEC
	} else if g.isFormatJSON() {
		c.Coltype = pgast.JsonTableColumnType_JTC_FORMATTED
		if c.Format, err = g.jsonFormatOpt(); err != nil {
			return nil, err
		}
	}
	if g.accept("path") {
		s := g.peek()
		if s.kind != tString {
			return nil, g.syntaxError()
		}
		g.next()
		c.Pathspec = jsonPathSpec(s, "", -1)
	}
	if exists {
		c.OnError, err = g.jsonOnErrorOpt()
		return c, err
	}
	if c.Wrapper, err = g.jsonWrapper(); err != nil {
		return nil, err
	}
	if c.Quotes, err = g.jsonQuotes(); err != nil {
		return nil, err
	}
	c.OnEmpty, c.OnError, err = g.jsonBehaviorClause()
	return c, err
}
