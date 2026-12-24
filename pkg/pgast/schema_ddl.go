package pgast

// Tables, columns, constraints, indexes and partitions.

// ColumnDef is a column definition of CREATE TABLE, ALTER TABLE ADD COLUMN or
// a composite type: name, type, collation and constraints.
//
//pgast:node
type ColumnDef struct {
	Colname          string         `json:"colname,omitempty"`
	TypeName         *TypeName      `json:"typeName,omitempty"`
	Compression      string         `json:"compression,omitempty"`
	Inhcount         int32          `json:"inhcount,omitempty"`
	IsLocal          bool           `json:"is_local,omitempty"`
	IsNotNull        bool           `json:"is_not_null,omitempty"`
	IsFromType       bool           `json:"is_from_type,omitempty"`
	Storage          string         `json:"storage,omitempty"`
	StorageName      string         `json:"storage_name,omitempty"`
	RawDefault       *Node          `json:"raw_default,omitempty"`
	CookedDefault    *Node          `json:"cooked_default,omitempty"`
	Identity         string         `json:"identity,omitempty"`
	IdentitySequence *RangeVar      `json:"identitySequence,omitempty"`
	Generated        string         `json:"generated,omitempty"`
	CollClause       *CollateClause `json:"collClause,omitempty"`
	CollOid          uint32         `json:"collOid,omitempty"`
	Constraints      []*Node        `json:"constraints,omitempty"`
	Fdwoptions       []*Node        `json:"fdwoptions,omitempty"`
	Location         int32          `json:"location,omitempty"`
}

// TableLikeClause is LIKE table [INCLUDING ... | EXCLUDING ...] in CREATE
// TABLE.
//
//pgast:node
type TableLikeClause struct {
	Relation    *RangeVar `json:"relation,omitempty"`
	Options     uint32    `json:"options,omitempty"`
	RelationOid uint32    `json:"relationOid,omitempty"`
}

// IndexElem is one column or expression of an index, a key constraint or a
// partition key, with its collation, operator class and order.
//
//pgast:node
type IndexElem struct {
	Name          string      `json:"name,omitempty"`
	Expr          *Node       `json:"expr,omitempty"`
	Indexcolname  string      `json:"indexcolname,omitempty"`
	Collation     []*Node     `json:"collation,omitempty"`
	Opclass       []*Node     `json:"opclass,omitempty"`
	Opclassopts   []*Node     `json:"opclassopts,omitempty"`
	Ordering      SortByDir   `json:"ordering,omitempty"`
	NullsOrdering SortByNulls `json:"nulls_ordering,omitempty"`
}

// DefElem is one name = value option of a statement, such as a storage
// parameter in WITH (...) or an option of CREATE FUNCTION.
//
//pgast:node
type DefElem struct {
	Defnamespace string        `json:"defnamespace,omitempty"`
	Defname      string        `json:"defname,omitempty"`
	Arg          *Node         `json:"arg,omitempty"`
	Defaction    DefElemAction `json:"defaction,omitempty"`
	Location     int32         `json:"location,omitempty"`
	ArgLocation  int32         `json:"arg_location,omitempty"`
}

// PartitionElem is one column or expression of PARTITION BY.
//
//pgast:node
type PartitionElem struct {
	Name      string  `json:"name,omitempty"`
	Expr      *Node   `json:"expr,omitempty"`
	Collation []*Node `json:"collation,omitempty"`
	Opclass   []*Node `json:"opclass,omitempty"`
	Location  int32   `json:"location,omitempty"`
}

// PartitionSpec is the PARTITION BY RANGE, LIST or HASH clause of CREATE
// TABLE.
//
//pgast:node
type PartitionSpec struct {
	Strategy   PartitionStrategy `json:"strategy,omitempty"`
	PartParams []*Node           `json:"partParams,omitempty"`
	Location   int32             `json:"location,omitempty"`
}

