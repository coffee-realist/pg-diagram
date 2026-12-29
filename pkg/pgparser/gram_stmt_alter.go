package pgparser

import (
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// ALTER TABLE, ALTER FOREIGN TABLE, ALTER VIEW and ALTER MATERIALIZED VIEW
// with the subcommands of alter_table_cmd, RENAME and SET SCHEMA; ALTER
// INDEX ... RENAME TO; ALTER TYPE ... ADD VALUE, RENAME VALUE and RENAME
// TO. The other ALTER statements are skipped.

// alterStmt parses ALTER {TABLE | FOREIGN TABLE | VIEW | MATERIALIZED
// VIEW} [IF EXISTS] name and its subcommands, RENAME or SET SCHEMA, and
// dispatches ALTER INDEX and ALTER TYPE.
func (g *gram) alterStmt() (pgast.Node, error) {
	start := g.i
	g.next() // ALTER
	t := g.peek()
	at := &pgast.AlterTableStmt{}
	only := true // whether the name is a relation_expr, which allows ONLY
	if _, err := g.phrase(words("table", "foreign table", "foreign data", "view", "materialized view")...); err != nil {
		return nil, err
	}
	switch {
	case g.accept("table"):
		at.Objtype = pgast.ObjectTable
	case g.acceptSeq("foreign", "table"):
		at.Objtype = pgast.ObjectForeignTable
	case g.accept("view"):
		at.Objtype, only = pgast.ObjectView, false
	case g.acceptSeq("materialized", "view"):
		at.Objtype, only = pgast.ObjectMatView, false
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
		return &pgast.AlterObjectSchemaStmt{
			ObjectType: at.Objtype, Relation: at.Relation, Newschema: schema, MissingOk: at.MissingOk,
		}, nil
	}
	if g.is("depends") || g.is("no") && g.isAt(1, "depends") {
		g.i = start
		return g.skipStatement()
	}
	if at.Objtype == pgast.ObjectTable && (g.is("attach") || g.is("detach")) {
		cmd, err := g.partitionCmd()
		if err != nil {
			return nil, err
		}
		at.Cmds = []pgast.Node{cmd}
	} else {
		for {
			cmd, err := g.alterTableCmd()
			if err != nil {
				return nil, err
			}
			at.Cmds = append(at.Cmds, cmd)
			if !g.acceptSelf(",") {
				break
			}
		}
	}
	return at, nil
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
func (g *gram) partitionCmd() (pgast.Node, error) {
	attach := g.next().str == "attach"
	if err := g.expect("partition"); err != nil {
		return nil, err
	}
	name, err := g.qualifiedName()
	if err != nil {
		return nil, err
	}
	pc := &pgast.PartitionCmd{Name: name}
	cmd := newAlterCmd(pgast.ATAttachPartition)
	switch {
	case attach:
		if pc.Bound, err = g.partitionBoundSpec(); err != nil {
			return nil, err
		}
	case g.accept("finalize"):
		cmd.Subtype = pgast.ATDetachPartitionFinalize
	default:
		cmd.Subtype = pgast.ATDetachPartition
		pc.Concurrent = g.accept("concurrently")
	}
	cmd.Def = pc
	return cmd, nil
}

func newAlterCmd(t pgast.AlterTableType) *pgast.AlterTableCmd {
	return &pgast.AlterTableCmd{Subtype: t, Behavior: pgast.DropRestrict}
}

// simpleAlterCmds are the subcommands made of fixed words alone.
var simpleAlterCmds = []struct {
	words []string
	typ   pgast.AlterTableType
}{
	{[]string{"set", "without", "oids"}, pgast.ATDropOids},
	{[]string{"set", "without", "cluster"}, pgast.ATDropCluster},
	{[]string{"set", "logged"}, pgast.ATSetLogged},
	{[]string{"set", "unlogged"}, pgast.ATSetUnLogged},
	{[]string{"enable", "row", "level", "security"}, pgast.ATEnableRowSecurity},
	{[]string{"disable", "row", "level", "security"}, pgast.ATDisableRowSecurity},
	{[]string{"force", "row", "level", "security"}, pgast.ATForceRowSecurity},
	{[]string{"no", "force", "row", "level", "security"}, pgast.ATNoForceRowSecurity},
	{[]string{"enable", "trigger", "all"}, pgast.ATEnableTrigAll},
	{[]string{"enable", "trigger", "user"}, pgast.ATEnableTrigUser},
	{[]string{"disable", "trigger", "all"}, pgast.ATDisableTrigAll},
	{[]string{"disable", "trigger", "user"}, pgast.ATDisableTrigUser},
	{[]string{"not", "of"}, pgast.ATDropOf},
}

// namedAlterCmds are the subcommands of fixed words followed by a name.
var namedAlterCmds = []struct {
	words []string
	typ   pgast.AlterTableType
}{
	{[]string{"validate", "constraint"}, pgast.ATValidateConstraint},
	{[]string{"cluster", "on"}, pgast.ATClusterOn},
	{[]string{"set", "tablespace"}, pgast.ATSetTableSpace},
	{[]string{"enable", "trigger"}, pgast.ATEnableTrig},
	{[]string{"enable", "always", "trigger"}, pgast.ATEnableAlwaysTrig},
	{[]string{"enable", "replica", "trigger"}, pgast.ATEnableReplicaTrig},
	{[]string{"disable", "trigger"}, pgast.ATDisableTrig},
	{[]string{"enable", "rule"}, pgast.ATEnableRule},
	{[]string{"enable", "always", "rule"}, pgast.ATEnableAlwaysRule},
	{[]string{"enable", "replica", "rule"}, pgast.ATEnableReplicaRule},
	{[]string{"disable", "rule"}, pgast.ATDisableRule},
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
func (g *gram) alterTableCmd() (*pgast.AlterTableCmd, error) {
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
		cmd := newAlterCmd(pgast.ATAlterConstraint)
		c := &pgast.Constraint{Contype: pgast.ConstrForeign}
		if c.Conname, err = g.colID(); err != nil {
			return nil, err
		}
		cmd.Def = c
		return cmd, g.constraintAttributes(c, "ALTER CONSTRAINT statement", nil, nil)
	case g.accept("alter"):
		return g.alterColumn()
	case g.accept("drop"):
		return g.alterDrop()
	case g.acceptSeq("set", "access", "method"):
		cmd := newAlterCmd(pgast.ATSetAccessMethod)
		if !g.accept("default") {
			cmd.Name, err = g.colID()
		}
		return cmd, err
	case g.is("set") || g.is("reset"):
		cmd := newAlterCmd(pgast.ATSetRelOptions)
		if g.next().str == "reset" {
			cmd.Subtype = pgast.ATResetRelOptions
		}
		opts, err := g.reloptions()
		cmd.Def = listNode(opts)
		return cmd, err
	case g.is("inherit"), g.is("no") && g.isAt(1, "inherit"):
		cmd := newAlterCmd(pgast.ATAddInherit)
		if g.accept("no") {
			cmd.Subtype = pgast.ATDropInherit
		}
		g.next() // INHERIT
		rv, err := g.qualifiedName()
		if err != nil {
			return nil, err
		}
		cmd.Def = rv
		return cmd, nil
	case g.accept("of"):
		start := g.peek()
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		cmd := newAlterCmd(pgast.ATAddOf)
		cmd.Def = &pgast.TypeName{Names: strNodes(names), Typemod: -1, Location: loc(start)}
		return cmd, nil
	case g.acceptSeq("owner", "to"):
		cmd := newAlterCmd(pgast.ATChangeOwner)
		cmd.Newowner, err = g.roleSpec()
		return cmd, err
	case g.acceptSeq("replica", "identity"):
		return g.replicaIdentity()
	case g.is("options"):
		cmd := newAlterCmd(pgast.ATGenericOptions)
		opts, err := g.alterGenericOptions()
		cmd.Def = listNode(opts)
		return cmd, err
	}
	return nil, g.syntaxError()
}

// alterAdd parses the rest of ADD [COLUMN] [IF NOT EXISTS] columnDef or ADD
// TableConstraint.
func (g *gram) alterAdd() (*pgast.AlterTableCmd, error) {
	if g.isTableConstraint() {
		c, err := g.tableConstraint()
		if err != nil {
			return nil, err
		}
		cmd := newAlterCmd(pgast.ATAddConstraint)
		cmd.Def = c
		return cmd, nil
	}
	g.accept("column")
	cmd := newAlterCmd(pgast.ATAddColumn)
	var err error
	if cmd.MissingOk, err = g.ifNotExists(); err != nil {
		return nil, err
	}
	cmd.Def, err = g.columnDef()
	return cmd, err
}

// alterDrop parses the rest of DROP CONSTRAINT and DROP [COLUMN], with IF
// EXISTS and CASCADE or RESTRICT.
func (g *gram) alterDrop() (*pgast.AlterTableCmd, error) {
	cmd := newAlterCmd(pgast.ATDropColumn)
	if g.accept("constraint") {
		cmd.Subtype = pgast.ATDropConstraint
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
func (g *gram) alterColumn() (*pgast.AlterTableCmd, error) {
	g.accept("column")
	cmd := newAlterCmd(pgast.ATColumnDefault)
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
		cmd.Subtype = pgast.ATDropNotNull
	case g.acceptSeq("set", "not", "null"):
		cmd.Subtype = pgast.ATSetNotNull
	case g.acceptSeq("set", "expression", "as"):
		cmd.Subtype = pgast.ATSetExpression
		cmd.Def, err = g.parenExpr()
	case g.acceptSeq("drop", "expression"):
		cmd.Subtype = pgast.ATDropExpression
		cmd.MissingOk, err = g.ifExistsAfter()
	case g.acceptSeq("set", "statistics"):
		cmd.Subtype = pgast.ATSetStatistics
		if !g.accept("default") {
			var v int64
			v, err = g.signedIconst()
			cmd.Def = makeInteger(v)
		}
	case g.acceptSeq("set", "storage"):
		cmd.Subtype = pgast.ATSetStorage
		var s string
		s, err = g.colIDOrDefault()
		cmd.Def = makeString(s)
	case g.acceptSeq("set", "compression"):
		cmd.Subtype = pgast.ATSetCompression
		var s string
		s, err = g.colIDOrDefault()
		cmd.Def = makeString(s)
	case g.is("set") && g.isSelfNext("("), g.is("reset") && g.isSelfNext("("):
		cmd.Subtype = pgast.ATSetOptions
		if g.next().str == "reset" {
			cmd.Subtype = pgast.ATResetOptions
		}
		var opts []pgast.Node
		opts, err = g.reloptions()
		cmd.Def = listNode(opts)
	case g.is("add") && g.isAt(1, "generated"):
		add := g.peekAt(1)
		g.i += 2
		cmd.Subtype = pgast.ATAddIdentity
		c := &pgast.Constraint{Contype: pgast.ConstrIdentity, Location: loc(add)}
		if c.GeneratedWhen, err = g.generatedWhen(); err != nil {
			return nil, err
		}
		if err := g.expect("as", "identity"); err != nil {
			return nil, err
		}
		c.Options, err = g.seqOptList()
		cmd.Def = c
	case g.acceptSeq("drop", "identity"):
		cmd.Subtype = pgast.ATDropIdentity
		cmd.MissingOk, err = g.ifExistsAfter()
	case g.is("options"):
		cmd.Subtype = pgast.ATAlterColumnGenericOptions
		var opts []pgast.Node
		opts, err = g.alterGenericOptions()
		cmd.Def = listNode(opts)
	case g.is("type") || g.is("set") && g.isAt(1, "data"):
		cmd.Subtype = pgast.ATAlterColumnType
		cmd.Def, err = g.alterColumnType(colTok)
	case g.is("set") || g.is("restart"):
		cmd.Subtype = pgast.ATSetIdentity
		var opts []pgast.Node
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
func (g *gram) alterColumnType(col token) (pgast.Node, error) {
	g.acceptSeq("set", "data")
	if err := g.expect("type"); err != nil {
		return nil, err
	}
	cd := &pgast.ColumnDef{Location: loc(col)}
	var err error
	if cd.TypeName, err = g.typeName(); err != nil {
		return nil, err
	}
	if start := g.peek(); g.accept("collate") {
		names, err := g.anyName()
		if err != nil {
			return nil, err
		}
		cd.CollClause = &pgast.CollateClause{Collname: strNodes(names), Location: loc(start)}
	}
	if g.accept("using") {
		if cd.RawDefault, err = g.aExpr(); err != nil {
			return nil, err
		}
	}
	return cd, nil
}

// alterIdentityOptions parses alter_identity_column_option_list: RESTART
// [[WITH] n], SET GENERATED {ALWAYS | BY DEFAULT} and SET sequence
// option.
func (g *gram) alterIdentityOptions() ([]pgast.Node, error) {
	var opts []pgast.Node
	for g.is("set") || g.is("restart") {
		start := g.peek()
		var o pgast.Node
		var err error
		switch {
		case g.is("restart"):
			o, err = g.seqOptElem()
		case g.acceptSeq("set", "generated"):
			var when string
			if when, err = g.generatedWhen(); err == nil {
				o = defElem("generated", makeInteger(int64(when[0])), loc(start))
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
func (g *gram) replicaIdentity() (*pgast.AlterTableCmd, error) {
	if _, err := g.phrase(words("nothing", "full", "default", "using index")...); err != nil {
		return nil, err
	}
	ri := &pgast.ReplicaIdentityStmt{}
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
	cmd := newAlterCmd(pgast.ATReplicaIdentity)
	cmd.Def = ri
	return cmd, nil
}

// renameRest parses what follows ALTER {TABLE | FOREIGN TABLE | VIEW |
// MATERIALIZED VIEW | INDEX} name RENAME: TO name, [COLUMN] name TO name,
// or for a table CONSTRAINT name TO name. An index has only the first.
func (g *gram) renameRest(at *pgast.AlterTableStmt) (pgast.Node, error) {
	rs := &pgast.RenameStmt{Relation: at.Relation, MissingOk: at.MissingOk}
	var err error
	switch {
	case g.accept("to"):
		rs.RenameType = at.Objtype
		if rs.Newname, err = g.colID(); err != nil {
			return nil, err
		}
		return rs, nil
	case at.Objtype == pgast.ObjectIndex:
		return nil, g.syntaxError()
	case at.Objtype == pgast.ObjectTable && g.accept("constraint"):
		rs.RenameType = pgast.ObjectTabConstraint
	default:
		g.accept("column")
		rs.RenameType, rs.RelationType = pgast.ObjectColumn, at.Objtype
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
	return rs, nil
}
