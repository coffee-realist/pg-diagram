package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The printers of the SQL/XML and SQL/JSON constructs. expr routes each
// node kind here (otherExpr in print_expr.go), funcCall routes the
// XMLEXISTS call, and the FROM printer routes JSON_TABLE and XMLTABLE.
//
// What libpg_query's output shows of them, beyond the joining rules of
// print.go:
//
//   - The XML functions are written in lower case (xmlelement(name x)),
//     the SQL/JSON ones in upper case (JSON_OBJECT(...)), and XMLEXISTS
//     with a blank before its parenthesis like a keyword.
//   - No operand of these constructs is parenthesised, not even the
//     argument of IS DOCUMENT and IS JSON, except the row expression of
//     XMLTABLE, which always is, and AT TIME ZONE and AT LOCAL in XMLEXISTS.
//     As operands, JSON_EXISTS, JSON_QUERY and JSON_VALUE (clsJSONQuery)
//     are wrapped in subscripts, field selections and POSITION, JSON(...),
//     JSON_SCALAR, JSON_SERIALIZE and IS JSON (clsJSON) in POSITION only,
//     and the others nowhere (clsOther).
//   - Several constructs leave an empty operand (blank) where an optional
//     clause is missing or after a clause, which comes out as a doubled
//     blank or a blank before "," and ")": after the context item of the
//     query functions and JSON_TABLE ("JSON_VALUE(a , '$')"), after the
//     values of PASSING ("PASSING b  AS x"), after RETURNING of the query
//     functions, after the value of JSON(...) and at the end of
//     JSON_SERIALIZE, in place of the PATH of a JSON_TABLE column, and
//     after an empty argument list of the constructors ("JSON_OBJECT(
//     RETURNING jsonb)").
//   - Options that are the default of their construct are left out, so
//     only the non-default one of ABSENT ON NULL and NULL ON NULL shows:
//     ABSENT ON NULL for the object constructors, NULL ON NULL for the
//     array ones. WITH UNIQUE KEYS is written WITH UNIQUE except in
//     JSON(...).

// The values of XmlStandaloneType that XMLROOT keeps as its third argument
// (xmlStandaloneYes and the others of gram_expr_xml.go), as printed.
var xmlStandalone = map[int32]string{
	xmlStandaloneYes:     "yes",
	xmlStandaloneNo:      "no",
	xmlStandaloneNoValue: "no value",
}

// xmlExpr prints XMLELEMENT, XMLFOREST, XMLPARSE, XMLPI, XMLROOT,
// XMLCONCAT and IS DOCUMENT.
func (p *printer) xmlExpr(n *pgast.XmlExpr) {
	switch n.Op {
	case pgast.IsDocument:
		if len(n.Args) != 1 {
			p.failNode(n)
			return
		}
		p.expr(n.Args[0])
		p.words("IS", "DOCUMENT")
	case pgast.IsXMLConcat:
		p.word("xmlconcat")
		p.call()
		p.exprList(n.Args)
		p.close()
	case pgast.IsXMLElement:
		p.word("xmlelement")
		p.call()
		p.word("name")
		p.ident(n.Name)
		if len(n.NamedArgs) > 0 {
			p.comma()
			p.word("xmlattributes")
			p.call()
			p.xmlNamedArgs(n.NamedArgs)
			p.close()
		}
		for _, a := range n.Args {
			p.comma()
			p.expr(a)
		}
		p.close()
	case pgast.IsXMLForest:
		p.word("xmlforest")
		p.call()
		p.xmlNamedArgs(n.NamedArgs)
		p.close()
	case pgast.IsXMLParse:
		// The second argument, whether whitespace is preserved, is not
		// printed.
		if len(n.Args) < 1 {
			p.failNode(n)
			return
		}
		p.word("xmlparse")
		p.call()
		p.xmlOption(n.Xmloption)
		p.expr(n.Args[0])
		p.close()
	case pgast.IsXMLPI:
		p.word("xmlpi")
		p.call()
		p.word("name")
		p.ident(n.Name)
		for _, a := range n.Args {
			p.comma()
			p.expr(a)
		}
		p.close()
	case pgast.IsXMLRoot:
		p.xmlRoot(n)
	default:
		p.failNode(n)
	}
}