// PartitionBoundSpec is the bound of a partition: FOR VALUES IN (...), FROM
// (...) TO (...), WITH (MODULUS m, REMAINDER r) or DEFAULT.
//
//pgast:node
type PartitionBoundSpec struct {
	Strategy    string  `json:"strategy,omitempty"`
	IsDefault   bool    `json:"is_default,omitempty"`
	Modulus     int32   `json:"modulus,omitempty"`
	Remainder   int32   `json:"remainder,omitempty"`
	Listdatums  []*Node `json:"listdatums,omitempty"`
	Lowerdatums []*Node `json:"lowerdatums,omitempty"`
	Upperdatums []*Node `json:"upperdatums,omitempty"`
	Location    int32   `json:"location,omitempty"`
}

// PartitionCmd is the partition and bound of ALTER TABLE ATTACH PARTITION or
// DETACH PARTITION.
//
//pgast:node
type PartitionCmd struct {
	Name       *RangeVar           `json:"name,omitempty"`
	Bound      *PartitionBoundSpec `json:"bound,omitempty"`
	Concurrent bool                `json:"concurrent,omitempty"`
}

// AlterTableStmt is ALTER TABLE, ALTER INDEX, ALTER VIEW, ALTER SEQUENCE or
// ALTER TYPE with a list of commands.
//
//pgast:node
type AlterTableStmt struct {
	Relation  *RangeVar  `json:"relation,omitempty"`
	Cmds      []*Node    `json:"cmds,omitempty"`
	Objtype   ObjectType `json:"objtype,omitempty"`
	MissingOk bool       `json:"missing_ok,omitempty"`
}

// ReplicaIdentityStmt is the REPLICA IDENTITY setting of ALTER TABLE:
// DEFAULT, FULL, NOTHING or USING INDEX.
//
//pgast:node
type ReplicaIdentityStmt struct {
	IdentityType string `json:"identity_type,omitempty"`
	Name         string `json:"name,omitempty"`
}

// AlterTableCmd is one command of ALTER TABLE, such as ADD COLUMN, ALTER
// COLUMN TYPE or ADD CONSTRAINT.
//
//pgast:node
type AlterTableCmd struct {
	Subtype   AlterTableType `json:"subtype,omitempty"`
	Name      string         `json:"name,omitempty"`
	Num       int32          `json:"num,omitempty"`
	Newowner  *RoleSpec      `json:"newowner,omitempty"`
	Def       *Node          `json:"def,omitempty"`
	Behavior  DropBehavior   `json:"behavior,omitempty"`
	MissingOk bool           `json:"missing_ok,omitempty"`
	Recurse   bool           `json:"recurse,omitempty"`
}

// CreateStmt is CREATE TABLE with its columns, constraints, inheritance,
// partitioning and storage options.
//
//pgast:node
type CreateStmt struct {
	Relation       *RangeVar           `json:"relation,omitempty"`
	TableElts      []*Node             `json:"tableElts,omitempty"`
	InhRelations   []*Node             `json:"inhRelations,omitempty"`
	Partbound      *PartitionBoundSpec `json:"partbound,omitempty"`
	Partspec       *PartitionSpec      `json:"partspec,omitempty"`
	OfTypename     *TypeName           `json:"ofTypename,omitempty"`
	Constraints    []*Node             `json:"constraints,omitempty"`
	Options        []*Node             `json:"options,omitempty"`
	Oncommit       OnCommitAction      `json:"oncommit,omitempty"`
	Tablespacename string              `json:"tablespacename,omitempty"`
	AccessMethod   string              `json:"accessMethod,omitempty"`
	IfNotExists    bool                `json:"if_not_exists,omitempty"`
}

