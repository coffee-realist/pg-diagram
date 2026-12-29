package sqldump

import (
	"strings"

	pg_query "pgdiagram/internal/pgast"
)

// ALTER TABLE, ALTER FOREIGN TABLE, ALTER VIEW and ALTER MATERIALIZED VIEW
// with the subcommands of alter_table_cmd, RENAME and SET SCHEMA; ALTER
// INDEX ... RENAME TO; ALTER TYPE ... ADD VALUE, RENAME VALUE and RENAME
// TO. The other ALTER statements are skipped.

// alterStmt parses ALTER {TABLE | FOREIGN TABLE | VIEW | MATERIALIZED
// VIEW} [IF EXISTS] name and its subcommands, RENAME or SET SCHEMA, and
// dispatches ALTER INDEX and ALTER TYPE.
func (g *gram) alterStmt() (*pg_query.Node, error) {
	start := g.i
	g.next() // ALTER
	t := g.peek()
	at := &pg_query.AlterTableStmt{}
	only := true // whether the name is a relation_expr, which allows ONLY
	if _, err := g.phrase(words("table", "foreign table", "foreign data", "view", "materialized view")...); err != nil {
		return nil, err
	}
	switch {
	case g.accept("table"):
		at.Objtype = pg_query.ObjectType_OBJECT_TABLE
	case g.acceptSeq("foreign", "table"):
		at.Objtype = pg_query.ObjectType_OBJECT_FOREIGN_TABLE
	case g.accept("view"):
		at.Objtype, only = pg_query.ObjectType_OBJECT_VIEW, false
	case g.acceptSeq("materialized", "view"):
		at.Objtype, only = pg_query.ObjectType_OBJECT_MATVIEW, false
	case g.is("index"):
		return g.alterIndex(start)
	case g.is("type"):
		return g.alterType(start)
	case t.kind == tQIdent || !alterWords[t.str]:
		return nil, g.syntaxError()
	default:
		g.i = start
		return g.skipStatement()
	}
	if g.is("all") {
		g.i = start
		return g.skipStatement() // ALL IN TABLESPACE
	}
	at.MissingOk = g.ifExists()
	var err error
	if only {
		at.Relation, err = g.relationExpr()
	} else {
		at.Relation, err = g.qualifiedName()
	}
	if err != nil {
		return nil, err
	}
	if g.accept("rename") {
		return g.renameRest(at)
	}
	if g.is("set") && g.isAt(1, "schema") {
		g.i += 2
		schema, err := g.colID()
		if err != nil {
			return nil, err
		}
		return &pg_query.Node{Node: &pg_query.Node_AlterObjectSchemaStmt{AlterObjectSchemaStmt: &pg_query.AlterObjectSchemaStmt{
			ObjectType: at.Objtype, Relation: at.Relation, Newschema: schema, MissingOk: at.MissingOk,
		}}}, nil
	}
	if g.is("depends") || g.is("no") && g.isAt(1, "depends") {
		g.i = start
		return g.skipStatement()
	}
	if at.Objtype == pg_query.ObjectType_OBJECT_TABLE && (g.is("attach") || g.is("detach")) {
		cmd, err := g.partitionCmd()
		if err != nil {
			return nil, err
		}
		at.Cmds = []*pg_query.Node{cmd}
	} else {
		for {
			cmd, err := g.alterTableCmd()
			if err != nil {
				return nil, err
			}
			at.Cmds = append(at.Cmds, &pg_query.Node{Node: &pg_query.Node_AlterTableCmd{AlterTableCmd: cmd}})
			if !g.acceptSelf(",") {
				break
			}
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_AlterTableStmt{AlterTableStmt: at}}, nil
}

// alterWords are the words that can follow ALTER.
var alterWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`aggregate collation conversion database default
		domain event extension foreign function group index language large materialized
		operator policy procedural procedure publication role routine rule schema sequence
		server statistics subscription system table tablespace text trigger type user view`) {
		m[w] = true
	}
	return m
}()