// xmlNamedArgs prints the arguments of XMLATTRIBUTES and XMLFOREST:
// value [AS name].
func (p *printer) xmlNamedArgs(list []pgast.Node) {
	for i, a := range list {
		if i > 0 {
			p.comma()
		}
		rt, ok := a.(*pgast.ResTarget)
		if !ok || rt == nil {
			p.failNode(a)
			return
		}
		p.expr(rt.Val)
		if rt.Name != "" {
			p.word("AS")
			p.ident(rt.Name)
		}
	}
}

// xmlOption prints DOCUMENT or CONTENT of XMLPARSE and XMLSERIALIZE.
func (p *printer) xmlOption(o pgast.XmlOptionType) {
	if o == pgast.XMLOptionDocument {
		p.word("document")
	} else {
		p.word("content")
	}
}

// xmlRoot prints XMLROOT(doc, VERSION v [, STANDALONE s]). libpg_query
// takes the version for a constant and fails on other expressions; the
// NULL constant is NO VALUE.
func (p *printer) xmlRoot(n *pgast.XmlExpr) {
	if len(n.Args) != 3 {
		p.failNode(n)
		return
	}
	version, ok1 := n.Args[1].(*pgast.A_Const)
	standalone, ok2 := n.Args[2].(*pgast.A_Const)
	if !ok1 || !ok2 || version == nil || standalone == nil {
		p.failNode(n)
		return
	}
	p.word("xmlroot")
	p.call()
	p.expr(n.Args[0])
	p.comma()
	p.word("version")
	if version.Isnull {
		p.words("no", "value")
	} else {
		p.aConst(version)
	}
	sv, ok := standalone.Val.(*pgast.Integer)
	if !ok || sv == nil {
		p.failNode(n)
		return
	}
	if s, ok := xmlStandalone[sv.Ival]; ok {
		p.comma()
		p.word("standalone")
		p.word(s)
	}
	p.close()
}

// xmlSerialize prints XMLSERIALIZE(...).
func (p *printer) xmlSerialize(n *pgast.XmlSerialize) {
	if n.TypeName == nil {
		p.failNode(n)
		return
	}
	p.word("xmlserialize")
	p.call()
	p.xmlOption(n.Xmloption)
	p.expr(n.Expr)
	p.word("AS")
	p.typeName(n.TypeName)
	if n.Indent {
		p.word("INDENT")
	}
	p.close()
}

// posXMLExists: the operands of XMLEXISTS, where libpg_query wraps only
// AT TIME ZONE and AT LOCAL.
const posXMLExists operandPos = clsZone

// xmlExists prints XMLEXISTS(...), the pg_catalog.xmlexists call in SQL
// syntax.
func (p *printer) xmlExists(fc *pgast.FuncCall) {
	if len(fc.Args) != 2 {
		p.failNode(fc)
		return
	}
	p.word("xmlexists")
	p.open()
	p.exprAt(posXMLExists, fc.Args[0])
	p.word("PASSING")
	p.exprAt(posXMLExists, fc.Args[1])
	p.close()
}

// jsonFormat prints FORMAT JSON [ENCODING enc], or nothing for the default
// format. The JSONB format, which no syntax gives, is printed as FORMAT
// JSON too.
func (p *printer) jsonFormat(f *pgast.JsonFormat) {
	if f == nil || f.FormatType == pgast.JSFormatDefault {
		return
	}
	p.words("FORMAT", "JSON")
	switch f.Encoding {
	case pgast.JSEncUTF8:
		p.words("ENCODING", "utf8")
	case pgast.JSEncUTF16:
		p.words("ENCODING", "utf16")
	case pgast.JSEncUTF32:
		p.words("ENCODING", "utf32")
	}
}

// jsonValueExpr prints a value with its format.
func (p *printer) jsonValueExpr(v *pgast.JsonValueExpr) {
	if v == nil {
		p.failNode(v)
		return
	}
	p.expr(v.RawExpr)
	p.jsonFormat(v.Format)
}

