package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The XML functions of func_expr_common_subexpr and XMLTABLE in FROM, built
// as gram.y builds them: XmlExpr nodes (makeXmlExpr), XmlSerialize, a
// FuncCall for XMLEXISTS and a RangeTableFunc for XMLTABLE.

// xmlFunc parses the XML function at the current keyword, which a "("
// follows. ok is false for a keyword that is not one of them.
func (g *gram) xmlFunc() (n *pg_query.Node, ok bool, err error) {
	t := g.peek()
	switch t.str {
	case "xmlelement":
		n, err = g.xmlElement()
	case "xmlforest":
		g.i += 2
		x := &pg_query.XmlExpr{Op: pg_query.XmlExprOp_IS_XMLFOREST, Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t)}
		if x.NamedArgs, err = g.xmlAttributeList(); err == nil {
			err = g.expectSelf(")")
		}
		n = xmlNode(x)
	case "xmlparse":
		n, err = g.xmlParse()
	case "xmlpi":
		n, err = g.xmlPI()
	case "xmlroot":
		n, err = g.xmlRoot()
	case "xmlserialize":
		n, err = g.xmlSerialize()
	case "xmlexists":
		g.i += 2
		var doc, arg *pg_query.Node
		if doc, err = g.cExpr(); err == nil {
			if arg, err = g.xmlExistsArgument(); err == nil {
				err = g.expectSelf(")")
			}
		}
		// xmlexists(A PASSING B) is the function xmlexists(A, B).
		n = funcCallNode(makeFuncCall(systemFuncName("xmlexists"), []*pg_query.Node{doc, arg},
			pg_query.CoercionForm_COERCE_SQL_SYNTAX, loc(t)))
	default:
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	return n, true, nil
}

func xmlNode(x *pg_query.XmlExpr) *pg_query.Node {
	return &pg_query.Node{Node: &pg_query.Node_XmlExpr{XmlExpr: x}}
}

// xmlName parses NAME_P ColLabel, the element or target name of XMLELEMENT
// and XMLPI.
func (g *gram) xmlName() (string, error) {
	if err := g.expect("name"); err != nil {
		return "", err
	}
	return g.colLabel()
}

// xmlElement parses XMLELEMENT '(' NAME ColLabel [',' xml_attributes]
// [',' expr_list] ')'.
func (g *gram) xmlElement() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	x := &pg_query.XmlExpr{Op: pg_query.XmlExprOp_IS_XMLELEMENT, Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t)}
	var err error
	if x.Name, err = g.xmlName(); err != nil {
		return nil, err
	}
	if g.acceptSelf(",") {
		// XMLATTRIBUTES is a col_name_keyword: without "(" it is a column.
		if g.is("xmlattributes") && g.isSelfNext("(") {
			g.next()
			if err := g.expectSelf("("); err != nil {
				return nil, err
			}
			if x.NamedArgs, err = g.xmlAttributeList(); err != nil {
				return nil, err
			}
			if err := g.expectSelf(")"); err != nil {
				return nil, err
			}
			if !g.acceptSelf(",") {
				return xmlNode(x), g.expectSelf(")")
			}
		}
		if x.Args, err = g.exprList(); err != nil {
			return nil, err
		}
	}
	return xmlNode(x), g.expectSelf(")")
}

// xmlAttributeList parses xml_attribute_list: a_expr [AS ColLabel], ...
func (g *gram) xmlAttributeList() ([]*pg_query.Node, error) {
	var list []*pg_query.Node
	for {
		start := g.peek()
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		rt := &pg_query.ResTarget{Val: e, Location: loc(start)}
		if g.accept("as") {
			if rt.Name, err = g.colLabel(); err != nil {
				return nil, err
			}
		}
		list = append(list, &pg_query.Node{Node: &pg_query.Node_ResTarget{ResTarget: rt}})
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// documentOrContent parses document_or_content.
func (g *gram) documentOrContent() (pg_query.XmlOptionType, error) {
	switch {
	case g.accept("document"):
		return pg_query.XmlOptionType_XMLOPTION_DOCUMENT, nil
	case g.accept("content"):
		return pg_query.XmlOptionType_XMLOPTION_CONTENT, nil
	}
	return 0, g.syntaxError()
}

// xmlParse parses XMLPARSE '(' document_or_content a_expr
// [PRESERVE | STRIP WHITESPACE] ')'.
func (g *gram) xmlParse() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	opt, err := g.documentOrContent()
	if err != nil {
		return nil, err
	}
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	preserve := false
	switch {
	case g.accept("preserve"):
		preserve = true
		err = g.expect("whitespace")
	case g.accept("strip"):
		err = g.expect("whitespace")
	}
	if err != nil {
		return nil, err
	}
	x := &pg_query.XmlExpr{Op: pg_query.XmlExprOp_IS_XMLPARSE, Args: []*pg_query.Node{e, makeAConst(preserve, -1)},
		Xmloption: opt, Location: loc(t)}
	return xmlNode(x), g.expectSelf(")")
}

// xmlPI parses XMLPI '(' NAME ColLabel [',' a_expr] ')'.
func (g *gram) xmlPI() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	x := &pg_query.XmlExpr{Op: pg_query.XmlExprOp_IS_XMLPI, Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t)}
	var err error
	if x.Name, err = g.xmlName(); err != nil {
		return nil, err
	}
	if g.acceptSelf(",") {
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		x.Args = []*pg_query.Node{e}
	}
	return xmlNode(x), g.expectSelf(")")
}