// partitionCmd parses partition_cmd: ATTACH PARTITION name bound, or DETACH
// PARTITION name [CONCURRENTLY | FINALIZE].
func (g *gram) partitionCmd() (*pg_query.Node, error) {
	attach := g.next().str == "attach"
	if err := g.expect("partition"); err != nil {
		return nil, err
	}
	name, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	pc := &pg_query.PartitionCmd{Name: name}
	cmd := newAlterCmd(pg_query.AlterTableType_AT_AttachPartition)
	switch {
	case attach:
		if pc.Bound, err = g.partitionBoundSpec(); err != nil {
			return nil, err
		}
	case g.accept("finalize"):
		cmd.Subtype = pg_query.AlterTableType_AT_DetachPartitionFinalize
	default:
		cmd.Subtype = pg_query.AlterTableType_AT_DetachPartition
		pc.Concurrent = g.accept("concurrently")
	}
	cmd.Def = &pg_query.Node{Node: &pg_query.Node_PartitionCmd{PartitionCmd: pc}}
	return &pg_query.Node{Node: &pg_query.Node_AlterTableCmd{AlterTableCmd: cmd}}, nil
}

func newAlterCmd(t pg_query.AlterTableType) *pg_query.AlterTableCmd {
	return &pg_query.AlterTableCmd{Subtype: t, Behavior: pg_query.DropBehavior_DROP_RESTRICT}
}

// simpleAlterCmds are the subcommands made of fixed words alone.
var simpleAlterCmds = []struct {
	words []string
	typ   pg_query.AlterTableType
}{
	{[]string{"set", "without", "oids"}, pg_query.AlterTableType_AT_DropOids},
	{[]string{"set", "without", "cluster"}, pg_query.AlterTableType_AT_DropCluster},
	{[]string{"set", "logged"}, pg_query.AlterTableType_AT_SetLogged},
	{[]string{"set", "unlogged"}, pg_query.AlterTableType_AT_SetUnLogged},
	{[]string{"enable", "row", "level", "security"}, pg_query.AlterTableType_AT_EnableRowSecurity},
	{[]string{"disable", "row", "level", "security"}, pg_query.AlterTableType_AT_DisableRowSecurity},
	{[]string{"force", "row", "level", "security"}, pg_query.AlterTableType_AT_ForceRowSecurity},
	{[]string{"no", "force", "row", "level", "security"}, pg_query.AlterTableType_AT_NoForceRowSecurity},
	{[]string{"enable", "trigger", "all"}, pg_query.AlterTableType_AT_EnableTrigAll},
	{[]string{"enable", "trigger", "user"}, pg_query.AlterTableType_AT_EnableTrigUser},
	{[]string{"disable", "trigger", "all"}, pg_query.AlterTableType_AT_DisableTrigAll},
	{[]string{"disable", "trigger", "user"}, pg_query.AlterTableType_AT_DisableTrigUser},
	{[]string{"not", "of"}, pg_query.AlterTableType_AT_DropOf},
}

// namedAlterCmds are the subcommands of fixed words followed by a name.
var namedAlterCmds = []struct {
	words []string
	typ   pg_query.AlterTableType
}{
	{[]string{"validate", "constraint"}, pg_query.AlterTableType_AT_ValidateConstraint},
	{[]string{"cluster", "on"}, pg_query.AlterTableType_AT_ClusterOn},
	{[]string{"set", "tablespace"}, pg_query.AlterTableType_AT_SetTableSpace},
	{[]string{"enable", "trigger"}, pg_query.AlterTableType_AT_EnableTrig},
	{[]string{"enable", "always", "trigger"}, pg_query.AlterTableType_AT_EnableAlwaysTrig},
	{[]string{"enable", "replica", "trigger"}, pg_query.AlterTableType_AT_EnableReplicaTrig},
	{[]string{"disable", "trigger"}, pg_query.AlterTableType_AT_DisableTrig},
	{[]string{"enable", "rule"}, pg_query.AlterTableType_AT_EnableRule},
	{[]string{"enable", "always", "rule"}, pg_query.AlterTableType_AT_EnableAlwaysRule},
	{[]string{"enable", "replica", "rule"}, pg_query.AlterTableType_AT_EnableReplicaRule},
	{[]string{"disable", "rule"}, pg_query.AlterTableType_AT_DisableRule},
}

// alterCmdPhrases start the alternatives of alter_table_cmd.
var alterCmdPhrases = words("add", "alter", "alter constraint", "drop", "set access method",
	"set without oids", "set without cluster", "set logged", "set unlogged", "set tablespace", "set (",
	"reset (", "inherit", "no inherit", "no force row level security", "of", "not of", "owner to",
	"replica identity", "options", "validate constraint", "cluster on", "enable trigger",
	"enable always trigger", "enable replica trigger", "disable trigger", "enable rule",
	"enable always rule", "enable replica rule", "disable rule", "enable row level security",
	"disable row level security", "force row level security")

