package sqldump

import (
	"slices"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"pgdiagram/internal/schema"
)

// The statements of a migration history that change or remove what earlier
// statements created: DROP, RENAME, SET SCHEMA, ALTER TYPE on enums and the
// ALTER TABLE subcommands that remove columns and constraints or change
// column types. A valid history drops an object others depend on only with
// CASCADE, so the dependent objects go too, as CASCADE would remove them.
// Objects the model does not hold (schemas, types other than enums) are
// not reported missing: they may well exist.

// maxDepth bounds the recursion into partitions and inheriting tables,
// which hostile input can make cyclic.
const maxDepth = 100

// warnMissing reports an object that a statement without IF EXISTS names
// but the schema does not have.
func (p *parser) warnMissing(what string) {
	p.warnf("line %d: %s does not exist; ignored", p.line, what)
}

// drop handles DROP of relations, indexes, enums and schemas.
func (p *parser) drop(ds *pg_query.DropStmt) {
	switch t := ds.GetRemoveType(); t {
	case pg_query.ObjectType_OBJECT_TABLE, pg_query.ObjectType_OBJECT_VIEW, pg_query.ObjectType_OBJECT_MATVIEW, pg_query.ObjectType_OBJECT_FOREIGN_TABLE:
		var targets []*schema.Relation
		for _, o := range ds.GetObjects() {
			n, ok := p.relName(strList(o.GetList().GetItems()))
			r := p.rels[n]
			switch {
			case !ok:
			case r == nil:
				if !ds.GetMissingOk() {
					p.warnMissing("relation " + n.String())
				}
			case !dropKindMatches(t, r.Kind):
				p.warnf("line %d: %s is a %s; not dropped", p.line, n, r.Kind)
			default:
				targets = append(targets, r)
			}
		}
		p.dropRelations(targets)
	case pg_query.ObjectType_OBJECT_INDEX:
		for _, o := range ds.GetObjects() {
			sch, name, ok := splitName(strList(o.GetList().GetItems()))
			if !ok {
				continue
			}
			key, r, i := p.findIndex(sch, name)
			if r == nil {
				if !ds.GetMissingOk() {
					p.warnMissing("index " + name)
				}
				continue
			}
			r.Indexes = slices.Delete(r.Indexes, i, i+1)
			delete(p.indexes, key)
		}
	case pg_query.ObjectType_OBJECT_TYPE:
		for _, o := range ds.GetObjects() {
			if n, ok := p.enumName(strList(o.GetTypeName().GetNames())); ok {
				p.dropEnum(n.String())
			}
		}
	case pg_query.ObjectType_OBJECT_SCHEMA:
		for _, o := range ds.GetObjects() {
			p.dropSchema(o.GetString_().GetSval())
		}
	}
}

// dropKindMatches reports whether DROP of objects of type t drops a
// relation of kind k.
func dropKindMatches(t pg_query.ObjectType, k schema.Kind) bool {
	switch t {
	case pg_query.ObjectType_OBJECT_TABLE:
		return k == schema.KindTable || k == schema.KindPartitionedTable
	case pg_query.ObjectType_OBJECT_VIEW:
		return k == schema.KindView
	case pg_query.ObjectType_OBJECT_MATVIEW:
		return k == schema.KindMaterializedView
	case pg_query.ObjectType_OBJECT_FOREIGN_TABLE:
		return k == schema.KindForeignTable
	}
	return false
}

// splitName splits [db.]schema.name or name parts into schema and name.
func splitName(parts []string) (sch, name string, ok bool) {
	switch len(parts) {
	case 1:
		return "", parts[0], true
	case 2, 3:
		return parts[len(parts)-2], parts[len(parts)-1], true
	}
	return "", "", false
}

// relName qualifies the relation named by name parts as refName does.
func (p *parser) relName(parts []string) (schema.Name, bool) {
	sch, name, ok := splitName(parts)
	if !ok {
		return schema.Name{}, false
	}
	return p.lookup(sch, name), true
}