// Values of XmlStandaloneType (primnodes.h) that XMLROOT stores.
const (
	xmlStandaloneYes = iota
	xmlStandaloneNo
	xmlStandaloneNoValue
	xmlStandaloneOmitted
)

// xmlRoot parses XMLROOT '(' a_expr ',' VERSION (a_expr | NO VALUE)
// [',' STANDALONE (YES | NO | NO VALUE)] ')'.
func (g *gram) xmlRoot() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	doc, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	if err := g.expectSelf(","); err != nil {
		return nil, err
	}
	if err := g.expect("version"); err != nil {
		return nil, err
	}
	var version *pg_query.Node
	// NO is an unreserved word: only VALUE after it makes it NO VALUE.
	if g.is("no") && g.isAt(1, "value") {
		g.i += 2
		version = makeAConst(nil, -1)
	} else if version, err = g.aExpr(); err != nil {
		return nil, err
	}
	standalone := int64(xmlStandaloneOmitted)
	if g.acceptSelf(",") {
		if err := g.expect("standalone"); err != nil {
			return nil, err
		}
		switch {
		case g.accept("yes"):
			standalone = xmlStandaloneYes
		case g.accept("no"):
			standalone = xmlStandaloneNo
			if g.accept("value") {
				standalone = xmlStandaloneNoValue
			}
		default:
			return nil, g.syntaxError()
		}
	}
	x := &pg_query.XmlExpr{Op: pg_query.XmlExprOp_IS_XMLROOT, Args: []*pg_query.Node{doc, version, makeAConst(standalone, -1)},
		Xmloption: pg_query.XmlOptionType_XMLOPTION_DOCUMENT, Location: loc(t)}
	return xmlNode(x), g.expectSelf(")")
}

// xmlSerialize parses XMLSERIALIZE '(' document_or_content a_expr AS
// SimpleTypename [INDENT | NO INDENT] ')'.
func (g *gram) xmlSerialize() (*pg_query.Node, error) {
	t := g.next()
	g.next() // (
	opt, err := g.documentOrContent()
	if err != nil {
		return nil, err
	}
	e, err := g.aExpr()
	if err != nil {
		return nil, err
	}
	if err := g.expect("as"); err != nil {
		return nil, err
	}
	tn, err := g.simpleTypeName()
	if err != nil {
		return nil, err
	}
	indent := g.accept("indent")
	if !indent && g.accept("no") {
		if err := g.expect("indent"); err != nil {
			return nil, err
		}
	}
	xs := &pg_query.XmlSerialize{Xmloption: opt, Expr: e, TypeName: tn, Indent: indent, Location: loc(t)}
	return &pg_query.Node{Node: &pg_query.Node_XmlSerialize{XmlSerialize: xs}}, g.expectSelf(")")
}

// xmlExistsArgument parses xmlexists_argument: PASSING [BY REF | BY VALUE]
// c_expr [BY REF | BY VALUE].
func (g *gram) xmlExistsArgument() (*pg_query.Node, error) {
	if err := g.expect("passing"); err != nil {
		return nil, err
	}
	// BY is unreserved: before the c_expr only BY REF or BY VALUE is the
	// passing mechanism, another BY is a column name.
	if g.is("by") && (g.isAt(1, "ref") || g.isAt(1, "value")) {
		g.i += 2
	}
	e, err := g.cExpr()
	if err != nil {
		return nil, err
	}
	return e, g.xmlPassingMech()
}

// xmlPassingMech parses an optional xml_passing_mech: BY REF or BY VALUE.
func (g *gram) xmlPassingMech() error {
	if !g.accept("by") {
		return nil
	}
	if g.accept("ref") || g.accept("value") {
		return nil
	}
	return g.syntaxError()
}

