package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The XML functions of func_expr_common_subexpr and XMLTABLE in FROM, built
// as gram.y builds them: XmlExpr nodes (makeXmlExpr), XmlSerialize, a
// FuncCall for XMLEXISTS and a RangeTableFunc for XMLTABLE.

// xmlFunc parses the XML function at the current keyword, which a "("
// follows. ok is false for a keyword that is not one of them.
func (g *gram) xmlFunc() (n pgast.Node, ok bool, err error) {
	t := g.peek()
	switch t.str {
	case "xmlelement":
		n, err = g.xmlElement()
	case "xmlforest":
		g.i += 2
		x := &pgast.XmlExpr{Op: pgast.IsXMLForest, Xmloption: pgast.XMLOptionDocument, Location: loc(t)}
		if x.NamedArgs, err = g.xmlAttributeList(); err == nil {
			err = g.expectSelf(")")
		}
		n = x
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
		var doc, arg pgast.Node
		if doc, err = g.cExpr(); err == nil {
			if arg, err = g.xmlExistsArgument(); err == nil {
				err = g.expectSelf(")")
			}
		}
		// xmlexists(A PASSING B) is the function xmlexists(A, B).
		n = makeFuncCall(systemFuncName("xmlexists"), []pgast.Node{doc, arg},
			pgast.CoerceSQLSyntax, loc(t))
	default:
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	return n, true, nil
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
func (g *gram) xmlElement() (pgast.Node, error) {
	t := g.next()
	g.next() // (
	x := &pgast.XmlExpr{Op: pgast.IsXMLElement, Xmloption: pgast.XMLOptionDocument, Location: loc(t)}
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
				return x, g.expectSelf(")")
			}
		}
		if x.Args, err = g.exprList(); err != nil {
			return nil, err
		}
	}
	return x, g.expectSelf(")")
}

// xmlAttributeList parses xml_attribute_list: a_expr [AS ColLabel], ...
func (g *gram) xmlAttributeList() ([]pgast.Node, error) {
	var list []pgast.Node
	for {
		start := g.peek()
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		rt := &pgast.ResTarget{Val: e, Location: loc(start)}
		if g.accept("as") {
			if rt.Name, err = g.colLabel(); err != nil {
				return nil, err
			}
		}
		list = append(list, rt)
		if !g.acceptSelf(",") {
			return list, nil
		}
	}
}

// documentOrContent parses document_or_content.
func (g *gram) documentOrContent() (pgast.XmlOptionType, error) {
	switch {
	case g.accept("document"):
		return pgast.XMLOptionDocument, nil
	case g.accept("content"):
		return pgast.XMLOptionContent, nil
	}
	return 0, g.syntaxError()
}

// xmlParse parses XMLPARSE '(' document_or_content a_expr
// [PRESERVE | STRIP WHITESPACE] ')'.
func (g *gram) xmlParse() (pgast.Node, error) {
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
	x := &pgast.XmlExpr{Op: pgast.IsXMLParse, Args: []pgast.Node{e, makeAConst(preserve, -1)},
		Xmloption: opt, Location: loc(t)}
	return x, g.expectSelf(")")
}

// xmlPI parses XMLPI '(' NAME ColLabel [',' a_expr] ')'.
func (g *gram) xmlPI() (pgast.Node, error) {
	t := g.next()
	g.next() // (
	x := &pgast.XmlExpr{Op: pgast.IsXMLPI, Xmloption: pgast.XMLOptionDocument, Location: loc(t)}
	var err error
	if x.Name, err = g.xmlName(); err != nil {
		return nil, err
	}
	if g.acceptSelf(",") {
		e, err := g.aExpr()
		if err != nil {
			return nil, err
		}
		x.Args = []pgast.Node{e}
	}
	return x, g.expectSelf(")")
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
func (g *gram) xmlRoot() (pgast.Node, error) {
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
	var version pgast.Node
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
	x := &pgast.XmlExpr{Op: pgast.IsXMLRoot, Args: []pgast.Node{doc, version, makeAConst(standalone, -1)},
		Xmloption: pgast.XMLOptionDocument, Location: loc(t)}
	return x, g.expectSelf(")")
}

// xmlSerialize parses XMLSERIALIZE '(' document_or_content a_expr AS
// SimpleTypename [INDENT | NO INDENT] ')'.
func (g *gram) xmlSerialize() (pgast.Node, error) {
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
	xs := &pgast.XmlSerialize{Xmloption: opt, Expr: e, TypeName: tn, Indent: indent, Location: loc(t)}
	return xs, g.expectSelf(")")
}

// xmlExistsArgument parses xmlexists_argument: PASSING [BY REF | BY VALUE]
// c_expr [BY REF | BY VALUE].
func (g *gram) xmlExistsArgument() (pgast.Node, error) {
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
func (g *gram) xmlTable(lateral bool) (pgast.Node, error) {
	t := g.next()
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	rtf := &pgast.RangeTableFunc{Lateral: lateral, Location: loc(t)}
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
	return rtf, nil
}

// xmlNamespace parses xml_namespace_el: b_expr AS ColLabel, or DEFAULT
// b_expr.
func (g *gram) xmlNamespace() (pgast.Node, error) {
	start := g.peek()
	rt := &pgast.ResTarget{Location: loc(start)}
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
	return rt, nil
}

// xmlTableColumn parses xmltable_column_el: ColId FOR ORDINALITY, or ColId
// Typename with options, which the action checks after reading them all.
func (g *gram) xmlTableColumn() (pgast.Node, error) {
	name := g.peek()
	if _, err := g.colID(); err != nil {
		return nil, err
	}
	col := &pgast.RangeTableFuncCol{Colname: name.str, Location: loc(name)}
	node := col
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
