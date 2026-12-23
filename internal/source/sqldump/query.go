package sqldump

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"

	"pgdiagram/internal/schema"
)

// maxTreeDepth bounds the recursion over parse trees. The parser itself
// refuses much deeper nesting; this is a second fence for odd input.
const maxTreeDepth = 10000

// parserVersion is the parse tree version the deparser expects; the library
// exports it only as part of a parse result.
var parserVersion = sync.OnceValue(func() int32 {
	tree, err := pg_query.Parse("SELECT 1")
	if err != nil {
		return 0
	}
	return tree.GetVersion()
})

// deparseExpr prints an expression in PostgreSQL syntax by deparsing
// "SELECT <expr>" and cutting the keyword. It returns "" for nil or for an
// expression the deparser does not support.
func deparseExpr(n *pg_query.Node) string {
	if n == nil {
		return ""
	}
	sel := &pg_query.SelectStmt{
		TargetList:  []*pg_query.Node{pg_query.MakeResTargetNodeWithVal(n, 0)},
		Op:          pg_query.SetOperation_SETOP_NONE,
		LimitOption: pg_query.LimitOption_LIMIT_OPTION_DEFAULT,
	}
	tree := &pg_query.ParseResult{Version: parserVersion(), Stmts: []*pg_query.RawStmt{{
		Stmt: &pg_query.Node{Node: &pg_query.Node_SelectStmt{SelectStmt: sel}},
	}}}
	unqualifyPublicTypes(n.ProtoReflect(), 0)
	out, err := pg_query.Deparse(tree)
	if err != nil {
		return ""
	}
	out = strings.TrimPrefix(out, "SELECT ")
	// pg_dump qualifies sequence names; pg_get_expr does not for public.
	return strings.ReplaceAll(out, "nextval('public.", "nextval('")
}

// unqualifyPublicTypes drops the "public." qualifier of type names inside an
// expression, so casts print as format_type would: 'a'::order_status.
func unqualifyPublicTypes(m protoreflect.Message, depth int) {
	if depth > maxTreeDepth || !m.IsValid() {
		return
	}
	if tn, ok := m.Interface().(*pg_query.TypeName); ok {
		if names := tn.GetNames(); len(names) == 2 && names[0].GetString_().GetSval() == "public" {
			tn.Names = names[1:]
		}
		return
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.Message() == nil || fd.IsMap():
		case fd.IsList():
			list := v.List()
			for i := range list.Len() {
				unqualifyPublicTypes(list.Get(i).Message(), depth+1)
			}
		default:
			unqualifyPublicTypes(v.Message(), depth+1)
		}
		return true
	})
}

// dependencies collects every relation a view query reads: all RangeVar
// nodes anywhere in the tree (joins, subqueries, CTE bodies, sublinks),
// except references to CTE names in scope. The result is qualified, sorted
// and free of duplicates.
func (p *parser) dependencies(query *pg_query.Node) []schema.Name {
	set := map[schema.Name]struct{}{}
	p.walkDeps(query.ProtoReflect(), nil, set, 0)
	if len(set) == 0 {
		return nil
	}
	out := make([]schema.Name, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	slices.SortFunc(out, compareNames)
	return out
}

type withClauser interface {
	GetWithClause() *pg_query.WithClause
}

func (p *parser) walkDeps(m protoreflect.Message, ctes map[string]bool, set map[schema.Name]struct{}, depth int) {
	if depth > maxTreeDepth || !m.IsValid() {
		return
	}
	switch msg := m.Interface().(type) {
	case *pg_query.RangeVar:
		if msg.GetSchemaname() == "" && ctes[msg.GetRelname()] {
			return
		}
		set[p.refName(msg)] = struct{}{}
		return
	case withClauser:
		if wc := msg.GetWithClause(); wc != nil && len(wc.GetCtes()) > 0 {
			inner := make(map[string]bool, len(ctes)+len(wc.GetCtes()))
			for k := range ctes {
				inner[k] = true
			}
			for _, c := range wc.GetCtes() {
				if name := c.GetCommonTableExpr().GetCtename(); name != "" {
					inner[name] = true
				}
			}
			ctes = inner
		}
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Message() == nil || fd.IsMap() {
			return true
		}
		if fd.IsList() {
			list := v.List()
			for i := range list.Len() {
				p.walkDeps(list.Get(i).Message(), ctes, set, depth+1)
			}
			return true
		}
		p.walkDeps(v.Message(), ctes, set, depth+1)
		return true
	})
}

