package pgast

// Statements other than table DDL, and the clauses of queries.

// IntoClause is the target of CREATE TABLE AS, SELECT INTO or CREATE
// MATERIALIZED VIEW: the new table, its columns and options.
type IntoClause struct {
	Rel            *RangeVar      `json:"rel,omitempty"`
	ColNames       []Node         `json:"colNames,omitempty"`
	AccessMethod   string         `json:"accessMethod,omitempty"`
	Options        []Node         `json:"options,omitempty"`
	OnCommit       OnCommitAction `json:"onCommit"`
	TableSpaceName string         `json:"tableSpaceName,omitempty"`
	ViewQuery      Node           `json:"viewQuery,omitempty"`
	SkipData       bool           `json:"skipData,omitempty"`
}

// ResTarget is one item of a SELECT list, or a target column of INSERT or
// UPDATE: expr [AS name].
type ResTarget struct {
	Name        string `json:"name,omitempty"`
	Indirection []Node `json:"indirection,omitempty"`
	Val         Node   `json:"val,omitempty"`
	Location    int32  `json:"location,omitempty"`
}

// SortBy is one item of ORDER BY: expr [ASC | DESC | USING op] [NULLS FIRST |
// LAST].
type SortBy struct {
	Node        Node        `json:"node,omitempty"`
	SortbyDir   SortByDir   `json:"sortby_dir"`
	SortbyNulls SortByNulls `json:"sortby_nulls"`
	UseOp       []Node      `json:"useOp,omitempty"`
	Location    int32       `json:"location,omitempty"`
}

// WindowDef is a window definition: the OVER clause of a call or an item of
// WINDOW.
type WindowDef struct {
	Name            string `json:"name,omitempty"`
	Refname         string `json:"refname,omitempty"`
	PartitionClause []Node `json:"partitionClause,omitempty"`
	OrderClause     []Node `json:"orderClause,omitempty"`
	FrameOptions    int32  `json:"frameOptions,omitempty"`
	StartOffset     Node   `json:"startOffset,omitempty"`
	EndOffset       Node   `json:"endOffset,omitempty"`
	Location        int32  `json:"location,omitempty"`
}

// LockingClause is FOR UPDATE, FOR SHARE and their variants, with OF tables
// and NOWAIT or SKIP LOCKED.
type LockingClause struct {
	LockedRels []Node             `json:"lockedRels,omitempty"`
	Strength   LockClauseStrength `json:"strength"`
	WaitPolicy LockWaitPolicy     `json:"waitPolicy"`
}

// GroupingSet is a grouping set of GROUP BY: ROLLUP (...), CUBE (...),
// GROUPING SETS (...) or ().
type GroupingSet struct {
	Kind     GroupingSetKind `json:"kind"`
	Content  []Node          `json:"content,omitempty"`
	Location int32           `json:"location,omitempty"`
}

// WithClause is the WITH [RECURSIVE] clause of a query.
type WithClause struct {
	Ctes      []Node `json:"ctes,omitempty"`
	Recursive bool   `json:"recursive,omitempty"`
	Location  int32  `json:"location,omitempty"`
}

// CTESearchClause is the SEARCH DEPTH | BREADTH FIRST BY ... SET column
// clause of a recursive common table expression.
type CTESearchClause struct {
	SearchColList      []Node `json:"search_col_list,omitempty"`
	SearchBreadthFirst bool   `json:"search_breadth_first,omitempty"`
	SearchSeqColumn    string `json:"search_seq_column,omitempty"`
	Location           int32  `json:"location,omitempty"`
}

// CTECycleClause is the CYCLE ... SET column USING column clause of a
// recursive common table expression.
type CTECycleClause struct {
	CycleColList       []Node `json:"cycle_col_list,omitempty"`
	CycleMarkColumn    string `json:"cycle_mark_column,omitempty"`
	CycleMarkValue     Node   `json:"cycle_mark_value,omitempty"`
	CycleMarkDefault   Node   `json:"cycle_mark_default,omitempty"`
	CyclePathColumn    string `json:"cycle_path_column,omitempty"`
	Location           int32  `json:"location,omitempty"`
	CycleMarkType      uint32 `json:"cycle_mark_type,omitempty"`
	CycleMarkTypmod    int32  `json:"cycle_mark_typmod,omitempty"`
	CycleMarkCollation uint32 `json:"cycle_mark_collation,omitempty"`
	CycleMarkNeop      uint32 `json:"cycle_mark_neop,omitempty"`
}