// alterTableCmd parses one alter_table_cmd.
func (g *gram) alterTableCmd() (*pg_query.AlterTableCmd, error) {
	if i, err := g.phrase(alterCmdPhrases...); i < 0 || err != nil {
		if err == nil {
			err = g.syntaxError()
		}
		return nil, err
	}
	for _, c := range simpleAlterCmds {
		if g.acceptSeq(c.words...) {
			return newAlterCmd(c.typ), nil
		}
	}
	for _, c := range namedAlterCmds {
		if g.acceptSeq(c.words...) {
			cmd := newAlterCmd(c.typ)
			var err error
			cmd.Name, err = g.colID()
			return cmd, err
		}
	}
	var err error
	switch {
	case g.accept("add"):
		return g.alterAdd()
	case g.is("alter") && g.isAt(1, "constraint"):
		g.i += 2
		cmd := newAlterCmd(pg_query.AlterTableType_AT_AlterConstraint)
		c := &pg_query.Constraint{Contype: pg_query.ConstrType_CONSTR_FOREIGN}
		if c.Conname, err = g.colID(); err != nil {
			return nil, err
		}
		cmd.Def = constraintNode(c)
		return cmd, g.constraintAttributes(c, "ALTER CONSTRAINT statement", nil, nil)
	case g.accept("alter"):
		return g.alterColumn()
	case g.accept("drop"):
		return g.alterDrop()
	case g.acceptSeq("set", "access", "method"):
		cmd := newAlterCmd(pg_query.AlterTableType_AT_SetAccessMethod)
		if !g.accept("default") {
			cmd.Name, err = g.colID()
		}
		return cmd, err
	case g.is("set") || g.is("reset"):
		cmd := newAlterCmd(pg_query.AlterTableType_AT_SetRelOptions)
		if g.next().str == "reset" {
			cmd.Subtype = pg_query.AlterTableType_AT_ResetRelOptions
		}
		opts, err := g.reloptions()
		cmd.Def = listNode(opts)
		return cmd, err
	case g.is("inherit"), g.is("no") && g.isAt(1, "inherit"):
		cmd := newAlterCmd(pg_query.AlterTableType_AT_AddInherit)
		if g.accept("no") {
			cmd.Subtype = pg_query.AlterTableType_AT_DropInherit
		}
		g.next() // INHERIT
		rv, err := g.qualifiedName()
		if err != nil {
			return nil, err
		}
		cmd.Def = rangeVarNode(rv)
		return cmd, nil
	case g.accept("of"):
		start := g.peek()
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		cmd := newAlterCmd(pg_query.AlterTableType_AT_AddOf)
		cmd.Def = typeNameNode(&pg_query.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)})
		return cmd, nil
	case g.acceptSeq("owner", "to"):
		cmd := newAlterCmd(pg_query.AlterTableType_AT_ChangeOwner)
		cmd.Newowner, err = g.roleSpec()
		return cmd, err
	case g.acceptSeq("replica", "identity"):
		return g.replicaIdentity()
	case g.is("options"):
		cmd := newAlterCmd(pg_query.AlterTableType_AT_GenericOptions)
		opts, err := g.alterGenericOptions()
		cmd.Def = listNode(opts)
		return cmd, err
	}
	return nil, g.syntaxError()
}

// alterAdd parses the rest of ADD [COLUMN] [IF NOT EXISTS] columnDef or ADD
// TableConstraint.
func (g *gram) alterAdd() (*pg_query.AlterTableCmd, error) {
	if g.isTableConstraint() {
		c, err := g.tableConstraint()
		if err != nil {
			return nil, err
		}
		cmd := newAlterCmd(pg_query.AlterTableType_AT_AddConstraint)
		cmd.Def = c
		return cmd, nil
	}
	g.accept("column")
	cmd := newAlterCmd(pg_query.AlterTableType_AT_AddColumn)
	var err error
	if cmd.MissingOk, err = g.ifNotExists(); err != nil {
		return nil, err
	}
	cmd.Def, err = g.columnDef()
	return cmd, err
}

// alterDrop parses the rest of DROP CONSTRAINT and DROP [COLUMN], with IF
// EXISTS and CASCADE or RESTRICT.
func (g *gram) alterDrop() (*pg_query.AlterTableCmd, error) {
	cmd := newAlterCmd(pg_query.AlterTableType_AT_DropColumn)
	if g.accept("constraint") {
		cmd.Subtype = pg_query.AlterTableType_AT_DropConstraint
	} else {
		g.accept("column")
	}
	cmd.MissingOk = g.ifExists()
	var err error
	if cmd.Name, err = g.colID(); err != nil {
		return nil, err
	}
	cmd.Behavior = g.optDropBehavior()
	return cmd, nil
}

