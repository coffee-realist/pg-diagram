package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The deparse of the XML and SQL/JSON nodes, after postgres_deparse.c of
// libpg_query, spaces and all.

// xmlAttributeList is deparseXmlAttributeList.
func (d *deparser) xmlAttributeList(list []*pg_query.Node) {
	for i, n := range list {
		if i > 0 {
			d.write(", ")
		}
		rt := n.GetResTarget()
		d.expr(rt.GetVal(), ctxAExpr)
		if rt.GetName() != "" {
			d.write(" AS ")
			d.write(quoteIdent(rt.GetName()))
		}
	}
}

// xmlOption writes the DOCUMENT or CONTENT of XMLPARSE and XMLSERIALIZE.
func (d *deparser) xmlOption(o pg_query.XmlOptionType) {
	if o == pg_query.XmlOptionType_XMLOPTION_CONTENT {
		d.write("content ")
	} else {
		d.write("document ")
	}
}

// xmlFuncExpr is the part of deparseXmlExpr for the XML functions.
func (d *deparser) xmlFuncExpr(x *pg_query.XmlExpr) {
	args := x.GetArgs()
	switch x.GetOp() {
	case pg_query.XmlExprOp_IS_XMLELEMENT:
		d.write("xmlelement(name ")
		d.write(quoteIdent(x.GetName()))
		if len(x.GetNamedArgs()) > 0 {
			d.write(", xmlattributes(")
			d.xmlAttributeList(x.GetNamedArgs())
			d.write(")")
		}
		if len(args) > 0 {
			d.write(", ")
			d.exprList(args)
		}
		d.write(")")
	case pg_query.XmlExprOp_IS_XMLFOREST:
		d.write("xmlforest(")
		d.xmlAttributeList(x.GetNamedArgs())
		d.writeByte(')')
	case pg_query.XmlExprOp_IS_XMLPARSE:
		if len(args) != 2 {
			d.fail()
			return
		}
		d.write("xmlparse(")
		d.xmlOption(x.GetXmloption())
		d.expr(args[0], ctxAExpr)
		d.writeByte(')')
	case pg_query.XmlExprOp_IS_XMLPI:
		d.write("xmlpi(name ")
		d.write(quoteIdent(x.GetName()))
		if len(args) > 0 {
			d.write(", ")
			d.expr(args[0], ctxAExpr)
		}
		d.writeByte(')')
	case pg_query.XmlExprOp_IS_XMLROOT:
		if len(args) != 3 || args[1].GetAConst() == nil || args[2].GetAConst() == nil {
			d.fail()
			return
		}
		d.write("xmlroot(")
		d.expr(args[0], ctxAExpr)
		d.write(", version ")
		if args[1].GetAConst().GetIsnull() {
			d.write("no value")
		} else {
			d.expr(args[1], ctxAExpr)
		}
		switch args[2].GetAConst().GetIval().GetIval() {
		case xmlStandaloneYes:
			d.write(", standalone yes")
		case xmlStandaloneNo:
			d.write(", standalone no")
		case xmlStandaloneNoValue:
			d.write(", standalone no value")
		}
		d.writeByte(')')
	default:
		d.fail()
	}
}

// xmlSerialize is deparseXmlSerialize.
func (d *deparser) xmlSerialize(x *pg_query.XmlSerialize) {
	d.write("xmlserialize(")
	d.xmlOption(x.GetXmloption())
	d.expr(x.GetExpr(), ctxAExpr)
	d.write(" AS ")
	d.typeName(x.GetTypeName())
	if x.GetIndent() {
		d.write(" INDENT")
	}
	d.write(")")
}