// CommonTableExpr is one query of a WITH clause: name [(columns)] AS [[NOT]
// MATERIALIZED] (query).
type CommonTableExpr struct {
	Ctename          string           `json:"ctename,omitempty"`
	Aliascolnames    []Node           `json:"aliascolnames,omitempty"`
	Ctematerialized  CTEMaterialize   `json:"ctematerialized"`
	Ctequery         Node             `json:"ctequery,omitempty"`
	SearchClause     *CTESearchClause `json:"search_clause,omitempty"`
	CycleClause      *CTECycleClause  `json:"cycle_clause,omitempty"`
	Location         int32            `json:"location,omitempty"`
	Cterecursive     bool             `json:"cterecursive,omitempty"`
	Cterefcount      int32            `json:"cterefcount,omitempty"`
	Ctecolnames      []Node           `json:"ctecolnames,omitempty"`
	Ctecoltypes      []Node           `json:"ctecoltypes,omitempty"`
	Ctecoltypmods    []Node           `json:"ctecoltypmods,omitempty"`
	Ctecolcollations []Node           `json:"ctecolcollations,omitempty"`
}

// SelectStmt is a query: SELECT, VALUES, or a set operation such as UNION
// over two queries.
type SelectStmt struct {
	DistinctClause []Node       `json:"distinctClause,omitempty"`
	IntoClause     *IntoClause  `json:"intoClause,omitempty"`
	TargetList     []Node       `json:"targetList,omitempty"`
	FromClause     []Node       `json:"fromClause,omitempty"`
	WhereClause    Node         `json:"whereClause,omitempty"`
	GroupClause    []Node       `json:"groupClause,omitempty"`
	GroupDistinct  bool         `json:"groupDistinct,omitempty"`
	HavingClause   Node         `json:"havingClause,omitempty"`
	WindowClause   []Node       `json:"windowClause,omitempty"`
	ValuesLists    []Node       `json:"valuesLists,omitempty"`
	SortClause     []Node       `json:"sortClause,omitempty"`
	LimitOffset    Node         `json:"limitOffset,omitempty"`
	LimitCount     Node         `json:"limitCount,omitempty"`
	LimitOption    LimitOption  `json:"limitOption"`
	LockingClause  []Node       `json:"lockingClause,omitempty"`
	WithClause     *WithClause  `json:"withClause,omitempty"`
	Op             SetOperation `json:"op"`
	All            bool         `json:"all,omitempty"`
	Larg           *SelectStmt  `json:"larg,omitempty"`
	Rarg           *SelectStmt  `json:"rarg,omitempty"`
}

// GrantStmt is GRANT or REVOKE of privileges on objects.
type GrantStmt struct {
	IsGrant     bool            `json:"is_grant,omitempty"`
	Targtype    GrantTargetType `json:"targtype"`
	Objtype     ObjectType      `json:"objtype"`
	Objects     []Node          `json:"objects,omitempty"`
	Privileges  []Node          `json:"privileges,omitempty"`
	Grantees    []Node          `json:"grantees,omitempty"`
	GrantOption bool            `json:"grant_option,omitempty"`
	Grantor     *RoleSpec       `json:"grantor,omitempty"`
	Behavior    DropBehavior    `json:"behavior"`
}

// VariableSetStmt is SET, SET LOCAL or RESET of a run-time parameter.
type VariableSetStmt struct {
	Kind    VariableSetKind `json:"kind"`
	Name    string          `json:"name,omitempty"`
	Args    []Node          `json:"args,omitempty"`
	IsLocal bool            `json:"is_local,omitempty"`
}

// DefineStmt is a CREATE statement given by name = value definitions: CREATE
// AGGREGATE, OPERATOR, TYPE (base or shell), COLLATION and text search
// objects.
type DefineStmt struct {
	Kind        ObjectType `json:"kind"`
	Oldstyle    bool       `json:"oldstyle,omitempty"`
	Defnames    []Node     `json:"defnames,omitempty"`
	Args        []Node     `json:"args,omitempty"`
	Definition  []Node     `json:"definition,omitempty"`
	IfNotExists bool       `json:"if_not_exists,omitempty"`
	Replace     bool       `json:"replace,omitempty"`
}