// jsonOutput prints RETURNING type [format], or nothing without an output
// clause.
func (p *printer) jsonOutput(o *pgast.JsonOutput) {
	if o == nil || o.TypeName == nil {
		return
	}
	p.word("RETURNING")
	p.typeName(o.TypeName)
	if o.Returning != nil {
		p.jsonFormat(o.Returning.Format)
	}
}

// jsonOpenArgs prints the parenthesis of a constructor; an empty argument
// list leaves its blank before the clauses that follow.
func (p *printer) jsonOpenArgs(name string, empty bool) {
	p.word(name)
	p.call()
	if empty {
		p.blank()
	}
}

// jsonKeyValue prints key: value.
func (p *printer) jsonKeyValue(n pgast.Node) {
	kv, ok := n.(*pgast.JsonKeyValue)
	if !ok || kv == nil {
		p.failNode(n)
		return
	}
	p.expr(kv.Key)
	p.attach(":")
	p.jsonValueExpr(kv.Value)
}

// jsonObjectConstructor prints JSON_OBJECT(...).
func (p *printer) jsonObjectConstructor(n *pgast.JsonObjectConstructor) {
	p.jsonOpenArgs("JSON_OBJECT", len(n.Exprs) == 0)
	for i, e := range n.Exprs {
		if i > 0 {
			p.comma()
		}
		p.jsonKeyValue(e)
	}
	if n.AbsentOnNull {
		p.words("ABSENT", "ON", "NULL")
	}
	if n.Unique {
		p.words("WITH", "UNIQUE")
	}
	p.jsonOutput(n.Output)
	p.close()
}

// jsonArrayConstructor prints JSON_ARRAY(values).
func (p *printer) jsonArrayConstructor(n *pgast.JsonArrayConstructor) {
	p.jsonOpenArgs("JSON_ARRAY", len(n.Exprs) == 0)
	for i, e := range n.Exprs {
		if i > 0 {
			p.comma()
		}
		v, ok := e.(*pgast.JsonValueExpr)
		if !ok {
			p.failNode(e)
			return
		}
		p.jsonValueExpr(v)
	}
	if !n.AbsentOnNull {
		p.words("NULL", "ON", "NULL")
	}
	p.jsonOutput(n.Output)
	p.close()
}

// jsonArrayQueryConstructor prints JSON_ARRAY(query).
func (p *printer) jsonArrayQueryConstructor(n *pgast.JsonArrayQueryConstructor) {
	sel, ok := n.Query.(*pgast.SelectStmt)
	if !ok || sel == nil {
		p.failNode(n)
		return
	}
	p.word("JSON_ARRAY")
	p.call()
	p.selectStmt(sel)
	p.jsonFormat(n.Format)
	p.jsonOutput(n.Output)
	p.close()
}

// jsonAggTail prints what follows the arguments of JSON_OBJECTAGG and
// JSON_ARRAYAGG: the output clause, the parenthesis, FILTER and OVER.
func (p *printer) jsonAggTail(c *pgast.JsonAggConstructor) {
	p.jsonOutput(c.Output)
	p.close()
	if c.AggFilter != nil {
		p.word("FILTER")
		p.open()
		p.word("WHERE")
		p.expr(c.AggFilter)
		p.close()
	}
	if c.Over != nil {
		p.word("OVER")
		if c.Over.Name != "" {
			p.ident(c.Over.Name)
		} else {
			p.windowDef(c.Over)
		}
	}
}

// jsonObjectAgg prints JSON_OBJECTAGG(...).
func (p *printer) jsonObjectAgg(n *pgast.JsonObjectAgg) {
	if n.Constructor == nil || n.Arg == nil {
		p.failNode(n)
		return
	}
	p.word("JSON_OBJECTAGG")
	p.call()
	p.jsonKeyValue(n.Arg)
	if len(n.Constructor.AggOrder) > 0 {
		p.words("ORDER", "BY")
		p.sortList(n.Constructor.AggOrder)
	}
	if n.AbsentOnNull {
		p.words("ABSENT", "ON", "NULL")
	}
	if n.Unique {
		p.words("WITH", "UNIQUE")
	}
	p.jsonAggTail(n.Constructor)
}