// Constraint is a column or table constraint: NOT NULL, DEFAULT, CHECK,
// PRIMARY KEY, UNIQUE, FOREIGN KEY, EXCLUDE, GENERATED and the like.
//
//pgast:node
type Constraint struct {
	Contype            ConstrType `json:"contype,omitempty"`
	Conname            string     `json:"conname,omitempty"`
	Deferrable         bool       `json:"deferrable,omitempty"`
	Initdeferred       bool       `json:"initdeferred,omitempty"`
	SkipValidation     bool       `json:"skip_validation,omitempty"`
	InitiallyValid     bool       `json:"initially_valid,omitempty"`
	IsNoInherit        bool       `json:"is_no_inherit,omitempty"`
	RawExpr            *Node      `json:"raw_expr,omitempty"`
	CookedExpr         string     `json:"cooked_expr,omitempty"`
	GeneratedWhen      string     `json:"generated_when,omitempty"`
	Inhcount           int32      `json:"inhcount,omitempty"`
	NullsNotDistinct   bool       `json:"nulls_not_distinct,omitempty"`
	Keys               []*Node    `json:"keys,omitempty"`
	Including          []*Node    `json:"including,omitempty"`
	Exclusions         []*Node    `json:"exclusions,omitempty"`
	Options            []*Node    `json:"options,omitempty"`
	Indexname          string     `json:"indexname,omitempty"`
	Indexspace         string     `json:"indexspace,omitempty"`
	ResetDefaultTblspc bool       `json:"reset_default_tblspc,omitempty"`
	AccessMethod       string     `json:"access_method,omitempty"`
	WhereClause        *Node      `json:"where_clause,omitempty"`
	Pktable            *RangeVar  `json:"pktable,omitempty"`
	FkAttrs            []*Node    `json:"fk_attrs,omitempty"`
	PkAttrs            []*Node    `json:"pk_attrs,omitempty"`
	FkMatchtype        string     `json:"fk_matchtype,omitempty"`
	FkUpdAction        string     `json:"fk_upd_action,omitempty"`
	FkDelAction        string     `json:"fk_del_action,omitempty"`
	FkDelSetCols       []*Node    `json:"fk_del_set_cols,omitempty"`
	OldConpfeqop       []*Node    `json:"old_conpfeqop,omitempty"`
	OldPktableOid      uint32     `json:"old_pktable_oid,omitempty"`
	Location           int32      `json:"location,omitempty"`
}

// CreateForeignTableStmt is CREATE FOREIGN TABLE: a CREATE TABLE with a
// server and options.
//
//pgast:node
type CreateForeignTableStmt struct {
	BaseStmt   *CreateStmt `json:"base,omitempty"`
	Servername string      `json:"servername,omitempty"`
	Options    []*Node     `json:"options,omitempty"`
}

// IndexStmt is CREATE INDEX, or the index that a PRIMARY KEY or UNIQUE
// constraint makes.
//
//pgast:node
type IndexStmt struct {
	Idxname                     string    `json:"idxname,omitempty"`
	Relation                    *RangeVar `json:"relation,omitempty"`
	AccessMethod                string    `json:"accessMethod,omitempty"`
	TableSpace                  string    `json:"tableSpace,omitempty"`
	IndexParams                 []*Node   `json:"indexParams,omitempty"`
	IndexIncludingParams        []*Node   `json:"indexIncludingParams,omitempty"`
	Options                     []*Node   `json:"options,omitempty"`
	WhereClause                 *Node     `json:"whereClause,omitempty"`
	ExcludeOpNames              []*Node   `json:"excludeOpNames,omitempty"`
	Idxcomment                  string    `json:"idxcomment,omitempty"`
	IndexOid                    uint32    `json:"indexOid,omitempty"`
	OldNumber                   uint32    `json:"oldNumber,omitempty"`
	OldCreateSubid              uint32    `json:"oldCreateSubid,omitempty"`
	OldFirstRelfilelocatorSubid uint32    `json:"oldFirstRelfilelocatorSubid,omitempty"`
	Unique                      bool      `json:"unique,omitempty"`
	NullsNotDistinct            bool      `json:"nulls_not_distinct,omitempty"`
	Primary                     bool      `json:"primary,omitempty"`
	Isconstraint                bool      `json:"isconstraint,omitempty"`
	Deferrable                  bool      `json:"deferrable,omitempty"`
	Initdeferred                bool      `json:"initdeferred,omitempty"`
	Transformed                 bool      `json:"transformed,omitempty"`
	Concurrent                  bool      `json:"concurrent,omitempty"`
	IfNotExists                 bool      `json:"if_not_exists,omitempty"`
	ResetDefaultTblspc          bool      `json:"reset_default_tblspc,omitempty"`
}