// rangeTableFunc is deparseRangeTableFunc, XMLTABLE in FROM.
func (d *deparser) rangeTableFunc(r *pg_query.RangeTableFunc) {
	if r.GetLateral() {
		d.write("LATERAL ")
	}
	d.write("xmltable(")
	if ns := r.GetNamespaces(); len(ns) > 0 {
		d.write("xmlnamespaces(")
		for i, n := range ns {
			if i > 0 {
				d.write(", ")
			}
			rt := n.GetResTarget()
			if rt.GetName() == "" {
				d.write("DEFAULT ")
			}
			d.expr(rt.GetVal(), ctxNone)
			if rt.GetName() != "" {
				d.write(" AS ")
				d.write(quoteIdent(rt.GetName()))
			}
		}
		d.write("), ")
	}
	d.writeByte('(')
	d.expr(r.GetRowexpr(), ctxNone)
	d.write(") PASSING ")
	d.expr(r.GetDocexpr(), ctxNone)
	d.write(" COLUMNS ")
	for i, n := range r.GetColumns() {
		if i > 0 {
			d.write(", ")
		}
		c := n.GetRangeTableFuncCol()
		d.write(quoteIdent(c.GetColname()))
		d.writeByte(' ')
		if c.GetForOrdinality() {
			d.write("FOR ORDINALITY ")
		} else {
			d.typeName(c.GetTypeName())
			d.writeByte(' ')
			if c.GetColexpr() != nil {
				d.write("PATH ")
				d.expr(c.GetColexpr(), ctxNone)
				d.writeByte(' ')
			}
			if c.GetColdefexpr() != nil {
				d.write("DEFAULT ")
				d.expr(c.GetColdefexpr(), ctxNone)
				d.writeByte(' ')
			}
			if c.GetIsNotNull() {
				d.write("NOT NULL ")
			}
		}
		d.removeTrailingSpace()
	}
	d.write(") ")
	if r.GetAlias() != nil {
		d.write("AS ")
		d.alias(r.GetAlias())
	}
	d.removeTrailingSpace()
}

// jsonFormat is deparseJsonFormat: FORMAT JSON with its encoding and a
// trailing space, or nothing.
func (d *deparser) jsonFormat(f *pg_query.JsonFormat) {
	if f == nil || f.GetFormatType() == pg_query.JsonFormatType_JS_FORMAT_DEFAULT {
		return
	}
	d.write("FORMAT JSON ")
	switch f.GetEncoding() {
	case pg_query.JsonEncoding_JS_ENC_UTF8:
		d.write("ENCODING utf8 ")
	case pg_query.JsonEncoding_JS_ENC_UTF16:
		d.write("ENCODING utf16 ")
	case pg_query.JsonEncoding_JS_ENC_UTF32:
		d.write("ENCODING utf32 ")
	}
}

// jsonValueExpr is deparseJsonValueExpr.
func (d *deparser) jsonValueExpr(v *pg_query.JsonValueExpr) {
	if v == nil {
		d.fail()
		return
	}
	d.expr(v.GetRawExpr(), ctxAExpr)
	d.writeByte(' ')
	d.jsonFormat(v.GetFormat())
}

// jsonKeyValue is deparseJsonKeyValue.
func (d *deparser) jsonKeyValue(kv *pg_query.JsonKeyValue) {
	d.expr(kv.GetKey(), ctxAExpr)
	d.write(": ")
	d.jsonValueExpr(kv.GetValue())
}

// jsonOutput is deparseJsonOutput.
func (d *deparser) jsonOutput(o *pg_query.JsonOutput) {
	if o == nil {
		return
	}
	if o.GetReturning() == nil {
		d.fail()
		return
	}
	d.write("RETURNING ")
	d.typeName(o.GetTypeName())
	d.writeByte(' ')
	d.jsonFormat(o.GetReturning().GetFormat())
}

// jsonAggTail writes the FILTER and OVER of a SQL/JSON aggregate, as
// deparseJsonObjectAgg and deparseJsonArrayAgg do.
func (d *deparser) jsonAggTail(c *pg_query.JsonAggConstructor) {
	d.jsonOutput(c.GetOutput())
	d.removeTrailingSpace()
	d.write(") ")
	if c.GetAggFilter() != nil {
		d.write("FILTER (WHERE ")
		d.expr(c.GetAggFilter(), ctxAExpr)
		d.write(") ")
	}
	if w := c.GetOver(); w != nil {
		d.write("OVER ")
		if w.GetName() != "" {
			d.write(w.GetName())
		} else {
			d.windowDef(w)
		}
	}
	d.removeTrailingSpace()
}

