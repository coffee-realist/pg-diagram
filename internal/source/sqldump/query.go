package sqldump

import (
	"slices"
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
	"github.com/coffee-realist/pg-diagram/pkg/pgparser"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// deparseExpr prints an expression in PostgreSQL syntax as libpg_query's
// deparser prints it in a select list ("SELECT <expr>"). It returns "" for
// nil or for an expression the deparser does not support.
func deparseExpr(n pgast.Node) string {
	if n == nil {
		return ""
	}
	unqualifyPublicTypes(n)
	out, err := pgparser.Deparse(n)
	if err != nil {
		return ""
	}
	// pg_dump qualifies sequence names; pg_get_expr does not for public.
	return strings.ReplaceAll(out, "nextval('public.", "nextval('")
}

// unqualifyPublicTypes drops the "public." qualifier of type names inside an
// expression, so casts print as format_type would: 'a'::order_status.
func unqualifyPublicTypes(n pgast.Node) {
	pgast.Inspect(n, func(m pgast.Node) bool {
		tn, ok := m.(*pgast.TypeName)
		if !ok {
			return true
		}
		if names := tn.GetNames(); len(names) == 2 && as[*pgast.String](names[0]).GetSval() == "public" {
			tn.Names = names[1:]
		}
		return false
	})
}

// dependencies collects every relation a view query reads: all RangeVar
// nodes anywhere in the tree (joins, subqueries, CTE bodies, sublinks),
// except references to CTE names in scope. The result is qualified, sorted
// and free of duplicates.
func (p *parser) dependencies(query pgast.Node) []schema.Name {
	set := map[schema.Name]struct{}{}
	pgast.Walk(depsVisitor{p: p, set: set}, query)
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
	GetWithClause() *pgast.WithClause
}

// depsVisitor collects the relations of RangeVar nodes into set, except
// unqualified names of the CTEs in scope.
type depsVisitor struct {
	p    *parser
	ctes map[string]bool
	set  map[schema.Name]struct{}
}

func (v depsVisitor) Visit(node pgast.Node) pgast.Visitor {
	switch msg := node.(type) {
	case *pgast.RangeVar:
		if msg.GetSchemaname() == "" && v.ctes[msg.GetRelname()] {
			return nil
		}
		v.set[v.p.refName(msg)] = struct{}{}
		return nil
	case withClauser:
		// The CTE names are in scope in the whole statement, the CTE
		// bodies included.
		if wc := msg.GetWithClause(); wc != nil && len(wc.GetCtes()) > 0 {
			inner := make(map[string]bool, len(v.ctes)+len(wc.GetCtes()))
			for k := range v.ctes {
				inner[k] = true
			}
			for _, c := range wc.GetCtes() {
				if name := as[*pgast.CommonTableExpr](c).GetCtename(); name != "" {
					inner[name] = true
				}
			}
			v.ctes = inner
		}
	}
	return v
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
func (p *parser) viewColumns(sel *pgast.SelectStmt) []schema.Column {
	return p.selectColumns(sel, nil, 0)
}

func (p *parser) selectColumns(sel *pgast.SelectStmt, outer map[string]*schema.Relation, depth int) []schema.Column {
	cols := []schema.Column{}
	if sel == nil || depth > 100 {
		return cols
	}
	ctes := p.cteRelations(sel.GetWithClause(), outer, depth)
	// A set operation takes its column names and types from the left branch.
	for sel.GetOp() != pgast.SetOpNone && sel.GetLarg() != nil {
		sel = sel.GetLarg()
		ctes = p.cteRelations(sel.GetWithClause(), ctes, depth)
	}
	if vl := sel.GetValuesLists(); len(vl) > 0 {
		for i := range as[*pgast.List](vl[0]).GetItems() {
			cols = append(cols, schema.Column{Name: "column" + strconv.Itoa(i+1)})
		}
		return cols
	}
	var scope []scopeEntry
	for _, f := range sel.GetFromClause() {
		scope = p.fromScope(scope, f, ctes, depth)
	}
	for _, t := range sel.GetTargetList() {
		rt := as[*pgast.ResTarget](t)
		if rt == nil {
			continue
		}
		if len(cols) >= maxColumns {
			break
		}
		if cr := as[*pgast.ColumnRef](rt.GetVal()); cr != nil && isStar(cr) {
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
func (p *parser) cteRelations(wc *pgast.WithClause, outer map[string]*schema.Relation, depth int) map[string]*schema.Relation {
	if wc == nil || len(wc.GetCtes()) == 0 {
		return outer
	}
	out := make(map[string]*schema.Relation, len(outer)+len(wc.GetCtes()))
	for k, v := range outer {
		out[k] = v
	}
	for _, c := range wc.GetCtes() {
		cte := as[*pgast.CommonTableExpr](c)
		if cte == nil || cte.GetCtename() == "" {
			continue
		}
		r := &schema.Relation{Name: schema.Name{Name: cte.GetCtename()}}
		r.Columns = p.selectColumns(as[*pgast.SelectStmt](cte.GetCtequery()), out, depth+1)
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
func (p *parser) fromScope(scope []scopeEntry, n pgast.Node, ctes map[string]*schema.Relation, depth int) []scopeEntry {
	switch n := n.(type) {
	case *pgast.RangeVar:
		e := scopeEntry{alias: n.GetRelname()}
		if a := n.GetAlias().GetAliasname(); a != "" {
			e.alias, e.aliased = a, true
		}
		if cte, ok := ctes[n.GetRelname()]; ok && n.GetSchemaname() == "" {
			e.rel = cte
		} else {
			e.name = p.refName(n)
			e.rel = p.rels[e.name]
		}
		return append(scope, e)
	case *pgast.JoinExpr:
		scope = p.fromScope(scope, n.GetLarg(), ctes, depth)
		return p.fromScope(scope, n.GetRarg(), ctes, depth)
	case *pgast.RangeSubselect:
		r := &schema.Relation{}
		r.Columns = p.selectColumns(as[*pgast.SelectStmt](n.GetSubquery()), ctes, depth+1)
		return append(scope, scopeEntry{alias: n.GetAlias().GetAliasname(), rel: r})
	}
	return scope
}

// exprType returns the type of a column reference resolved through the
// FROM scope, or of a cast; "" when it cannot be told without the catalog.
func (p *parser) exprType(n pgast.Node, scope []scopeEntry) string {
	if tc := as[*pgast.TypeCast](n); tc != nil && tc.GetTypeName() != nil {
		typ, _ := p.formatType(tc.GetTypeName())
		return typ
	}
	cr := as[*pgast.ColumnRef](n)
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

func isStar(cr *pgast.ColumnRef) bool {
	f := cr.GetFields()
	return len(f) > 0 && as[*pgast.A_Star](f[len(f)-1]) != nil
}

// expandStar lists the columns that "*" or "t.*" stands for, as far as the
// relations in scope are known.
func expandStar(cr *pgast.ColumnRef, scope []scopeEntry) []schema.Column {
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
func figureColname(n pgast.Node) string {
	switch n := n.(type) {
	case *pgast.ColumnRef:
		if f := strList(n.GetFields()); len(f) > 0 {
			return f[len(f)-1]
		}
	case *pgast.FuncCall:
		if f := strList(n.GetFuncname()); len(f) > 0 {
			return f[len(f)-1]
		}
	case *pgast.TypeCast:
		if name := figureColname(n.GetArg()); name != "?column?" {
			return name
		}
		if f := strList(n.GetTypeName().GetNames()); len(f) > 0 {
			return f[len(f)-1]
		}
	case *pgast.A_Indirection:
		ind := n.GetIndirection()
		for i := len(ind) - 1; i >= 0; i-- {
			if s := as[*pgast.String](ind[i]); s != nil {
				return s.GetSval()
			}
		}
		return figureColname(n.GetArg())
	case *pgast.CaseExpr:
		return "case"
	case *pgast.CoalesceExpr:
		return "coalesce"
	case *pgast.NullIfExpr:
		return "nullif"
	case *pgast.MinMaxExpr:
		if n.GetOp() == pgast.IsLeast {
			return "least"
		}
		return "greatest"
	case *pgast.A_ArrayExpr:
		return "array"
	case *pgast.RowExpr:
		return "row"
	case *pgast.SQLValueFunction:
		return sqlValueFunctionName(n.GetOp())
	case *pgast.SubLink:
		switch n.GetSubLinkType() {
		case pgast.ExistsSubLink:
			return "exists"
		case pgast.ArraySubLink:
			return "array"
		case pgast.ExprSubLink:
			if tl := as[*pgast.SelectStmt](n.GetSubselect()).GetTargetList(); len(tl) == 1 {
				rt := as[*pgast.ResTarget](tl[0])
				if rt.GetName() != "" {
					return rt.GetName()
				}
				return figureColname(rt.GetVal())
			}
		}
	}
	return "?column?"
}

func sqlValueFunctionName(op pgast.SQLValueFunctionOp) string {
	name := strings.TrimPrefix(op.String(), "SVFOP_")
	name = strings.TrimSuffix(name, "_N")
	return strings.ToLower(name)
}

// as returns n as the node type T, or nil when n is nil or another kind
// of node.
func as[T pgast.Node](n pgast.Node) T {
	t, _ := n.(T)
	return t
}