// jsonArrayAgg prints JSON_ARRAYAGG(...).
func (p *printer) jsonArrayAgg(n *pgast.JsonArrayAgg) {
	if n.Constructor == nil {
		p.failNode(n)
		return
	}
	p.word("JSON_ARRAYAGG")
	p.call()
	p.jsonValueExpr(n.Arg)
	if len(n.Constructor.AggOrder) > 0 {
		p.words("ORDER", "BY")
		p.sortList(n.Constructor.AggOrder)
	}
	if !n.AbsentOnNull {
		p.words("NULL", "ON", "NULL")
	}
	p.jsonAggTail(n.Constructor)
}

// jsonParseExpr prints JSON(...).
func (p *printer) jsonParseExpr(n *pgast.JsonParseExpr) {
	p.word("JSON")
	p.call()
	p.jsonValueExpr(n.Expr)
	p.blank()
	if n.UniqueKeys {
		p.words("WITH", "UNIQUE", "KEYS")
	}
	p.close()
}

// jsonScalarExpr prints JSON_SCALAR(...).
func (p *printer) jsonScalarExpr(n *pgast.JsonScalarExpr) {
	p.word("JSON_SCALAR")
	p.call()
	p.expr(n.Expr)
	p.close()
}

// jsonSerializeExpr prints JSON_SERIALIZE(...).
func (p *printer) jsonSerializeExpr(n *pgast.JsonSerializeExpr) {
	p.word("JSON_SERIALIZE")
	p.call()
	p.jsonValueExpr(n.Expr)
	p.jsonOutput(n.Output)
	p.blank()
	p.close()
}

// jsonFuncNames are the names of the SQL/JSON query functions, as printed.
var jsonFuncNames = map[pgast.JsonExprOp]string{
	pgast.JSONExistsOp: "JSON_EXISTS",
	pgast.JSONQueryOp:  "JSON_QUERY",
	pgast.JSONValueOp:  "JSON_VALUE",
}

// jsonFuncExpr prints JSON_EXISTS, JSON_QUERY and JSON_VALUE.
func (p *printer) jsonFuncExpr(n *pgast.JsonFuncExpr) {
	name, ok := jsonFuncNames[n.Op]
	if !ok {
		p.failNode(n)
		return
	}
	p.word(name)
	p.call()
	p.jsonValueExpr(n.ContextItem)
	p.blank()
	p.comma()
	p.expr(n.Pathspec)
	p.jsonPassing(n.Passing)
	if n.Output != nil && n.Output.TypeName != nil {
		p.jsonOutput(n.Output)
		p.blank()
	}
	p.jsonWrapperQuotes(n.Wrapper, n.Quotes)
	p.jsonBehavior(n.OnEmpty, "EMPTY")
	p.jsonBehavior(n.OnError, "ERROR")
	p.close()
}

// jsonPassing prints PASSING value AS name, ..., or nothing for an empty
// list.
func (p *printer) jsonPassing(list []pgast.Node) {
	if len(list) == 0 {
		return
	}
	p.word("PASSING")
	for i, a := range list {
		if i > 0 {
			p.comma()
		}
		arg, ok := a.(*pgast.JsonArgument)
		if !ok || arg == nil {
			p.failNode(a)
			return
		}
		p.jsonValueExpr(arg.Val)
		p.blank()
		p.word("AS")
		p.ident(arg.Name)
	}
}

// jsonWrapperQuotes prints the wrapper and quotes clauses of JSON_QUERY and
// of the JSON_TABLE columns, when they are given.
func (p *printer) jsonWrapperQuotes(w pgast.JsonWrapper, q pgast.JsonQuotes) {
	switch w {
	case pgast.JSWNone:
		p.words("WITHOUT", "WRAPPER")
	case pgast.JSWConditional:
		p.words("WITH", "CONDITIONAL", "WRAPPER")
	case pgast.JSWUnconditional:
		p.words("WITH", "UNCONDITIONAL", "WRAPPER")
	}
	switch q {
	case pgast.JSQuotesKeep:
		p.words("KEEP", "QUOTES")
	case pgast.JSQuotesOmit:
		p.words("OMIT", "QUOTES")
	}
}