// jsonFuncNode deparses the SQL/JSON constructors and aggregates of
// func_expr.
func (d *deparser) jsonFuncNode(n *pg_query.Node) {
	switch v := n.GetNode().(type) {
	case *pg_query.Node_JsonObjectAgg:
		a := v.JsonObjectAgg
		if a.GetConstructor() == nil || a.GetArg() == nil {
			d.fail()
			return
		}
		d.write("JSON_OBJECTAGG(")
		d.jsonKeyValue(a.GetArg())
		if a.GetAbsentOnNull() {
			d.write("ABSENT ON NULL ")
		}
		if a.GetUnique() {
			d.write("WITH UNIQUE ")
		}
		d.jsonAggTail(a.GetConstructor())
	case *pg_query.Node_JsonArrayAgg:
		a := v.JsonArrayAgg
		if a.GetConstructor() == nil {
			d.fail()
			return
		}
		d.write("JSON_ARRAYAGG(")
		d.jsonValueExpr(a.GetArg())
		d.sortClause(a.GetConstructor().GetAggOrder())
		if !a.GetAbsentOnNull() {
			d.write("NULL ON NULL ")
		}
		d.jsonAggTail(a.GetConstructor())
	case *pg_query.Node_JsonObjectConstructor:
		c := v.JsonObjectConstructor
		d.write("JSON_OBJECT(")
		for i, e := range c.GetExprs() {
			if i > 0 {
				d.write(", ")
			}
			d.jsonKeyValue(e.GetJsonKeyValue())
			d.removeTrailingSpace()
		}
		d.writeByte(' ')
		if c.GetAbsentOnNull() {
			d.write("ABSENT ON NULL ")
		}
		if c.GetUnique() {
			d.write("WITH UNIQUE ")
		}
		d.jsonOutput(c.GetOutput())
		d.removeTrailingSpace()
		d.writeByte(')')
	case *pg_query.Node_JsonArrayConstructor:
		c := v.JsonArrayConstructor
		d.write("JSON_ARRAY(")
		for i, e := range c.GetExprs() {
			if i > 0 {
				d.write(", ")
			}
			d.jsonValueExpr(e.GetJsonValueExpr())
			d.removeTrailingSpace()
		}
		d.writeByte(' ')
		if !c.GetAbsentOnNull() {
			d.write("NULL ON NULL ")
		}
		d.jsonOutput(c.GetOutput())
		d.removeTrailingSpace()
		d.writeByte(')')
	case *pg_query.Node_JsonArrayQueryConstructor:
		q := v.JsonArrayQueryConstructor
		d.write("JSON_ARRAY(")
		d.selectStmt(q.GetQuery().GetSelectStmt(), ctxNone)
		d.jsonFormat(q.GetFormat())
		d.jsonOutput(q.GetOutput())
		d.removeTrailingSpace()
		d.writeByte(')')
	default:
		d.fail()
	}
}

// jsonExprNode deparses the SQL/JSON nodes that are a_expr of their own in
// deparseExpr: JSON(), JSON_SCALAR, JSON_SERIALIZE and the query functions.
func (d *deparser) jsonExprNode(n *pg_query.Node) {
	switch v := n.GetNode().(type) {
	case *pg_query.Node_JsonParseExpr:
		d.write("JSON(")
		d.jsonValueExpr(v.JsonParseExpr.GetExpr())
		if v.JsonParseExpr.GetUniqueKeys() {
			d.write(" WITH UNIQUE KEYS")
		}
		d.write(")")
	case *pg_query.Node_JsonScalarExpr:
		d.write("JSON_SCALAR(")
		d.expr(v.JsonScalarExpr.GetExpr(), ctxAExpr)
		d.write(")")
	case *pg_query.Node_JsonSerializeExpr:
		d.write("JSON_SERIALIZE(")
		d.jsonValueExpr(v.JsonSerializeExpr.GetExpr())
		d.jsonOutput(v.JsonSerializeExpr.GetOutput())
		d.write(")")
	case *pg_query.Node_JsonFuncExpr:
		d.jsonFuncExpr(v.JsonFuncExpr)
	default:
		d.fail()
	}
}

// jsonPassing writes the PASSING list of JSON_TABLE and the query
// functions.
func (d *deparser) jsonPassing(list []*pg_query.Node) {
	if len(list) == 0 {
		return
	}
	d.write(" PASSING ")
	for i, n := range list {
		if i > 0 {
			d.write(", ")
		}
		a := n.GetJsonArgument()
		d.jsonValueExpr(a.GetVal())
		d.write(" AS ")
		d.write(quoteIdent(a.GetName()))
	}
}

