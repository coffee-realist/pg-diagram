package sqldump

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// statement applies one parsed statement to the state.
func (p *parser) statement(n pgast.Node) {
	switch n := n.(type) {
	case *pgast.CreateStmt:
		p.createTable(n, schema.KindTable)
	case *pgast.CreateForeignTableStmt:
		p.createTable(n.GetBaseStmt(), schema.KindForeignTable)
	case *pgast.AlterTableStmt:
		p.alterTable(n)
	case *pgast.IndexStmt:
		p.createIndex(n)
	case *pgast.ViewStmt:
		p.createView(n.GetView(), schema.KindView, n.GetAliases(), n.GetQuery(), n.GetReplace())
	case *pgast.CreateTableAsStmt:
		p.createTableAs(n)
	case *pgast.CommentStmt:
		p.comment(n)
	case *pgast.CreateEnumStmt:
		p.createEnum(n)
	case *pgast.VariableSetStmt:
		p.setVariable(n)
	case *pgast.SelectStmt:
		p.selectSetConfig(n)
	case *pgast.DropStmt:
		p.drop(n)
	case *pgast.RenameStmt:
		p.rename(n)
	case *pgast.AlterObjectSchemaStmt:
		p.setSchema(n)
	case *pgast.AlterEnumStmt:
		p.alterEnum(n)
	}
}

// createTable handles CREATE [FOREIGN] TABLE, including PARTITION OF,
// INHERITS and LIKE.
func (p *parser) createTable(cs *pgast.CreateStmt, kind schema.Kind) {
	if cs == nil || cs.GetRelation() == nil {
		return
	}
	name := p.newName(cs.GetRelation())
	if _, exists := p.rels[name]; exists {
		if !cs.GetIfNotExists() {
			p.warnf("line %d: relation %s defined twice; keeping the first definition", p.line, name)
		}
		return
	}
	r := &schema.Relation{Name: name, Kind: kind, Columns: []schema.Column{}}
	if cs.GetPartspec() != nil {
		r.Kind = schema.KindPartitionedTable
	}

	var parents []schema.Name
	for _, inh := range cs.GetInhRelations() {
		if rv := as[*pgast.RangeVar](inh); rv != nil {
			parents = append(parents, p.refName(rv))
		}
	}
	if cs.GetPartbound() != nil && len(parents) > 0 {
		parent := parents[0]
		r.PartitionOf = &parent
	} else if len(parents) > 0 {
		r.Inherits = parents
	}
	// Inherited columns come first, in parent order, as PostgreSQL lists them.
	// Partitions share the parent's identity; inheriting tables do not.
	for _, parent := range parents {
		if pr := p.rels[parent]; pr != nil {
			p.copyColumns(r, pr.Columns, r.PartitionOf != nil)
		}
	}

	p.rels[name] = r
	for _, elt := range cs.GetTableElts() {
		switch elt := elt.(type) {
		case *pgast.ColumnDef:
			p.addColumn(r, elt)
		case *pgast.Constraint:
			p.addConstraint(r, elt)
		case *pgast.TableLikeClause:
			if src := p.rels[p.refName(elt.GetRelation())]; src != nil {
				p.copyColumns(r, src.Columns, false)
			}
		}
	}
	for _, c := range cs.GetConstraints() {
		if con := as[*pgast.Constraint](c); con != nil {
			p.addConstraint(r, con)
		}
	}
}

// copyColumns appends the columns of a parent or LIKE source that r does not
// have yet, without their comments.
func (p *parser) copyColumns(r *schema.Relation, cols []schema.Column, keepIdentity bool) {
	have := make(map[string]bool, len(r.Columns))
	for _, c := range r.Columns {
		have[c.Name] = true
	}
	for _, c := range cols {
		if have[c.Name] {
			continue
		}
		if !p.roomForColumn(r, c.Name) {
			break
		}
		have[c.Name] = true
		c.Comment = ""
		if c.Generated == "identity" && !keepIdentity {
			c.Generated = ""
		}
		r.Columns = append(r.Columns, c)
	}
}

// roomForColumn enforces the column limits: maxColumns per relation and
// maxTotalColumns per schema, which bounds memory for hostile input made
// of many tables copied from a wide one.
func (p *parser) roomForColumn(r *schema.Relation, col string) bool {
	switch {
	case len(r.Columns) >= maxColumns:
		if !p.tooWide[r] {
			p.warnf("line %d: %s: more than %d columns; %s and later columns ignored", p.line, r.Name, maxColumns, col)
			p.tooWide[r] = true
		}
		return false
	case p.totalColumns >= maxTotalColumns:
		if !p.overBudget {
			p.warnf("line %d: more than %d columns in the schema; further columns ignored", p.line, maxTotalColumns)
			p.overBudget = true
		}
		return false
	}
	p.totalColumns++
	return true
}