// jsonBehaviors are the ON EMPTY and ON ERROR behaviours other than
// DEFAULT, as printed.
var jsonBehaviors = map[pgast.JsonBehaviorType][]string{
	pgast.JSONBehaviorNull:        {"NULL"},
	pgast.JSONBehaviorError:       {"ERROR"},
	pgast.JSONBehaviorEmpty:       {"EMPTY"},
	pgast.JSONBehaviorTrue:        {"TRUE"},
	pgast.JSONBehaviorFalse:       {"FALSE"},
	pgast.JSONBehaviorUnknown:     {"UNKNOWN"},
	pgast.JSONBehaviorEmptyArray:  {"EMPTY", "ARRAY"},
	pgast.JSONBehaviorEmptyObject: {"EMPTY", "OBJECT"},
}

// jsonBehavior prints behaviour ON EMPTY or ON ERROR (on names which), or
// nothing when b is nil.
func (p *printer) jsonBehavior(b *pgast.JsonBehavior, on string) {
	if b == nil {
		return
	}
	if b.Btype == pgast.JSONBehaviorDefault {
		p.word("DEFAULT")
		p.expr(b.Expr)
	} else if ws, ok := jsonBehaviors[b.Btype]; ok {
		p.words(ws...)
	} else {
		p.failNode(b)
		return
	}
	p.words("ON", on)
}

// jsonIsPredicate prints expr IS JSON [VALUE | ARRAY | OBJECT | SCALAR]
// [WITH UNIQUE]; IS NOT JSON is a NOT around it.
func (p *printer) jsonIsPredicate(n *pgast.JsonIsPredicate) {
	p.expr(n.Expr)
	p.words("IS", "JSON")
	switch n.ItemType {
	case pgast.JSTypeObject:
		p.word("OBJECT")
	case pgast.JSTypeArray:
		p.word("ARRAY")
	case pgast.JSTypeScalar:
		p.word("SCALAR")
	}
	if n.UniqueKeys {
		p.words("WITH", "UNIQUE")
	}
}

// jsonTable prints JSON_TABLE(...) with its alias, the whole FROM item:
// the FROM printer of print_select.go routes it here. libpg_query leaves
// out LATERAL and writes the alias without AS.
func (p *printer) jsonTable(n *pgast.JsonTable) {
	if n.Pathspec == nil {
		p.failNode(n)
		return
	}
	p.word("JSON_TABLE")
	p.call()
	p.jsonValueExpr(n.ContextItem)
	p.blank()
	p.comma()
	p.jsonTablePath(n.Pathspec)
	p.jsonPassing(n.Passing)
	p.jsonTableColumns(n.Columns)
	if n.OnError != nil {
		p.stick() // "COLUMNS (...)ERROR ON ERROR"
		p.jsonBehavior(n.OnError, "ERROR")
	}
	p.close()
	if n.Alias != nil {
		p.tableFuncAlias(n.Alias)
	}
}

// jsonTablePath prints the path of JSON_TABLE or of a NESTED column, with
// its name.
func (p *printer) jsonTablePath(ps *pgast.JsonTablePathSpec) {
	p.expr(ps.String)
	if ps.Name != "" {
		p.word("AS")
		p.ident(ps.Name)
	}
}

// jsonTableColumns prints COLUMNS (...) of JSON_TABLE and of a NESTED
// column.
func (p *printer) jsonTableColumns(cols []pgast.Node) {
	p.word("COLUMNS")
	p.open()
	for i, c := range cols {
		if i > 0 {
			p.comma()
		}
		col, ok := c.(*pgast.JsonTableColumn)
		if !ok || col == nil {
			p.failNode(c)
			return
		}
		p.jsonTableColumn(col)
	}
	p.close()
}