// relFor returns the relation a statement names, reporting it missing
// unless the statement said IF EXISTS.
func (p *parser) relFor(rv *pg_query.RangeVar, missingOk bool) *schema.Relation {
	if rv == nil {
		return nil
	}
	n := p.refName(rv)
	r := p.rels[n]
	if r == nil && !missingOk {
		p.warnMissing("relation " + n.String())
	}
	return r
}

// children returns the partitions and inheriting tables of r, by name.
func (p *parser) children(r *schema.Relation) []*schema.Relation {
	var out []*schema.Relation
	for _, c := range p.rels {
		if c != r && (c.PartitionOf != nil && *c.PartitionOf == r.Name || slices.Contains(c.Inherits, r.Name)) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b *schema.Relation) int { return compareNames(a.Name, b.Name) })
	return out
}

// firstRel returns the relation of schema sch, first by name, for which has
// returns true, or nil.
func (p *parser) firstRel(sch string, has func(*schema.Relation) bool) *schema.Relation {
	var best *schema.Relation
	for _, r := range p.rels {
		if r.Name.Schema == sch && has(r) && (best == nil || compareNames(r.Name, best.Name) < 0) {
			best = r
		}
	}
	return best
}

// dropRelations removes the relations, their partitions and inheriting
// tables, the views that read from any of them, and the foreign keys that
// point at any of them.
func (p *parser) dropRelations(targets []*schema.Relation) {
	if len(targets) == 0 {
		return
	}
	gone := map[schema.Name]bool{}
	for _, r := range targets {
		gone[r.Name] = true
	}
	anyGone := func(ns []schema.Name) bool {
		return slices.ContainsFunc(ns, func(n schema.Name) bool { return gone[n] })
	}
	for changed := true; changed; {
		changed = false
		for n, r := range p.rels {
			if !gone[n] && (r.PartitionOf != nil && gone[*r.PartitionOf] || anyGone(r.Inherits) || anyGone(r.DependsOn)) {
				gone[n], changed = true, true
			}
		}
	}
	dropped := map[*schema.Relation]bool{}
	for n := range gone {
		r := p.rels[n]
		dropped[r] = true
		for _, ix := range r.Indexes {
			delete(p.indexes, schema.Name{Schema: n.Schema, Name: ix.Name})
		}
		p.totalColumns -= len(r.Columns)
		delete(p.tooWide, r)
		delete(p.pkNames, r)
		delete(p.otherCons, r)
		delete(p.rels, n)
	}
	p.pendingRefs = slices.DeleteFunc(p.pendingRefs, func(pr pendingRef) bool { return dropped[pr.rel] })
	for _, r := range p.rels {
		p.removeFKs(r, func(fk *schema.ForeignKey) bool { return gone[fk.RefTable] })
	}
}

// removeFKs removes the foreign keys of r that drop reports, keeping the
// deferred references of the others pointed at them.
func (p *parser) removeFKs(r *schema.Relation, drop func(*schema.ForeignKey) bool) {
	found := false
	for i := range r.ForeignKeys {
		if drop(&r.ForeignKeys[i]) {
			found = true
			break
		}
	}
	if !found {
		return
	}
	newIdx := make([]int, len(r.ForeignKeys))
	kept := make([]schema.ForeignKey, 0, len(r.ForeignKeys))
	for i := range r.ForeignKeys {
		if drop(&r.ForeignKeys[i]) {
			newIdx[i] = -1
			continue
		}
		newIdx[i] = len(kept)
		kept = append(kept, r.ForeignKeys[i])
	}
	r.ForeignKeys = kept
	p.pendingRefs = slices.DeleteFunc(p.pendingRefs, func(pr pendingRef) bool {
		return pr.rel == r && newIdx[pr.fk] < 0
	})
	for i := range p.pendingRefs {
		if pr := &p.pendingRefs[i]; pr.rel == r {
			pr.fk = newIdx[pr.fk]
		}
	}
}

// dropRefsTo removes the foreign keys that reference the key cols of r;
// for the primary key also those written as "REFERENCES r" alone.
func (p *parser) dropRefsTo(r *schema.Relation, cols []string, primary bool) {
	for _, o := range p.rels {
		p.removeFKs(o, func(fk *schema.ForeignKey) bool {
			return fk.RefTable == r.Name && (sameSet(fk.RefColumns, cols) || primary && fk.RefColumns == nil)
		})
	}
}

