package pgparser

import "github.com/coffee-realist/pg-diagram/pkg/pgast"

// The printers of the SQL/XML and SQL/JSON constructs. expr routes each
// node kind here (otherExpr in print_expr.go) and funcCall routes the
// XMLEXISTS call; until they are written they fail. They are classified
// as clsOther in the parenthesisation model (classOf), which no operand
// position wraps.

// xmlExpr prints XMLELEMENT, XMLFOREST, XMLPARSE, XMLPI, XMLROOT,
// XMLCONCAT and IS DOCUMENT.
func (p *printer) xmlExpr(n *pgast.XmlExpr) { p.failNode(n) }

// xmlSerialize prints XMLSERIALIZE(...).
func (p *printer) xmlSerialize(n *pgast.XmlSerialize) { p.failNode(n) }

// xmlExists prints XMLEXISTS(...), the pg_catalog.xmlexists call in SQL
// syntax.
func (p *printer) xmlExists(fc *pgast.FuncCall) { p.failNode(fc) }

// jsonObjectConstructor prints JSON_OBJECT(...).
func (p *printer) jsonObjectConstructor(n *pgast.JsonObjectConstructor) { p.failNode(n) }

// jsonArrayConstructor prints JSON_ARRAY(values).
func (p *printer) jsonArrayConstructor(n *pgast.JsonArrayConstructor) { p.failNode(n) }

// jsonArrayQueryConstructor prints JSON_ARRAY(query).
func (p *printer) jsonArrayQueryConstructor(n *pgast.JsonArrayQueryConstructor) { p.failNode(n) }

// jsonObjectAgg prints JSON_OBJECTAGG(...).
func (p *printer) jsonObjectAgg(n *pgast.JsonObjectAgg) { p.failNode(n) }

// jsonArrayAgg prints JSON_ARRAYAGG(...).
func (p *printer) jsonArrayAgg(n *pgast.JsonArrayAgg) { p.failNode(n) }

// jsonParseExpr prints JSON(...).
func (p *printer) jsonParseExpr(n *pgast.JsonParseExpr) { p.failNode(n) }

// jsonScalarExpr prints JSON_SCALAR(...).
func (p *printer) jsonScalarExpr(n *pgast.JsonScalarExpr) { p.failNode(n) }

// jsonSerializeExpr prints JSON_SERIALIZE(...).
func (p *printer) jsonSerializeExpr(n *pgast.JsonSerializeExpr) { p.failNode(n) }

// jsonFuncExpr prints JSON_EXISTS, JSON_QUERY and JSON_VALUE.
func (p *printer) jsonFuncExpr(n *pgast.JsonFuncExpr) { p.failNode(n) }

// jsonIsPredicate prints expr IS [NOT] JSON [VALUE | ARRAY | OBJECT |
// SCALAR] [WITH | WITHOUT UNIQUE KEYS].
func (p *printer) jsonIsPredicate(n *pgast.JsonIsPredicate) { p.failNode(n) }

// jsonTable prints JSON_TABLE(...), a FROM item; the FROM printer of
// print_select.go routes it here.
func (p *printer) jsonTable(n *pgast.JsonTable) { p.failNode(n) }

// xmlTable prints XMLTABLE(...), a FROM item; the FROM printer of
// print_select.go routes it here.
func (p *printer) xmlTable(n *pgast.RangeTableFunc) { p.failNode(n) }