// jsonQuotesBehavior writes the quotes, ON EMPTY and ON ERROR clauses, as
// deparseJsonQuotesClauseOpt, deparseJsonOnEmptyClauseOpt and
// deparseJsonOnErrorClauseOpt do.
func (d *deparser) jsonQuotesBehavior(q pg_query.JsonQuotes, onEmpty, onError *pg_query.JsonBehavior) {
	switch q {
	case pg_query.JsonQuotes_JS_QUOTES_KEEP:
		d.write(" KEEP QUOTES")
	case pg_query.JsonQuotes_JS_QUOTES_OMIT:
		d.write(" OMIT QUOTES")
	}
	if onEmpty != nil {
		d.writeByte(' ')
		d.jsonBehavior(onEmpty)
		d.write(" ON EMPTY")
	}
	if onError != nil {
		d.writeByte(' ')
		d.jsonBehavior(onError)
		d.write(" ON ERROR")
	}
}

// jsonFuncExpr is deparseJsonFuncExpr.
func (d *deparser) jsonFuncExpr(f *pg_query.JsonFuncExpr) {
	switch f.GetOp() {
	case pg_query.JsonExprOp_JSON_EXISTS_OP:
		d.write("JSON_EXISTS(")
	case pg_query.JsonExprOp_JSON_QUERY_OP:
		d.write("JSON_QUERY(")
	case pg_query.JsonExprOp_JSON_VALUE_OP:
		d.write("JSON_VALUE(")
	case pg_query.JsonExprOp_JSON_TABLE_OP:
		d.write("JSON_TABLE(")
	}
	d.jsonValueExpr(f.GetContextItem())
	d.write(", ")
	d.expr(f.GetPathspec(), ctxAExpr)
	d.jsonPassing(f.GetPassing())
	if f.GetOutput() != nil {
		d.writeByte(' ')
		d.jsonOutput(f.GetOutput())
	}
	switch f.GetWrapper() {
	case pg_query.JsonWrapper_JSW_NONE:
		d.write(" WITHOUT WRAPPER")
	case pg_query.JsonWrapper_JSW_CONDITIONAL:
		d.write(" WITH CONDITIONAL WRAPPER")
	case pg_query.JsonWrapper_JSW_UNCONDITIONAL:
		d.write(" WITH UNCONDITIONAL WRAPPER")
	}
	d.jsonQuotesBehavior(f.GetQuotes(), f.GetOnEmpty(), f.GetOnError())
	d.writeByte(')')
}

// jsonBehavior is deparseJsonBehavior.
func (d *deparser) jsonBehavior(b *pg_query.JsonBehavior) {
	switch b.GetBtype() {
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_NULL:
		d.write("NULL")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_ERROR:
		d.write("ERROR")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_EMPTY:
		d.write("EMPTY")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_TRUE:
		d.write("TRUE")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_FALSE:
		d.write("FALSE")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_EMPTY_ARRAY:
		d.write("EMPTY ARRAY")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_EMPTY_OBJECT:
		d.write("EMPTY OBJECT")
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_DEFAULT:
		d.write("DEFAULT ")
		d.expr(b.GetExpr(), ctxAExpr)
	case pg_query.JsonBehaviorType_JSON_BEHAVIOR_UNKNOWN:
		d.write("UNKNOWN")
	}
}

// jsonTablePathSpec is deparseJsonTablePathSpec.
func (d *deparser) jsonTablePathSpec(p *pg_query.JsonTablePathSpec) {
	d.stringLiteral(p.GetString_().GetAConst().GetSval().GetSval())
	if p.GetName() != "" {
		d.write(" AS ")
		d.write(quoteIdent(p.GetName()))
	}
}

// jsonTableColumns is deparseJsonTableColumns.
func (d *deparser) jsonTableColumns(cols []*pg_query.Node) {
	if !d.enter() {
		d.leave()
		return
	}
	defer d.leave()
	d.write(" COLUMNS (")
	for i, n := range cols {
		if i > 0 {
			d.write(", ")
		}
		d.jsonTableColumn(n.GetJsonTableColumn())
	}
	d.writeByte(')')
}