// alterColumn parses the rest of ALTER [COLUMN] column: defaults, NOT
// NULL, identity, generation expression, statistics, options, storage,
// compression and type.
func (g *gram) alterColumn() (*pg_query.AlterTableCmd, error) {
	g.accept("column")
	cmd := newAlterCmd(pg_query.AlterTableType_AT_ColumnDefault)
	colTok := g.peek()
	if colTok.kind == tInt {
		g.next()
		cmd.Num = int32(colTok.ival) //nolint:gosec // integer tokens fit int32
	} else {
		name, err := g.colID()
		if err != nil {
			return nil, err
		}
		cmd.Name = name
	}
	if i, err := g.phrase(alterColumnPhrases...); i < 0 || err != nil {
		if err == nil {
			err = g.syntaxError()
		}
		return nil, err
	}
	var err error
	switch {
	case g.acceptSeq("set", "default"):
		cmd.Def, err = g.aExpr()
	case g.acceptSeq("drop", "default"):
	case g.acceptSeq("drop", "not", "null"):
		cmd.Subtype = pg_query.AlterTableType_AT_DropNotNull
	case g.acceptSeq("set", "not", "null"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetNotNull
	case g.acceptSeq("set", "expression", "as"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetExpression
		cmd.Def, err = g.parenExpr()
	case g.acceptSeq("drop", "expression"):
		cmd.Subtype = pg_query.AlterTableType_AT_DropExpression
		cmd.MissingOk, err = g.ifExistsAfter()
	case g.acceptSeq("set", "statistics"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetStatistics
		if !g.accept("default") {
			var v int64
			v, err = g.signedIconst()
			cmd.Def = pg_query.MakeIntNode(v)
		}
	case g.acceptSeq("set", "storage"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetStorage
		var s string
		s, err = g.colIDOrDefault()
		cmd.Def = pg_query.MakeStrNode(s)
	case g.acceptSeq("set", "compression"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetCompression
		var s string
		s, err = g.colIDOrDefault()
		cmd.Def = pg_query.MakeStrNode(s)
	case g.is("set") && g.isSelfNext("("), g.is("reset") && g.isSelfNext("("):
		cmd.Subtype = pg_query.AlterTableType_AT_SetOptions
		if g.next().str == "reset" {
			cmd.Subtype = pg_query.AlterTableType_AT_ResetOptions
		}
		var opts []*pg_query.Node
		opts, err = g.reloptions()
		cmd.Def = listNode(opts)
	case g.is("add") && g.isAt(1, "generated"):
		add := g.peekAt(1)
		g.i += 2
		cmd.Subtype = pg_query.AlterTableType_AT_AddIdentity
		c := &pg_query.Constraint{Contype: pg_query.ConstrType_CONSTR_IDENTITY, Location: loc(add)}
		if c.GeneratedWhen, err = g.generatedWhen(); err != nil {
			return nil, err
		}
		if err := g.expect("as", "identity"); err != nil {
			return nil, err
		}
		c.Options, err = g.seqOptList()
		cmd.Def = constraintNode(c)
	case g.acceptSeq("drop", "identity"):
		cmd.Subtype = pg_query.AlterTableType_AT_DropIdentity
		cmd.MissingOk, err = g.ifExistsAfter()
	case g.is("options"):
		cmd.Subtype = pg_query.AlterTableType_AT_AlterColumnGenericOptions
		var opts []*pg_query.Node
		opts, err = g.alterGenericOptions()
		cmd.Def = listNode(opts)
	case g.is("type") || g.is("set") && g.isAt(1, "data"):
		cmd.Subtype = pg_query.AlterTableType_AT_AlterColumnType
		cmd.Def, err = g.alterColumnType(colTok)
	case g.is("set") || g.is("restart"):
		cmd.Subtype = pg_query.AlterTableType_AT_SetIdentity
		var opts []*pg_query.Node
		opts, err = g.alterIdentityOptions()
		cmd.Def = listNode(opts)
	default:
		return nil, g.syntaxError()
	}
	if err != nil {
		return nil, err
	}
	return cmd, nil
}

// alterColumnPhrases start the alternatives of ALTER COLUMN.
var alterColumnPhrases = words("set default", "drop default", "drop not null", "set not null",
	"set expression as", "drop expression", "set statistics", "set storage", "set compression", "set (",
	"reset (", "add generated", "drop identity", "options", "type", "set data type", "restart",
	"set generated", "set increment", "set start", "set cache", "set cycle", "set no", "set maxvalue",
	"set minvalue", "set restart")

// alterColumnType parses [SET DATA] TYPE Typename [COLLATE name] [USING
// expr] into the ColumnDef gram.y makes of it.
func (g *gram) alterColumnType(col token) (*pg_query.Node, error) {
	g.acceptSeq("set", "data")
	if err := g.expect("type"); err != nil {
		return nil, err
	}
	cd := &pg_query.ColumnDef{Location: loc(col)}
	var err error
	if cd.TypeName, err = g.typeName(); err != nil {
		return nil, err
	}
	if start := g.peek(); g.accept("collate") {
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		cd.CollClause = &pg_query.CollateClause{Collname: strNodes(names), Location: loc(start)}
	}
	if g.accept("using") {
		if cd.RawDefault, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	return &pg_query.Node{Node: &pg_query.Node_ColumnDef{ColumnDef: cd}}, nil
}

// alterIdentityOptions parses alter_identity_column_option_list: RESTART
// [[WITH] n], SET GENERATED {ALWAYS | BY DEFAULT} and SET sequence
// option.
func (g *gram) alterIdentityOptions() ([]*pg_query.Node, error) {
	var opts []*pg_query.Node
	for g.is("set") || g.is("restart") {
		start := g.peek()
		var o *pg_query.Node
		var err error
		switch {
		case g.is("restart"):
			o, err = g.seqOptElem()
		case g.acceptSeq("set", "generated"):
			var when string
			if when, err = g.generatedWhen(); err == nil {
				o = defElem("generated", pg_query.MakeIntNode(int64(when[0])), loc(start))
			}
		default:
			g.next() // SET
			o, err = g.seqOptElem()
		}
		if err != nil {
			return nil, err
		}
		opts = append(opts, o)
	}
	return opts, nil
}

// replicaIdentity parses the rest of REPLICA IDENTITY {NOTHING | FULL |
// DEFAULT | USING INDEX name}.
func (g *gram) replicaIdentity() (*pg_query.AlterTableCmd, error) {
	if _, err := g.phrase(words("nothing", "full", "default", "using index")...); err != nil {
		return nil, err
	}
	ri := &pg_query.ReplicaIdentityStmt{}
	switch {
	case g.accept("nothing"):
		ri.IdentityType = "n"
	case g.accept("full"):
		ri.IdentityType = "f"
	case g.accept("default"):
		ri.IdentityType = "d"
	case g.acceptSeq("using", "index"):
		ri.IdentityType = "i"
		var err error
		if ri.Name, err = g.colID(); err != nil {
			return nil, err
		}
	default:
		return nil, g.syntaxError()
	}
	cmd := newAlterCmd(pg_query.AlterTableType_AT_ReplicaIdentity)
	cmd.Def = &pg_query.Node{Node: &pg_query.Node_ReplicaIdentityStmt{ReplicaIdentityStmt: ri}}
	return cmd, nil
}

// renameRest parses what follows ALTER {TABLE | FOREIGN TABLE | VIEW |
// MATERIALIZED VIEW | INDEX} name RENAME: TO name, [COLUMN] name TO name,
// or for a table CONSTRAINT name TO name. An index has only the first.
func (g *gram) renameRest(at *pg_query.AlterTableStmt) (*pg_query.Node, error) {
	rs := &pg_query.RenameStmt{
		Relation: at.Relation, MissingOk: at.MissingOk,
		RelationType: pg_query.ObjectType_OBJECT_ACCESS_METHOD, Behavior: pg_query.DropBehavior_DROP_RESTRICT,
	}
	node := &pg_query.Node{Node: &pg_query.Node_RenameStmt{RenameStmt: rs}}
	var err error
	switch {
	case g.accept("to"):
		rs.RenameType = at.Objtype
		if rs.Newname, err = g.colID(); err != nil {
			return nil, err
		}
		return node, nil
	case at.Objtype == pg_query.ObjectType_OBJECT_INDEX:
		return nil, g.syntaxError()
	case at.Objtype == pg_query.ObjectType_OBJECT_TABLE && g.accept("constraint"):
		rs.RenameType = pg_query.ObjectType_OBJECT_TABCONSTRAINT
	default:
		g.accept("column")
		rs.RenameType, rs.RelationType = pg_query.ObjectType_OBJECT_COLUMN, at.Objtype
	}
	if rs.Subname, err = g.colID(); err != nil {
		return nil, err
	}
	if err := g.expect("to"); err != nil {
		return nil, err
	}
	if rs.Newname, err = g.colID(); err != nil {
		return nil, err
	}
	return node, nil
}