// CommentStmt is COMMENT ON object IS 'text'.
type CommentStmt struct {
	Objtype ObjectType `json:"objtype"`
	Object  Node       `json:"object,omitempty"`
	Comment string     `json:"comment,omitempty"`
}

// CreateFunctionStmt is CREATE FUNCTION or CREATE PROCEDURE.
type CreateFunctionStmt struct {
	IsProcedure bool      `json:"is_procedure,omitempty"`
	Replace     bool      `json:"replace,omitempty"`
	Funcname    []Node    `json:"funcname,omitempty"`
	Parameters  []Node    `json:"parameters,omitempty"`
	ReturnType  *TypeName `json:"returnType,omitempty"`
	Options     []Node    `json:"options,omitempty"`
	SqlBody     Node      `json:"sql_body,omitempty"`
}

// RenameStmt is ALTER ... RENAME of an object, a column or a constraint.
type RenameStmt struct {
	RenameType   ObjectType   `json:"renameType"`
	RelationType ObjectType   `json:"relationType"`
	Relation     *RangeVar    `json:"relation,omitempty"`
	Object       Node         `json:"object,omitempty"`
	Subname      string       `json:"subname,omitempty"`
	Newname      string       `json:"newname,omitempty"`
	Behavior     DropBehavior `json:"behavior"`
	MissingOk    bool         `json:"missing_ok,omitempty"`
}

// DropStmt is DROP of objects of one kind: tables, views, indexes, types,
// schemas and the like. Objects holds a List of names per relation, a
// TypeName per type or a String per schema.
type DropStmt struct {
	Objects    []Node       `json:"objects,omitempty"`
	RemoveType ObjectType   `json:"removeType"`
	Behavior   DropBehavior `json:"behavior"`
	MissingOk  bool         `json:"missing_ok,omitempty"`
	Concurrent bool         `json:"concurrent,omitempty"`
}

// AlterObjectSchemaStmt is ALTER ... SET SCHEMA: Relation names a relation,
// Object any other object.
type AlterObjectSchemaStmt struct {
	ObjectType ObjectType `json:"objectType"`
	Relation   *RangeVar  `json:"relation,omitempty"`
	Object     Node       `json:"object,omitempty"`
	Newschema  string     `json:"newschema,omitempty"`
	MissingOk  bool       `json:"missing_ok,omitempty"`
}

// AlterEnumStmt is ALTER TYPE name ADD VALUE, with NewVal the new label, or
// RENAME VALUE OldVal TO NewVal.
type AlterEnumStmt struct {
	TypeName           []Node `json:"typeName,omitempty"`
	OldVal             string `json:"oldVal,omitempty"`
	NewVal             string `json:"newVal,omitempty"`
	NewValNeighbor     string `json:"newValNeighbor,omitempty"`
	NewValIsAfter      bool   `json:"newValIsAfter,omitempty"`
	SkipIfNewValExists bool   `json:"skipIfNewValExists,omitempty"`
}

// CompositeTypeStmt is CREATE TYPE name AS (columns).
type CompositeTypeStmt struct {
	Typevar    *RangeVar `json:"typevar,omitempty"`
	Coldeflist []Node    `json:"coldeflist,omitempty"`
}

// CreateEnumStmt is CREATE TYPE name AS ENUM ('a', 'b').
type CreateEnumStmt struct {
	TypeName []Node `json:"typeName,omitempty"`
	Vals     []Node `json:"vals,omitempty"`
}

// ViewStmt is CREATE [OR REPLACE] VIEW.
type ViewStmt struct {
	View            *RangeVar       `json:"view,omitempty"`
	Aliases         []Node          `json:"aliases,omitempty"`
	Query           Node            `json:"query,omitempty"`
	Replace         bool            `json:"replace,omitempty"`
	Options         []Node          `json:"options,omitempty"`
	WithCheckOption ViewCheckOption `json:"withCheckOption"`
}

// CreateTableAsStmt is CREATE TABLE AS, SELECT INTO or CREATE MATERIALIZED
// VIEW.
type CreateTableAsStmt struct {
	Query        Node        `json:"query,omitempty"`
	Into         *IntoClause `json:"into,omitempty"`
	Objtype      ObjectType  `json:"objtype"`
	IsSelectInto bool        `json:"is_select_into,omitempty"`
	IfNotExists  bool        `json:"if_not_exists,omitempty"`
}