// jsonTableColumn prints one column of JSON_TABLE. A column without a PATH
// leaves its blank in place of it.
func (p *printer) jsonTableColumn(c *pgast.JsonTableColumn) {
	switch c.Coltype {
	case pgast.JTCNested:
		if c.Pathspec == nil {
			p.failNode(c)
			return
		}
		if !p.enter() {
			return
		}
		defer p.leave()
		p.words("NESTED", "PATH")
		p.jsonTablePath(c.Pathspec)
		p.jsonTableColumns(c.Columns)
		return
	case pgast.JTCForOrdinality:
		p.ident(c.Name)
		p.blank()
		p.words("FOR", "ORDINALITY")
		return
	case pgast.JTCRegular, pgast.JTCFormatted, pgast.JTCExists:
		if c.TypeName == nil {
			p.failNode(c)
			return
		}
	default:
		p.failNode(c)
		return
	}
	p.ident(c.Name)
	p.typeName(c.TypeName)
	if c.Coltype == pgast.JTCExists {
		p.word("EXISTS")
	}
	p.jsonFormat(c.Format)
	if c.Pathspec != nil {
		p.word("PATH")
		p.expr(c.Pathspec.String)
	} else {
		p.blank()
	}
	if c.Coltype != pgast.JTCExists {
		p.jsonWrapperQuotes(c.Wrapper, c.Quotes)
	}
	p.jsonBehavior(c.OnEmpty, "EMPTY")
	p.jsonBehavior(c.OnError, "ERROR")
}

// xmlTable prints XMLTABLE(...) with LATERAL and its alias, the whole FROM
// item: the FROM printer of print_select.go routes it here. The row
// expression is always in parentheses.
func (p *printer) xmlTable(n *pgast.RangeTableFunc) {
	if n.Lateral {
		p.word("LATERAL")
	}
	p.word("xmltable")
	p.call()
	if len(n.Namespaces) > 0 {
		p.word("xmlnamespaces")
		p.call()
		for i, ns := range n.Namespaces {
			if i > 0 {
				p.comma()
			}
			rt, ok := ns.(*pgast.ResTarget)
			if !ok || rt == nil {
				p.failNode(ns)
				return
			}
			if rt.Name == "" {
				p.word("DEFAULT")
				p.expr(rt.Val)
			} else {
				p.expr(rt.Val)
				p.word("AS")
				p.ident(rt.Name)
			}
		}
		p.close()
		p.comma()
	}
	p.parens(func() { p.expr(n.Rowexpr) })
	p.word("PASSING")
	p.expr(n.Docexpr)
	p.word("COLUMNS")
	for i, c := range n.Columns {
		if i > 0 {
			p.comma()
		}
		col, ok := c.(*pgast.RangeTableFuncCol)
		if !ok || col == nil {
			p.failNode(c)
			return
		}
		p.xmlTableColumn(col)
	}
	p.close()
	if n.Alias != nil {
		p.word("AS")
		p.tableFuncAlias(n.Alias)
	}
}

// xmlTableColumn prints one column of XMLTABLE: name FOR ORDINALITY, or
// name type [PATH expr] [DEFAULT expr] [NOT NULL].
func (p *printer) xmlTableColumn(c *pgast.RangeTableFuncCol) {
	p.ident(c.Colname)
	if c.ForOrdinality {
		p.words("FOR", "ORDINALITY")
		return
	}
	if c.TypeName == nil {
		p.failNode(c)
		return
	}
	p.typeName(c.TypeName)
	if c.Colexpr != nil {
		p.word("PATH")
		p.expr(c.Colexpr)
	}
	if c.Coldefexpr != nil {
		p.word("DEFAULT")
		p.expr(c.Coldefexpr)
	}
	if c.IsNotNull {
		p.words("NOT", "NULL")
	}
}

// tableFuncAlias prints the alias of a table function, name[(columns)],
// without AS.
func (p *printer) tableFuncAlias(a *pgast.Alias) {
	p.ident(a.Aliasname)
	if len(a.Colnames) == 0 {
		return
	}
	p.call()
	for i, c := range a.Colnames {
		if i > 0 {
			p.comma()
		}
		s, ok := c.(*pgast.String)
		if !ok || s == nil {
			p.failNode(c)
			return
		}
		p.ident(s.Sval)
	}
	p.close()
}