// scopeEntry is one relation visible in a FROM clause, with its columns
// when they are known.
type scopeEntry struct {
	alias   string
	aliased bool        // an alias hides the relation's own name
	name    schema.Name // zero for subqueries and CTEs
	rel     *schema.Relation
}

// viewColumns derives the output columns of a SELECT: names as PostgreSQL
// would choose them and, for plain column references and casts, types.
func (p *parser) viewColumns(sel *pg_query.SelectStmt) []schema.Column {
	return p.selectColumns(sel, nil, 0)
}

func (p *parser) selectColumns(sel *pg_query.SelectStmt, outer map[string]*schema.Relation, depth int) []schema.Column {
	cols := []schema.Column{}
	if sel == nil || depth > 100 {
		return cols
	}
	ctes := p.cteRelations(sel.GetWithClause(), outer, depth)
	// A set operation takes its column names and types from the left branch.
	for sel.GetOp() != pg_query.SetOperation_SETOP_NONE && sel.GetLarg() != nil {
		sel = sel.GetLarg()
		ctes = p.cteRelations(sel.GetWithClause(), ctes, depth)
	}
	if vl := sel.GetValuesLists(); len(vl) > 0 {
		for i := range vl[0].GetList().GetItems() {
			cols = append(cols, schema.Column{Name: "column" + strconv.Itoa(i+1)})
		}
		return cols
	}
	var scope []scopeEntry
	for _, f := range sel.GetFromClause() {
		scope = p.fromScope(scope, f, ctes, depth)
	}
	for _, t := range sel.GetTargetList() {
		rt := t.GetResTarget()
		if rt == nil {
			continue
		}
		if len(cols) >= maxColumns {
			break
		}
		if cr := rt.GetVal().GetColumnRef(); cr != nil && isStar(cr) {
			cols = append(cols, expandStar(cr, scope)...)
			continue
		}
		name := rt.GetName()
		if name == "" {
			name = figureColname(rt.GetVal())
		}
		cols = append(cols, schema.Column{Name: name, Type: p.exprType(rt.GetVal(), scope)})
	}
	return cols
}

// cteRelations computes the columns of the CTEs of a WITH clause, so that
// selects from a CTE can resolve column types too.
func (p *parser) cteRelations(wc *pg_query.WithClause, outer map[string]*schema.Relation, depth int) map[string]*schema.Relation {
	if wc == nil || len(wc.GetCtes()) == 0 {
		return outer
	}
	out := make(map[string]*schema.Relation, len(outer)+len(wc.GetCtes()))
	for k, v := range outer {
		out[k] = v
	}
	for _, c := range wc.GetCtes() {
		cte := c.GetCommonTableExpr()
		if cte == nil || cte.GetCtename() == "" {
			continue
		}
		r := &schema.Relation{Name: schema.Name{Name: cte.GetCtename()}}
		r.Columns = p.selectColumns(cte.GetCtequery().GetSelectStmt(), out, depth+1)
		for i, a := range strList(cte.GetAliascolnames()) {
			if i < len(r.Columns) {
				r.Columns[i].Name = a
			}
		}
		out[cte.GetCtename()] = r
	}
	return out
}

// fromScope appends the relations a FROM item makes visible.
func (p *parser) fromScope(scope []scopeEntry, n *pg_query.Node, ctes map[string]*schema.Relation, depth int) []scopeEntry {
	switch {
	case n.GetRangeVar() != nil:
		rv := n.GetRangeVar()
		e := scopeEntry{alias: rv.GetRelname()}
		if a := rv.GetAlias().GetAliasname(); a != "" {
			e.alias, e.aliased = a, true
		}
		if cte, ok := ctes[rv.GetRelname()]; ok && rv.GetSchemaname() == "" {
			e.rel = cte
		} else {
			e.name = p.refName(rv)
			e.rel = p.rels[e.name]
		}
		return append(scope, e)
	case n.GetJoinExpr() != nil:
		j := n.GetJoinExpr()
		scope = p.fromScope(scope, j.GetLarg(), ctes, depth)
		return p.fromScope(scope, j.GetRarg(), ctes, depth)
	case n.GetRangeSubselect() != nil:
		rs := n.GetRangeSubselect()
		r := &schema.Relation{}
		r.Columns = p.selectColumns(rs.GetSubquery().GetSelectStmt(), ctes, depth+1)
		return append(scope, scopeEntry{alias: rs.GetAlias().GetAliasname(), rel: r})
	}
	return scope
}