// xmlTable parses xmltable in FROM: XMLTABLE '(' [XMLNAMESPACES '('
// xml_namespace_list ')' ','] c_expr xmlexists_argument COLUMNS
// xmltable_column_list ')', with its alias.
func (g *gram) xmlTable(lateral bool) (*pg_query.Node, error) {
	t := g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	rtf := &pg_query.RangeTableFunc{Lateral: lateral, Location: loc(t)}
	if g.is("xmlnamespaces") {
		g.next()
		if err := g.expectSelf("("); err != nil {
			return nil, err
		}
		for {
			ns, err := g.xmlNamespace()
			if err != nil {
				return nil, err
			}
			rtf.Namespaces = append(rtf.Namespaces, ns)
			if !g.acceptSelf(",") {
				break
			}
		}
		if err := g.expectSelf(")"); err != nil {
			return nil, err
		}
		if err := g.expectSelf(","); err != nil {
			return nil, err
		}
	}
	var err error
	if rtf.Rowexpr, err = g.cExpr(); err != nil {
		return nil, err
	}
	if rtf.Docexpr, err = g.xmlExistsArgument(); err != nil {
		return nil, err
	}
	if err := g.expect("columns"); err != nil {
		return nil, err
	}
	for {
		col, err := g.xmlTableColumn()
		if err != nil {
			return nil, err
		}
		rtf.Columns = append(rtf.Columns, col)
		if !g.acceptSelf(",") {
			break
		}
	}
	if err := g.expectSelf(")"); err != nil {
		return nil, err
	}
	if rtf.Alias, _, err = g.aliasClause(false); err != nil {
		return nil, err
	}
	return &pg_query.Node{Node: &pg_query.Node_RangeTableFunc{RangeTableFunc: rtf}}, nil
}

// xmlNamespace parses xml_namespace_el: b_expr AS ColLabel, or DEFAULT
// b_expr.
func (g *gram) xmlNamespace() (*pg_query.Node, error) {
	start := g.peek()
	rt := &pg_query.ResTarget{Location: loc(start)}
	def := g.accept("default")
	var err error
	if rt.Val, err = g.bExpr(); err != nil {
		return nil, err
	}
	if !def {
		if err := g.expect("as"); err != nil {
			return nil, err
		}
		if rt.Name, err = g.colLabel(); err != nil {
			return nil, err
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_ResTarget{ResTarget: rt}}, nil
}

// xmlTableColumn parses xmltable_column_el: ColId FOR ORDINALITY, or ColId
// Typename with options, which the action checks after reading them all.
func (g *gram) xmlTableColumn() (*pg_query.Node, error) {
	name := g.peek()
	if _, err := g.colID(); err != nil {
		return nil, err
	}
	col := &pg_query.RangeTableFuncCol{Colname: name.str, Location: loc(name)}
	node := &pg_query.Node{Node: &pg_query.Node_RangeTableFuncCol{RangeTableFuncCol: col}}
	if g.accept("for") {
		col.ForOrdinality = true
		return node, g.expect("ordinality")
	}
	var err error
	if col.TypeName, err = g.typeName(); err != nil {
		return nil, err
	}
	// The options are DefElems in gram.y; the first misuse is reported
	// once the list has been read.
	var fail error
	nullSeen := false
	for {
		opt := g.peek()
		switch {
		case g.accept("default"):
			e, err := g.bExpr()
			if err != nil {
				return nil, err
			}
			if col.Coldefexpr != nil && fail == nil {
				fail = g.errorAt(opt, "only one DEFAULT value is allowed")
			}
			col.Coldefexpr = e
		case g.accept("path"):
			e, err := g.bExpr()
			if err != nil {
				return nil, err
			}
			if col.Colexpr != nil && fail == nil {
				fail = g.errorAt(opt, "only one PATH value per column is allowed")
			}
			col.Colexpr = e
		case g.is("not") || g.is("null"):
			notNull := g.accept("not")
			if err := g.expect("null"); err != nil {
				return nil, err
			}
			if nullSeen && fail == nil {
				fail = g.errorAt(opt, `conflicting or redundant NULL / NOT NULL declarations for column "`+col.Colname+`"`)
			}
			col.IsNotNull, nullSeen = notNull, true
		case opt.kind == tIdent && !unreservedKeywords[opt.str] || opt.kind == tQIdent:
			g.next()
			if _, err := g.bExpr(); err != nil {
				return nil, err
			}
			if opt.str == "__pg__is_not_null" {
				// The option's own action rejects the name NOT NULL uses.
				return nil, g.errorAt(opt, `option name "__pg__is_not_null" cannot be used in XMLTABLE`)
			}
			if fail == nil {
				fail = g.errorAt(opt, `unrecognized column option "`+opt.str+`"`)
			}
		default:
			return node, fail
		}
	}
}