// addColumn adds a column definition, or merges it into an inherited column
// of the same name (PARTITION OF children declare only constraints).
func (p *parser) addColumn(r *schema.Relation, cd *pgast.ColumnDef) {
	idx := r.Column(cd.GetColname())
	if idx < 0 {
		if !p.roomForColumn(r, cd.GetColname()) {
			return
		}
		r.Columns = append(r.Columns, schema.Column{Name: cd.GetColname()})
		idx = len(r.Columns) - 1
	}
	col := &r.Columns[idx]
	if tn := cd.GetTypeName(); tn != nil {
		typ, serial := p.formatType(tn)
		col.Type = typ
		if serial {
			col.NotNull = true
			col.Default = fmt.Sprintf("nextval('%s'::regclass)",
				sequenceName(r.Name, cd.GetColname()))
		}
	}
	if cd.GetIsNotNull() {
		col.NotNull = true
	}
	if cd.GetRawDefault() != nil {
		col.Default = deparseExpr(cd.GetRawDefault())
	}
	for _, cn := range cd.GetConstraints() {
		c := as[*pgast.Constraint](cn)
		if c == nil {
			continue
		}
		col = &r.Columns[idx] // addConstraint may grow r.Columns
		switch c.GetContype() {
		case pgast.ConstrNotNull:
			col.NotNull = true
		case pgast.ConstrNull:
			col.NotNull = false
		case pgast.ConstrDefault:
			col.Default = deparseExpr(c.GetRawExpr())
		case pgast.ConstrIdentity:
			col.Generated = "identity"
			col.NotNull = true
			col.Default = ""
		case pgast.ConstrGenerated:
			col.Generated = deparseExpr(c.GetRawExpr())
		case pgast.ConstrCheck:
			name := c.GetConname()
			if name == "" {
				name = r.Name.Name + "_" + cd.GetColname() + "_check"
			}
			p.noteConstraint(r, name)
		case pgast.ConstrPrimary,
			pgast.ConstrUnique,
			pgast.ConstrForeign:
			p.addColumnConstraint(r, cd.GetColname(), c)
		}
	}
}

// addColumnConstraint turns an inline PRIMARY KEY, UNIQUE or REFERENCES into
// the equivalent table constraint on that one column.
func (p *parser) addColumnConstraint(r *schema.Relation, col string, c *pgast.Constraint) {
	key := []pgast.Node{&pgast.String{Sval: col}}
	cc := &pgast.Constraint{
		Contype:     c.GetContype(),
		Conname:     c.GetConname(),
		Keys:        key,
		Pktable:     c.GetPktable(),
		FkAttrs:     key,
		PkAttrs:     c.GetPkAttrs(),
		FkUpdAction: c.GetFkUpdAction(),
		FkDelAction: c.GetFkDelAction(),
	}
	p.addConstraint(r, cc)
}

// addConstraint records a table constraint; CHECK, EXCLUDE and the like are
// not part of the model, only their names are noted.
func (p *parser) addConstraint(r *schema.Relation, c *pgast.Constraint) {
	switch c.GetContype() {
	case pgast.ConstrPrimary:
		cols := strList(c.GetKeys())
		if len(cols) == 0 {
			return
		}
		r.PrimaryKey = cols
		p.pkNames[r] = c.GetConname()
		if p.pkNames[r] == "" {
			p.pkNames[r] = r.Name.Name + "_pkey"
		}
		for _, k := range cols {
			if i := r.Column(k); i >= 0 {
				r.Columns[i].NotNull = true
			}
		}
	case pgast.ConstrUnique:
		cols := strList(c.GetKeys())
		if len(cols) == 0 {
			return
		}
		name := c.GetConname()
		if name == "" {
			name = r.Name.Name + "_" + strings.Join(cols, "_") + "_key"
		}
		r.Uniques = append(r.Uniques, schema.Unique{Name: name, Columns: cols})
	case pgast.ConstrForeign:
		cols := strList(c.GetFkAttrs())
		if len(cols) == 0 || c.GetPktable() == nil {
			return
		}
		name := c.GetConname()
		if name == "" {
			name = r.Name.Name + "_" + strings.Join(cols, "_") + "_fkey"
		}
		fk := schema.ForeignKey{
			Name:       name,
			Columns:    cols,
			RefTable:   p.refName(c.GetPktable()),
			RefColumns: strList(c.GetPkAttrs()),
			OnDelete:   fkAction(c.GetFkDelAction()),
			OnUpdate:   fkAction(c.GetFkUpdAction()),
		}
		r.ForeignKeys = append(r.ForeignKeys, fk)
		if len(fk.RefColumns) == 0 {
			p.pendingRefs = append(p.pendingRefs, pendingRef{rel: r, fk: len(r.ForeignKeys) - 1})
		}
	case pgast.ConstrCheck, pgast.ConstrExclusion:
		p.noteConstraint(r, c.GetConname())
	}
}