// exprType returns the type of a column reference resolved through the
// FROM scope, or of a cast; "" when it cannot be told without the catalog.
func (p *parser) exprType(n *pg_query.Node, scope []scopeEntry) string {
	if tc := n.GetTypeCast(); tc != nil && tc.GetTypeName() != nil {
		typ, _ := p.formatType(tc.GetTypeName())
		return typ
	}
	cr := n.GetColumnRef()
	if cr == nil {
		return ""
	}
	fields := strList(cr.GetFields())
	if len(fields) != len(cr.GetFields()) || len(fields) == 0 {
		return ""
	}
	col := fields[len(fields)-1]
	var found *schema.Column
	for i := range scope {
		e := &scope[i]
		if e.rel == nil || !e.matches(fields[:len(fields)-1]) {
			continue
		}
		if c := e.rel.Column(col); c >= 0 {
			if found != nil {
				return "" // ambiguous
			}
			found = &e.rel.Columns[c]
		}
	}
	if found == nil {
		return ""
	}
	return found.Type
}

// matches reports whether a column reference qualifier names this entry:
// no qualifier, the alias, or schema.table.
func (e *scopeEntry) matches(qual []string) bool {
	switch len(qual) {
	case 0:
		return true
	case 1:
		return qual[0] == e.alias
	default:
		return !e.aliased && qual[len(qual)-2] == e.name.Schema && qual[len(qual)-1] == e.name.Name
	}
}

func isStar(cr *pg_query.ColumnRef) bool {
	f := cr.GetFields()
	return len(f) > 0 && f[len(f)-1].GetAStar() != nil
}

// expandStar lists the columns that "*" or "t.*" stands for, as far as the
// relations in scope are known.
func expandStar(cr *pg_query.ColumnRef, scope []scopeEntry) []schema.Column {
	qual := strList(cr.GetFields())
	var cols []schema.Column
	for i := range scope {
		e := &scope[i]
		if e.rel == nil || !e.matches(qual) {
			continue
		}
		for _, c := range e.rel.Columns {
			if len(cols) >= maxColumns {
				return cols
			}
			cols = append(cols, schema.Column{Name: c.Name, Type: c.Type})
		}
	}
	return cols
}

// figureColname follows PostgreSQL's FigureColname for the common cases:
// the name a select-list item gets when it has no AS.
func figureColname(n *pg_query.Node) string {
	switch {
	case n.GetColumnRef() != nil:
		if f := strList(n.GetColumnRef().GetFields()); len(f) > 0 {
			return f[len(f)-1]
		}
	case n.GetFuncCall() != nil:
		if f := strList(n.GetFuncCall().GetFuncname()); len(f) > 0 {
			return f[len(f)-1]
		}
	case n.GetTypeCast() != nil:
		if name := figureColname(n.GetTypeCast().GetArg()); name != "?column?" {
			return name
		}
		if f := strList(n.GetTypeCast().GetTypeName().GetNames()); len(f) > 0 {
			return f[len(f)-1]
		}
	case n.GetAIndirection() != nil:
		ind := n.GetAIndirection().GetIndirection()
		for i := len(ind) - 1; i >= 0; i-- {
			if s := ind[i].GetString_(); s != nil {
				return s.GetSval()
			}
		}
		return figureColname(n.GetAIndirection().GetArg())
	case n.GetCaseExpr() != nil:
		return "case"
	case n.GetCoalesceExpr() != nil:
		return "coalesce"
	case n.GetNullIfExpr() != nil:
		return "nullif"
	case n.GetMinMaxExpr() != nil:
		if n.GetMinMaxExpr().GetOp() == pg_query.MinMaxOp_IS_LEAST {
			return "least"
		}
		return "greatest"
	case n.GetAArrayExpr() != nil:
		return "array"
	case n.GetRowExpr() != nil:
		return "row"
	case n.GetSqlvalueFunction() != nil:
		return sqlValueFunctionName(n.GetSqlvalueFunction().GetOp())
	case n.GetSubLink() != nil:
		sl := n.GetSubLink()
		switch sl.GetSubLinkType() {
		case pg_query.SubLinkType_EXISTS_SUBLINK:
			return "exists"
		case pg_query.SubLinkType_ARRAY_SUBLINK:
			return "array"
		case pg_query.SubLinkType_EXPR_SUBLINK:
			if tl := sl.GetSubselect().GetSelectStmt().GetTargetList(); len(tl) == 1 {
				rt := tl[0].GetResTarget()
				if rt.GetName() != "" {
					return rt.GetName()
				}
				return figureColname(rt.GetVal())
			}
		}
	}
	return "?column?"
}

func sqlValueFunctionName(op pg_query.SQLValueFunctionOp) string {
	name := strings.TrimPrefix(op.String(), "SVFOP_")
	name = strings.TrimSuffix(name, "_N")
	return strings.ToLower(name)
}