// jsonTableColumn is deparseJsonTableColumn.
func (d *deparser) jsonTableColumn(c *pg_query.JsonTableColumn) {
	if c.GetColtype() == pg_query.JsonTableColumnType_JTC_NESTED {
		d.write("NESTED PATH ")
		d.jsonTablePathSpec(c.GetPathspec())
		d.jsonTableColumns(c.GetColumns())
		return
	}
	d.write(quoteIdent(c.GetName()))
	d.writeByte(' ')
	switch c.GetColtype() {
	case pg_query.JsonTableColumnType_JTC_FOR_ORDINALITY:
		d.write(" FOR ORDINALITY")
	case pg_query.JsonTableColumnType_JTC_EXISTS, pg_query.JsonTableColumnType_JTC_FORMATTED, pg_query.JsonTableColumnType_JTC_REGULAR:
		d.typeName(c.GetTypeName())
		if c.GetColtype() == pg_query.JsonTableColumnType_JTC_EXISTS {
			d.write(" EXISTS ")
		} else {
			d.writeByte(' ')
		}
		d.jsonFormat(c.GetFormat())
		if c.GetPathspec() != nil {
			d.write("PATH ")
			d.jsonTablePathSpec(c.GetPathspec())
		}
	}
	switch c.GetWrapper() {
	case pg_query.JsonWrapper_JSW_NONE:
		if c.GetColtype() == pg_query.JsonTableColumnType_JTC_REGULAR || c.GetColtype() == pg_query.JsonTableColumnType_JTC_FORMATTED {
			d.write(" WITHOUT WRAPPER")
		}
	case pg_query.JsonWrapper_JSW_CONDITIONAL:
		d.write(" WITH CONDITIONAL WRAPPER")
	case pg_query.JsonWrapper_JSW_UNCONDITIONAL:
		d.write(" WITH UNCONDITIONAL WRAPPER")
	}
	d.jsonQuotesBehavior(c.GetQuotes(), c.GetOnEmpty(), c.GetOnError())
}

// jsonTable is deparseJsonTable, JSON_TABLE in FROM.
func (d *deparser) jsonTable(t *pg_query.JsonTable) {
	d.write("JSON_TABLE(")
	d.jsonValueExpr(t.GetContextItem())
	d.write(", ")
	d.jsonTablePathSpec(t.GetPathspec())
	d.jsonPassing(t.GetPassing())
	d.jsonTableColumns(t.GetColumns())
	if t.GetOnError() != nil {
		d.jsonBehavior(t.GetOnError())
		d.write(" ON ERROR")
	}
	d.writeByte(')')
	if t.GetAlias() != nil {
		d.writeByte(' ')
		d.alias(t.GetAlias())
	}
}

// cteSearchCycle is deparseCTESearchClause and deparseCTECycleClause.
func (d *deparser) cteSearchCycle(cte *pg_query.CommonTableExpr) {
	if s := cte.GetSearchClause(); s != nil {
		d.write(" SEARCH ")
		if s.GetSearchBreadthFirst() {
			d.write("BREADTH ")
		} else {
			d.write("DEPTH ")
		}
		d.write("FIRST BY ")
		d.columnList(s.GetSearchColList())
		d.write(" SET ")
		d.write(quoteIdent(s.GetSearchSeqColumn()))
	}
	if c := cte.GetCycleClause(); c != nil {
		d.write(" CYCLE ")
		d.columnList(c.GetCycleColList())
		d.write(" SET ")
		d.write(quoteIdent(c.GetCycleMarkColumn()))
		if c.GetCycleMarkValue() != nil {
			d.write(" TO ")
			d.aexprConst(c.GetCycleMarkValue())
		}
		if c.GetCycleMarkDefault() != nil {
			d.write(" DEFAULT ")
			d.aexprConst(c.GetCycleMarkDefault())
		}
		d.write(" USING ")
		d.write(quoteIdent(c.GetCyclePathColumn()))
	}
}

// columnList is deparseColumnList.
func (d *deparser) columnList(cols []*pg_query.Node) {
	for i, n := range cols {
		if i > 0 {
			d.write(", ")
		}
		d.write(quoteIdent(n.GetString_().GetSval()))
	}
}

// aexprConst is deparseAexprConst.
func (d *deparser) aexprConst(n *pg_query.Node) {
	switch v := n.GetNode().(type) {
	case *pg_query.Node_AConst:
		d.aConst(v.AConst)
	case *pg_query.Node_TypeCast:
		d.typeCast(v.TypeCast, ctxNone)
	default:
		d.fail()
	}
}