// fkAction maps the parser's one-letter referential action to the model.
func fkAction(a string) string {
	switch a {
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	case "r":
		return "RESTRICT"
	default: // "a" is NO ACTION, the default
		return ""
	}
}

// sequenceName is the name PostgreSQL gives the sequence of a serial
// column, as format_type and pg_get_expr print it (unqualified in public).
func sequenceName(table schema.Name, col string) string {
	seq := schema.Name{Schema: table.Schema, Name: table.Name + "_" + col + "_seq"}
	return seq.Display()
}

// alterTable handles the ALTER TABLE subcommands that pg_dump uses to add
// keys, defaults, identities and partitions after the CREATE TABLE, and
// those of migrations that drop columns and constraints or change column
// types. A missing relation is reported only for the latter: dumps alter
// relations that were skipped.
func (p *parser) alterTable(at *pgast.AlterTableStmt) {
	if at.GetRelation() == nil {
		return
	}
	n := p.refName(at.GetRelation())
	r := p.rels[n]
	if r == nil {
		if !at.GetMissingOk() && slices.ContainsFunc(at.GetCmds(), removingCmd) {
			p.warnMissing("relation " + n.String())
		}
		return
	}
	for _, cn := range at.GetCmds() {
		cmd := as[*pgast.AlterTableCmd](cn)
		if cmd == nil {
			continue
		}
		switch cmd.GetSubtype() {
		case pgast.ATAddConstraint:
			if c := as[*pgast.Constraint](cmd.GetDef()); c != nil {
				p.addConstraint(r, c)
			}
		case pgast.ATAddColumn:
			if cd := as[*pgast.ColumnDef](cmd.GetDef()); cd != nil && r.Column(cd.GetColname()) < 0 {
				p.addColumn(r, cd)
			}
		case pgast.ATColumnDefault:
			if i := r.Column(cmd.GetName()); i >= 0 {
				if cmd.GetDef() == nil {
					r.Columns[i].Default = ""
				} else {
					r.Columns[i].Default = deparseExpr(cmd.GetDef())
				}
			}
		case pgast.ATSetNotNull:
			if i := r.Column(cmd.GetName()); i >= 0 {
				r.Columns[i].NotNull = true
			}
		case pgast.ATDropNotNull:
			if i := r.Column(cmd.GetName()); i >= 0 {
				r.Columns[i].NotNull = false
			}
		case pgast.ATAddIdentity:
			if i := r.Column(cmd.GetName()); i >= 0 {
				r.Columns[i].Generated = "identity"
				r.Columns[i].NotNull = true
			}
		case pgast.ATDropColumn:
			if r.Column(cmd.GetName()) < 0 {
				if !cmd.GetMissingOk() {
					p.warnMissing("column " + cmd.GetName() + " of " + r.Name.String())
				}
				continue
			}
			p.dropColumns(r, []string{cmd.GetName()}, 0)
		case pgast.ATDropConstraint:
			if !p.dropConstraint(r, cmd.GetName()) && !cmd.GetMissingOk() {
				p.warnMissing("constraint " + cmd.GetName() + " of " + r.Name.String())
			}
		case pgast.ATAlterColumnType:
			tn := as[*pgast.ColumnDef](cmd.GetDef()).GetTypeName()
			switch {
			case r.Column(cmd.GetName()) < 0:
				p.warnMissing("column " + cmd.GetName() + " of " + r.Name.String())
			case tn != nil:
				typ, _ := p.formatType(tn)
				p.setColumnType(r, cmd.GetName(), typ, 0)
			}
		case pgast.ATAttachPartition:
			if pc := as[*pgast.PartitionCmd](cmd.GetDef()); pc != nil && pc.GetName() != nil {
				if child := p.rels[p.refName(pc.GetName())]; child != nil {
					parent := r.Name
					child.PartitionOf = &parent
					if r.Kind == schema.KindTable {
						r.Kind = schema.KindPartitionedTable
					}
				}
			}
		}
	}
}

