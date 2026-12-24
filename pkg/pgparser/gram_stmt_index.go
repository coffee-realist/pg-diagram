package pgparser

import pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"

// CREATE INDEX, CREATE VIEW and CREATE MATERIALIZED VIEW.

// defaultIndexType is DEFAULT_INDEX_TYPE, the access method of an index or
// exclusion constraint without USING.
const defaultIndexType = "btree"

// createIndex parses CREATE [UNIQUE] INDEX.
func (g *gram) createIndex() (*pg_query.Node, error) {
	is := &pg_query.IndexStmt{Unique: g.accept("unique"), AccessMethod: defaultIndexType}
	g.next() // INDEX
	is.Concurrent = g.accept("concurrently")
	var err error
	if is.IfNotExists, err = g.ifNotExists(); err != nil {
		return nil, err
	}
	if is.IfNotExists {
		if is.Idxname, err = g.colID(); err != nil {
			return nil, err
		}
	} else if isColID(g.peek()) {
		is.Idxname = g.next().str
	}
	if err := g.expect("on"); err != nil {
		return nil, err
	}
	if is.Relation, err = g.relationExpr(); err != nil {
		return nil, err
	}
	if g.accept("using") {
		if is.AccessMethod, err = g.colID(); err != nil {
			return nil, err
		}
	}
	if is.IndexParams, err = g.indexElems(); err != nil {
		return nil, err
	}
	if g.accept("include") {
		if is.IndexIncludingParams, err = g.indexElems(); err != nil {
			return nil, err
		}
	}
	if is.NullsNotDistinct, err = g.optNullsNotDistinct(); err != nil {
		return nil, err
	}
	if g.accept("with") {
		if is.Options, err = g.reloptions(); err != nil {
			return nil, err
		}
	}
	if is.TableSpace, err = g.optTableSpace(); err != nil {
		return nil, err
	}
	if g.accept("where") {
		if is.WhereClause, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_IndexStmt{IndexStmt: is}}, nil
}

// relationExpr parses relation_expr: qualified_name [*], ONLY
// qualified_name or ONLY (qualified_name).
func (g *gram) relationExpr() (*pg_query.RangeVar, error) {
	if !g.accept("only") {
		rv, err := g.qualifiedName()
		if err != nil {
			return nil, err
		}
		g.acceptSelf("*")
		return rv, nil
	}
	paren := g.acceptSelf("(")
	rv, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	rv.Inh = false
	if paren {
		return rv, g.expectSelf(")")
	}
	return rv, nil
}

// indexElems parses '(' index_elem, ... ')'.
func (g *gram) indexElems() ([]*pg_query.Node, error) {
	if err := g.expectSelf("("); err != nil {
		return nil, err
	}
	var out []*pg_query.Node
	for {
		el, err := g.indexElem()
		if err != nil {
			return nil, err
		}
		out = append(out, el)
		if !g.acceptSelf(",") {
			break
		}
	}
	return out, g.expectSelf(")")
}

// indexElem parses index_elem: a column, function call or parenthesized
// expression with COLLATE, an operator class with options, ASC or DESC
// and NULLS FIRST or LAST.
func (g *gram) indexElem() (*pg_query.Node, error) {
	start := g.peek()
	el := &pg_query.IndexElem{
		Ordering:      pg_query.SortByDir_SORTBY_DEFAULT,
		NullsOrdering: pg_query.SortByNulls_SORTBY_NULLS_DEFAULT,
	}
	var err error
	if el.Expr, el.Name, err = g.elemKey(); err != nil {
		return nil, err
	}
	if el.Collation = unwrapCollate(&el.Expr, start); el.Collation == nil {
		if el.Collation, err = g.optCollate(); err != nil {
			return nil, err
		}
	}
	// NULLS FIRST and NULLS LAST are not an operator class named nulls.
	if isColID(g.peek()) && (!g.is("nulls") || !g.isAt(1, "first") && !g.isAt(1, "last")) {
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		el.Opclass = strNodes(names)
		if g.isSelf("(") {
			if el.Opclassopts, err = g.reloptions(); err != nil {
				return nil, err
			}
		}
	}
	switch {
	case g.accept("asc"):
		el.Ordering = pg_query.SortByDir_SORTBY_ASC
	case g.accept("desc"):
		el.Ordering = pg_query.SortByDir_SORTBY_DESC
	}
	// NULLS before anything but FIRST or LAST is another token to
	// PostgreSQL's lexer (NULLS_P, not NULLS_LA): the error is at NULLS.
	switch {
	case g.acceptSeq("nulls", "first"):
		el.NullsOrdering = pg_query.SortByNulls_SORTBY_NULLS_FIRST
	case g.acceptSeq("nulls", "last"):
		el.NullsOrdering = pg_query.SortByNulls_SORTBY_NULLS_LAST
	}
	return &pg_query.Node{Node: &pg_query.Node_IndexElem{IndexElem: el}}, nil
}