// sameSet reports whether a and b hold the same names, in any order.
func sameSet(a, b []string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	for _, s := range a {
		if !slices.Contains(b, s) {
			return false
		}
	}
	return true
}

// findIndex finds an index by its name, qualified or looked up in the
// search path, and returns its key in p.indexes, its relation and its
// position there; the relation is nil when there is no such index.
func (p *parser) findIndex(sch, name string) (schema.Name, *schema.Relation, int) {
	for _, s := range p.lookupSchemas(sch) {
		key := schema.Name{Schema: s, Name: name}
		if !p.indexes[key] {
			continue
		}
		isIt := func(ix schema.Index) bool { return ix.Name == name }
		if r := p.firstRel(s, func(r *schema.Relation) bool { return slices.ContainsFunc(r.Indexes, isIt) }); r != nil {
			return key, r, slices.IndexFunc(r.Indexes, isIt)
		}
	}
	return schema.Name{}, nil, -1
}

// lookupSchemas returns the schemas an object name is looked up in: the
// one given, else the temporary schema and the search path.
func (p *parser) lookupSchemas(sch string) []string {
	if sch != "" {
		return []string{sch}
	}
	if slices.Contains(p.searchPath, tempSchema) {
		return p.searchPath
	}
	return append([]string{tempSchema}, p.searchPath...)
}