// removingCmd reports whether an ALTER TABLE subcommand is one of those
// that migrations use to drop columns and constraints or change types.
func removingCmd(n pgast.Node) bool {
	switch as[*pgast.AlterTableCmd](n).GetSubtype() {
	case pgast.ATDropColumn, pgast.ATDropConstraint, pgast.ATAlterColumnType:
		return true
	}
	return false
}

// createIndex handles CREATE [UNIQUE] INDEX.
func (p *parser) createIndex(is *pgast.IndexStmt) {
	if is.GetRelation() == nil {
		return
	}
	r := p.rels[p.refName(is.GetRelation())]
	if r == nil {
		return
	}
	ix := schema.Index{
		Name:    is.GetIdxname(),
		Unique:  is.GetUnique(),
		Method:  is.GetAccessMethod(),
		Columns: []string{},
	}
	if ix.Method == "" {
		ix.Method = "btree"
	}
	for _, pn := range is.GetIndexParams() {
		el := as[*pgast.IndexElem](pn)
		if el == nil {
			continue
		}
		if el.GetName() != "" {
			ix.Columns = append(ix.Columns, el.GetName())
		} else {
			ix.Columns = append(ix.Columns, deparseExpr(el.GetExpr()))
		}
	}
	for _, pn := range is.GetIndexIncludingParams() {
		if el := as[*pgast.IndexElem](pn); el != nil && el.GetName() != "" {
			ix.Include = append(ix.Include, el.GetName())
		}
	}
	if is.GetWhereClause() != nil {
		ix.Predicate = deparseExpr(is.GetWhereClause())
	}
	if ix.Name == "" {
		ix.Name = p.indexName(r.Name, r.Name.Name+"_"+strings.Join(identParts(ix.Columns), "_")+"_idx")
	}
	key := schema.Name{Schema: r.Name.Schema, Name: ix.Name}
	if p.nameTaken(key) {
		if !is.GetIfNotExists() {
			p.warnf("line %d: index %s: name already in use; statement skipped", p.line, key)
		}
		return
	}
	p.indexes[key] = true
	r.Indexes = append(r.Indexes, ix)
}

// indexName returns the generated name of an unnamed index as PostgreSQL
// chooses it: base, or base with the first free number appended
// (orders_user_id_idx1).
func (p *parser) indexName(table schema.Name, base string) string {
	name := base
	for i := 1; p.nameTaken(schema.Name{Schema: table.Schema, Name: name}); i++ {
		name = base + strconv.Itoa(i)
	}
	return name
}

// nameTaken reports whether an index or a relation already has the name;
// PostgreSQL keeps both in one namespace per schema.
func (p *parser) nameTaken(n schema.Name) bool {
	return p.indexes[n] || p.rels[n] != nil
}

// identParts keeps the parts of index keys that are plain names, for a
// generated index name; expressions contribute "expr" as PostgreSQL does.
func identParts(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		if strings.ContainsAny(c, "() ,:'\"") {
			out[i] = "expr"
		} else {
			out[i] = c
		}
	}
	return out
}

// createTableAs handles CREATE MATERIALIZED VIEW; CREATE TABLE AS makes a
// plain table whose columns come from the query.
func (p *parser) createTableAs(ct *pgast.CreateTableAsStmt) {
	into := ct.GetInto()
	if into == nil || into.GetRel() == nil {
		return
	}
	kind := schema.KindTable
	if ct.GetObjtype() == pgast.ObjectMatView {
		kind = schema.KindMaterializedView
	}
	r := p.createView(into.GetRel(), kind, into.GetColNames(), ct.GetQuery(), false)
	if r != nil && kind == schema.KindTable {
		r.DependsOn = nil // a table keeps no link to the query that filled it
	}
}

// createView records a view or materialized view: its columns (from the
// explicit column list or the target list) and the relations it reads. It
// returns the new relation, or nil when none was recorded.
func (p *parser) createView(rv *pgast.RangeVar, kind schema.Kind, aliases []pgast.Node, query pgast.Node, replace bool) *schema.Relation {
	if rv == nil || query == nil {
		return nil
	}
	name := p.newName(rv)
	if _, exists := p.rels[name]; exists && !replace {
		p.warnf("line %d: relation %s defined twice; keeping the first definition", p.line, name)
		return nil
	}
	r := &schema.Relation{Name: name, Kind: kind, Columns: []schema.Column{}}
	derived := p.viewColumns(as[*pgast.SelectStmt](query))
	for i, a := range strList(aliases) {
		if i < len(derived) {
			derived[i].Name = a
		} else {
			derived = append(derived, schema.Column{Name: a})
		}
	}
	for _, c := range derived {
		if !p.roomForColumn(r, c.Name) {
			break
		}
		r.Columns = append(r.Columns, c)
	}
	r.DependsOn = p.dependencies(query)
	p.rels[name] = r
	return r
}