// createView parses [RECURSIVE] VIEW name [(columns)] [WITH (options)] AS
// query [WITH [CASCADED | LOCAL] CHECK OPTION] after CREATE [OR REPLACE]
// OptTemp.
func (g *gram) createView(replace bool, persistence string) (*pg_query.Node, error) {
	recursive := g.accept("recursive")
	if err := g.expect("view"); err != nil {
		return nil, err
	}
	vs := &pg_query.ViewStmt{Replace: replace, WithCheckOption: pg_query.ViewCheckOption_NO_CHECK_OPTION}
	var err error
	if vs.View, err = g.qualifiedName(); err != nil {
		return nil, err
	}
	vs.View.Relpersistence = persistence
	if recursive {
		vs.Aliases, err = g.columnList()
	} else {
		vs.Aliases, err = g.optColumnList()
	}
	if err != nil {
		return nil, err
	}
	if g.accept("with") {
		if vs.Options, err = g.reloptions(); err != nil {
			return nil, err
		}
	}
	if err := g.expect("as"); err != nil {
		return nil, err
	}
	if vs.Query, err = g.selectStmt(); err != nil {
		return nil, err
	}
	check := g.peek()
	if _, err := g.phrase(words("with check option", "with cascaded check option", "with local check option")...); err != nil {
		return nil, err
	}
	switch {
	case g.acceptSeq("with", "check", "option"), g.acceptSeq("with", "cascaded", "check", "option"):
		vs.WithCheckOption = pg_query.ViewCheckOption_CASCADED_CHECK_OPTION
	case g.acceptSeq("with", "local", "check", "option"):
		vs.WithCheckOption = pg_query.ViewCheckOption_LOCAL_CHECK_OPTION
	}
	if recursive {
		if vs.WithCheckOption != pg_query.ViewCheckOption_NO_CHECK_OPTION {
			return nil, g.errorAt(check, "WITH CHECK OPTION not supported on recursive views")
		}
		vs.Query = recursiveViewSelect(vs.View.GetRelname(), vs.Aliases, vs.Query)
	}
	return &pg_query.Node{Node: &pg_query.Node_ViewStmt{ViewStmt: vs}}, nil
}

// recursiveViewSelect is makeRecursiveViewSelect: a recursive view is
// WITH RECURSIVE name (columns) AS (query) SELECT columns FROM name.
func recursiveViewSelect(name string, aliases []*pg_query.Node, query *pg_query.Node) *pg_query.Node {
	cte := &pg_query.CommonTableExpr{
		Ctename:         name,
		Aliascolnames:   aliases,
		Ctematerialized: pg_query.CTEMaterialize_CTEMaterializeDefault,
		Ctequery:        query,
		Location:        -1,
	}
	sel := &pg_query.SelectStmt{
		WithClause: &pg_query.WithClause{
			Ctes:      []*pg_query.Node{{Node: &pg_query.Node_CommonTableExpr{CommonTableExpr: cte}}},
			Recursive: true,
			Location:  -1,
		},
		FromClause:  []*pg_query.Node{rangeVarNode(&pg_query.RangeVar{Relname: name, Inh: true, Relpersistence: "p", Location: -1})},
		LimitOption: pg_query.LimitOption_LIMIT_OPTION_DEFAULT,
		Op:          pg_query.SetOperation_SETOP_NONE,
	}
	for _, a := range aliases {
		col := pg_query.MakeColumnRefNode([]*pg_query.Node{pg_query.MakeStrNode(a.GetString_().GetSval())}, -1)
		sel.TargetList = append(sel.TargetList, pg_query.MakeResTargetNodeWithVal(col, -1))
	}
	return &pg_query.Node{Node: &pg_query.Node_SelectStmt{SelectStmt: sel}}
}

// createMatView parses MATERIALIZED VIEW [IF NOT EXISTS] name [(columns)]
// [USING method] [WITH (options)] [TABLESPACE ts] AS query [WITH [NO]
// DATA] after CREATE [UNLOGGED].
func (g *gram) createMatView(persistence string) (*pg_query.Node, error) {
	if err := g.expect("materialized", "view"); err != nil {
		return nil, err
	}
	ifNotExists, err := g.ifNotExists()
	if err != nil {
		return nil, err
	}
	rel, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	rel.Relpersistence = persistence
	into := &pg_query.IntoClause{Rel: rel, OnCommit: pg_query.OnCommitAction_ONCOMMIT_NOOP}
	if into.ColNames, err = g.optColumnList(); err != nil {
		return nil, err
	}
	if g.accept("using") {
		if into.AccessMethod, err = g.colID(); err != nil {
			return nil, err
		}
	}
	if g.accept("with") {
		if into.Options, err = g.reloptions(); err != nil {
			return nil, err
		}
	}
	if into.TableSpaceName, err = g.optTableSpace(); err != nil {
		return nil, err
	}
	return g.createAsQuery(into, pg_query.ObjectType_OBJECT_MATVIEW, ifNotExists)
}