// dropSchema removes the relations and enums of a schema, with what
// depends on them.
func (p *parser) dropSchema(sch string) {
	var targets []*schema.Relation
	for n, r := range p.rels {
		if n.Schema == sch {
			targets = append(targets, r)
		}
	}
	p.dropRelations(targets)
	var keys []string
	for k := range p.enums {
		if strings.HasPrefix(k, sch+".") {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		p.dropEnum(k)
	}
}

// enumName finds the enum named by name parts: qualified, or the first of
// the search path.
func (p *parser) enumName(parts []string) (schema.Name, bool) {
	sch, name, ok := splitName(parts)
	if !ok {
		return schema.Name{}, false
	}
	schemas := []string{sch}
	if sch == "" {
		schemas = p.searchPath
	}
	for _, s := range schemas {
		n := schema.Name{Schema: s, Name: name}
		if _, ok := p.enums[n.String()]; ok {
			return n, true
		}
	}
	return schema.Name{}, false
}

// typeKey returns the key in p.enums that a column type would name: the
// type without "[]", qualified with public when unqualified.
func typeKey(colType string) string {
	t := strings.TrimSuffix(colType, "[]")
	if !strings.Contains(t, ".") {
		return "public." + t
	}
	return t
}

// dropEnum removes an enum and the columns of its type.
func (p *parser) dropEnum(key string) {
	delete(p.enums, key)
	for _, r := range p.rels {
		var cols []string
		for _, c := range r.Columns {
			if typeKey(c.Type) == key {
				cols = append(cols, c.Name)
			}
		}
		p.dropColumns(r, cols, maxDepth) // the children have their own columns
	}
}

// renameEnum renames an enum within its schema and the type of its columns.
func (p *parser) renameEnum(n schema.Name, newName string) {
	to := schema.Name{Schema: n.Schema, Name: newName}
	if _, taken := p.enums[to.String()]; taken {
		p.warnf("line %d: type %s already exists; %s not renamed", p.line, to, n)
		return
	}
	p.enums[to.String()] = p.enums[n.String()]
	delete(p.enums, n.String())
	for _, r := range p.rels {
		for i := range r.Columns {
			c := &r.Columns[i]
			if typeKey(c.Type) == n.String() {
				array := strings.TrimPrefix(c.Type, strings.TrimSuffix(c.Type, "[]"))
				c.Type = to.Display() + array
			}
		}
	}
}

// alterEnum handles ALTER TYPE ... ADD VALUE and RENAME VALUE.
func (p *parser) alterEnum(ae *pg_query.AlterEnumStmt) {
	n, ok := p.enumName(strList(ae.GetTypeName()))
	if !ok {
		return
	}
	key, labels, newVal := n.String(), p.enums[n.String()], ae.GetNewVal()
	if old := ae.GetOldVal(); old != "" {
		i := slices.Index(labels, old)
		switch {
		case i < 0:
			p.warnMissing("label " + old + " of enum " + key)
		case slices.Contains(labels, newVal):
			p.warnf("line %d: enum %s already has label %s; not renamed", p.line, key, newVal)
		default:
			labels[i] = newVal
		}
		return
	}
	if slices.Contains(labels, newVal) {
		if !ae.GetSkipIfNewValExists() {
			p.warnf("line %d: enum %s already has label %s; not added", p.line, key, newVal)
		}
		return
	}
	pos := len(labels)
	if nb := ae.GetNewValNeighbor(); nb != "" {
		pos = slices.Index(labels, nb)
		if pos < 0 {
			p.warnMissing("label " + nb + " of enum " + key)
			return
		}
		if ae.GetNewValIsAfter() {
			pos++
		}
	}
	p.enums[key] = slices.Insert(labels, pos, newVal)
}

// rename handles ALTER ... RENAME of relations, indexes, columns,
// constraints and enums.
func (p *parser) rename(rs *pg_query.RenameStmt) {
	switch rs.GetRenameType() {
	case pg_query.ObjectType_OBJECT_TABLE, pg_query.ObjectType_OBJECT_VIEW, pg_query.ObjectType_OBJECT_MATVIEW, pg_query.ObjectType_OBJECT_FOREIGN_TABLE:
		if r := p.relFor(rs.GetRelation(), rs.GetMissingOk()); r != nil {
			p.moveRelation(r, schema.Name{Schema: r.Name.Schema, Name: rs.GetNewname()}, false)
		}
	case pg_query.ObjectType_OBJECT_INDEX:
		p.renameIndex(rs.GetRelation(), rs.GetNewname(), rs.GetMissingOk())
	case pg_query.ObjectType_OBJECT_COLUMN:
		r := p.relFor(rs.GetRelation(), rs.GetMissingOk())
		switch {
		case r == nil:
		case r.Column(rs.GetSubname()) < 0:
			p.warnMissing("column " + rs.GetSubname() + " of " + r.Name.String())
		case r.Column(rs.GetNewname()) >= 0:
			p.warnf("line %d: column %s of %s already exists; not renamed", p.line, rs.GetNewname(), r.Name)
		default:
			p.renameColumn(r, rs.GetSubname(), rs.GetNewname(), 0)
		}
	case pg_query.ObjectType_OBJECT_TABCONSTRAINT:
		if r := p.relFor(rs.GetRelation(), rs.GetMissingOk()); r != nil && !p.renameConstraint(r, rs.GetSubname(), rs.GetNewname()) {
			p.warnMissing("constraint " + rs.GetSubname() + " of " + r.Name.String())
		}
	case pg_query.ObjectType_OBJECT_TYPE:
		if n, ok := p.enumName(strList(rs.GetObject().GetList().GetItems())); ok {
			p.renameEnum(n, rs.GetNewname())
		}
	}
}

// setSchema handles ALTER {TABLE | VIEW | ...} SET SCHEMA.
func (p *parser) setSchema(st *pg_query.AlterObjectSchemaStmt) {
	switch st.GetObjectType() {
	case pg_query.ObjectType_OBJECT_TABLE, pg_query.ObjectType_OBJECT_VIEW, pg_query.ObjectType_OBJECT_MATVIEW, pg_query.ObjectType_OBJECT_FOREIGN_TABLE:
		if r := p.relFor(st.GetRelation(), st.GetMissingOk()); r != nil {
			p.moveRelation(r, schema.Name{Schema: st.GetNewschema(), Name: r.Name.Name}, true)
		}
	}
}

// moveRelation renames r, or moves it to another schema together with its
// indexes, and points every reference at the new name.
func (p *parser) moveRelation(r *schema.Relation, to schema.Name, withIndexes bool) {
	from := r.Name
	if from == to {
		return
	}
	if p.nameTaken(to) {
		p.warnf("line %d: name %s already in use; %s not renamed", p.line, to, from)
		return
	}
	delete(p.rels, from)
	r.Name = to
	p.rels[to] = r
	if withIndexes {
		for _, ix := range r.Indexes {
			delete(p.indexes, schema.Name{Schema: from.Schema, Name: ix.Name})
			p.indexes[schema.Name{Schema: to.Schema, Name: ix.Name}] = true
		}
	}
	for _, o := range p.rels {
		for i := range o.ForeignKeys {
			if o.ForeignKeys[i].RefTable == from {
				o.ForeignKeys[i].RefTable = to
			}
		}
		if i := slices.Index(o.DependsOn, from); i >= 0 {
			o.DependsOn[i] = to
			slices.SortFunc(o.DependsOn, compareNames)
			o.DependsOn = slices.Compact(o.DependsOn)
		}
		if o.PartitionOf != nil && *o.PartitionOf == from {
			parent := to
			o.PartitionOf = &parent
		}
		for i := range o.Inherits {
			if o.Inherits[i] == from {
				o.Inherits[i] = to
			}
		}
	}
	p.renames = append(p.renames, Rename{Relation: to, OldRelation: from})
}

// renameIndex handles ALTER INDEX ... RENAME TO. Renaming the index of a
// primary key or unique constraint renames the constraint.
func (p *parser) renameIndex(rv *pg_query.RangeVar, newName string, missingOk bool) {
	if rv == nil {
		return
	}
	sch, name := rv.GetSchemaname(), rv.GetRelname()
	if key, r, i := p.findIndex(sch, name); r != nil {
		to := schema.Name{Schema: key.Schema, Name: newName}
		if p.nameTaken(to) {
			p.warnf("line %d: name %s already in use; index %s not renamed", p.line, to, key)
			return
		}
		delete(p.indexes, key)
		p.indexes[to] = true
		r.Indexes[i].Name = newName
		return
	}
	hasKey := func(r *schema.Relation) bool {
		return p.pkNames[r] == name || slices.ContainsFunc(r.Uniques, func(u schema.Unique) bool { return u.Name == name })
	}
	for _, s := range p.lookupSchemas(sch) {
		if r := p.firstRel(s, hasKey); r != nil {
			p.renameConstraint(r, name, newName)
			return
		}
	}
	if !missingOk {
		p.warnMissing("index " + name)
	}
}

// renameConstraint renames a foreign key, unique, primary key or other
// constraint of r and reports whether r had it.
func (p *parser) renameConstraint(r *schema.Relation, old, newName string) bool {
	if i := slices.IndexFunc(r.ForeignKeys, func(fk schema.ForeignKey) bool { return fk.Name == old }); i >= 0 {
		r.ForeignKeys[i].Name = newName
		return true
	}
	if i := slices.IndexFunc(r.Uniques, func(u schema.Unique) bool { return u.Name == old }); i >= 0 {
		r.Uniques[i].Name = newName
		return true
	}
	if pk, ok := p.pkNames[r]; ok && pk == old {
		p.pkNames[r] = newName
		return true
	}
	if p.otherCons[r][old] {
		delete(p.otherCons[r], old)
		p.otherCons[r][newName] = true
		return true
	}
	return false
}

// renameColumn renames a column of r and of its partitions and inheriting
// tables, in its keys and indexes and in the foreign keys that reference
// it.
func (p *parser) renameColumn(r *schema.Relation, old, newName string, depth int) {
	i := r.Column(old)
	if i < 0 || r.Column(newName) >= 0 {
		return
	}
	r.Columns[i].Name = newName
	replace := func(names []string) {
		for j := range names {
			if names[j] == old {
				names[j] = newName
			}
		}
	}
	replace(r.PrimaryKey)
	for j := range r.Uniques {
		replace(r.Uniques[j].Columns)
	}
	for j := range r.ForeignKeys {
		replace(r.ForeignKeys[j].Columns)
	}
	for j := range r.Indexes {
		replace(r.Indexes[j].Columns)
		replace(r.Indexes[j].Include)
	}
	for _, o := range p.rels {
		for j := range o.ForeignKeys {
			if o.ForeignKeys[j].RefTable == r.Name {
				replace(o.ForeignKeys[j].RefColumns)
			}
		}
	}
	p.renames = append(p.renames, Rename{Relation: r.Name, Column: newName, OldColumn: old})
	if depth < maxDepth {
		for _, c := range p.children(r) {
			p.renameColumn(c, old, newName, depth+1)
		}
	}
}

// dropColumns removes columns of r and of its partitions and inheriting
// tables, with the keys and indexes that contain them and the foreign keys
// that reference them.
func (p *parser) dropColumns(r *schema.Relation, cols []string, depth int) {
	drop := map[string]bool{}
	for _, c := range cols {
		if r.Column(c) >= 0 {
			drop[c] = true
		}
	}
	if len(drop) == 0 {
		return
	}
	has := func(names []string) bool { return slices.ContainsFunc(names, func(n string) bool { return drop[n] }) }
	r.Columns = slices.DeleteFunc(r.Columns, func(c schema.Column) bool { return drop[c.Name] })
	p.totalColumns -= len(drop)
	inPK := has(r.PrimaryKey)
	if inPK {
		r.PrimaryKey = nil
		delete(p.pkNames, r)
	}
	r.Uniques = slices.DeleteFunc(r.Uniques, func(u schema.Unique) bool { return has(u.Columns) })
	p.removeFKs(r, func(fk *schema.ForeignKey) bool { return has(fk.Columns) })
	r.Indexes = slices.DeleteFunc(r.Indexes, func(ix schema.Index) bool {
		if has(ix.Columns) || has(ix.Include) {
			delete(p.indexes, schema.Name{Schema: r.Name.Schema, Name: ix.Name})
			return true
		}
		return false
	})
	for _, o := range p.rels {
		p.removeFKs(o, func(fk *schema.ForeignKey) bool {
			return fk.RefTable == r.Name && (has(fk.RefColumns) || inPK && fk.RefColumns == nil)
		})
	}
	if depth < maxDepth {
		for _, c := range p.children(r) {
			p.dropColumns(c, cols, depth+1)
		}
	}
}

// dropConstraint removes a foreign key, unique, primary key or other
// constraint of r by name, with the foreign keys that reference the key,
// and reports whether r had it.
func (p *parser) dropConstraint(r *schema.Relation, name string) bool {
	if slices.ContainsFunc(r.ForeignKeys, func(fk schema.ForeignKey) bool { return fk.Name == name }) {
		p.removeFKs(r, func(fk *schema.ForeignKey) bool { return fk.Name == name })
		return true
	}
	if i := slices.IndexFunc(r.Uniques, func(u schema.Unique) bool { return u.Name == name }); i >= 0 {
		cols := r.Uniques[i].Columns
		r.Uniques = slices.Delete(r.Uniques, i, i+1)
		if !sameSet(cols, r.PrimaryKey) {
			p.dropRefsTo(r, cols, false)
		}
		return true
	}
	if pk, ok := p.pkNames[r]; ok && pk == name {
		cols := r.PrimaryKey
		r.PrimaryKey = nil
		delete(p.pkNames, r)
		p.dropRefsTo(r, cols, true)
		return true
	}
	if p.otherCons[r][name] {
		delete(p.otherCons[r], name)
		return true
	}
	return false
}

// setColumnType changes the type of a column of r and of its partitions
// and inheriting tables.
func (p *parser) setColumnType(r *schema.Relation, col, typ string, depth int) {
	i := r.Column(col)
	if i < 0 {
		return
	}
	if r.Columns[i].Type == typ {
		return // done already: a table inherits it twice, or a cycle
	}
	r.Columns[i].Type = typ
	if depth < maxDepth {
		for _, c := range p.children(r) {
			p.setColumnType(c, col, typ, depth+1)
		}
	}
}

// noteConstraint records the name of a constraint the model does not keep.
func (p *parser) noteConstraint(r *schema.Relation, name string) {
	if name == "" {
		return
	}
	if p.otherCons[r] == nil {
		p.otherCons[r] = map[string]bool{}
	}
	p.otherCons[r][name] = true
}