// comment handles COMMENT ON TABLE / VIEW / MATERIALIZED VIEW / FOREIGN
// TABLE / COLUMN.
func (p *parser) comment(cs *pgast.CommentStmt) {
	parts := strList(as[*pgast.List](cs.GetObject()).GetItems())
	switch cs.GetObjtype() {
	case pgast.ObjectTable, pgast.ObjectView,
		pgast.ObjectMatView, pgast.ObjectForeignTable:
		if r := p.qualifiedRel(parts); r != nil {
			r.Comment = cs.GetComment()
		}
	case pgast.ObjectColumn:
		if len(parts) < 2 {
			return
		}
		r := p.qualifiedRel(parts[:len(parts)-1])
		if r == nil {
			return
		}
		if i := r.Column(parts[len(parts)-1]); i >= 0 {
			r.Columns[i].Comment = cs.GetComment()
		}
	}
}

// qualifiedRel finds the relation named by [db.]schema.name or name parts.
func (p *parser) qualifiedRel(parts []string) *schema.Relation {
	switch len(parts) {
	case 1:
		return p.rels[p.lookup("", parts[0])]
	case 2, 3:
		return p.rels[schema.Name{Schema: parts[len(parts)-2], Name: parts[len(parts)-1]}]
	}
	return nil
}

// createEnum records CREATE TYPE ... AS ENUM under "schema.type".
func (p *parser) createEnum(ce *pgast.CreateEnumStmt) {
	parts := strList(ce.GetTypeName())
	if len(parts) == 0 {
		return
	}
	n := schema.Name{Schema: p.creationSchema(), Name: parts[len(parts)-1]}
	if len(parts) > 1 {
		n.Schema = parts[len(parts)-2]
	}
	labels := strList(ce.GetVals())
	if labels == nil {
		labels = []string{}
	}
	p.enums[n.String()] = labels
}

// setVariable tracks SET search_path and RESET search_path.
func (p *parser) setVariable(vs *pgast.VariableSetStmt) {
	if !strings.EqualFold(vs.GetName(), "search_path") {
		return
	}
	switch vs.GetKind() {
	case pgast.VarSetValue:
		var path []string
		for _, a := range vs.GetArgs() {
			if s := constString(a); s != "" {
				path = append(path, s)
			}
		}
		p.searchPath = path
	case pgast.VarSetDefault, pgast.VarReset:
		p.searchPath = []string{"$user", "public"}
	}
}

// selectSetConfig tracks SELECT pg_catalog.set_config('search_path', v, b),
// the form pg_dump writes.
func (p *parser) selectSetConfig(sel *pgast.SelectStmt) {
	for _, t := range sel.GetTargetList() {
		fc := as[*pgast.FuncCall](as[*pgast.ResTarget](t).GetVal())
		if fc == nil {
			continue
		}
		fn := strList(fc.GetFuncname())
		if len(fn) == 0 || fn[len(fn)-1] != "set_config" || len(fc.GetArgs()) < 2 {
			continue
		}
		if !strings.EqualFold(constString(fc.GetArgs()[0]), "search_path") {
			continue
		}
		p.searchPath = parseSearchPath(constString(fc.GetArgs()[1]))
	}
}

// parseSearchPath splits a search_path value such as `"$user", public`.
func parseSearchPath(v string) []string {
	var path []string
	for item := range strings.SplitSeq(v, ",") {
		item = strings.TrimSpace(item)
		if len(item) >= 2 && item[0] == '"' && item[len(item)-1] == '"' {
			item = strings.ReplaceAll(item[1:len(item)-1], `""`, `"`)
		} else {
			item = strings.ToLower(item)
		}
		if item != "" {
			path = append(path, item)
		}
	}
	return path
}

// strList returns the String values of a node list, skipping other nodes.
func strList(nodes []pgast.Node) []string {
	var out []string
	for _, n := range nodes {
		if s := as[*pgast.String](n); s != nil {
			out = append(out, s.GetSval())
		}
	}
	return out
}

// constString returns the text of a string constant, or "".
func constString(n pgast.Node) string {
	if c := as[*pgast.A_Const](n); c != nil {
		return c.GetSval().GetSval()
	}
	return as[*pgast.String](n).GetSval()
}
