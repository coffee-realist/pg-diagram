package pgast

// Enumerations: the kinds and options that nodes hold as numbers.

// SortByDir is the order of a SortBy or IndexElem: ASC, DESC or USING an
// operator.
type SortByDir int32

// Values of SortByDir. The JSON writes each by its name without the
// SortByDir_ prefix.
const (
	SortByDir_SORT_BY_DIR_UNDEFINED SortByDir = 0
	SortByDir_SORTBY_DEFAULT        SortByDir = 1
	SortByDir_SORTBY_ASC            SortByDir = 2
	SortByDir_SORTBY_DESC           SortByDir = 3
	SortByDir_SORTBY_USING          SortByDir = 4
)

// SortByNulls is the NULLS FIRST or NULLS LAST of a SortBy or IndexElem.
type SortByNulls int32

// Values of SortByNulls. The JSON writes each by its name without the
// SortByNulls_ prefix.
const (
	SortByNulls_SORT_BY_NULLS_UNDEFINED SortByNulls = 0
	SortByNulls_SORTBY_NULLS_DEFAULT    SortByNulls = 1
	SortByNulls_SORTBY_NULLS_FIRST      SortByNulls = 2
	SortByNulls_SORTBY_NULLS_LAST       SortByNulls = 3
)

// A_Expr_Kind tells which construct an A_Expr stands for.
type A_Expr_Kind int32

// Values of A_Expr_Kind. The JSON writes each by its name without the
// A_Expr_Kind_ prefix.
const (
	A_Expr_Kind_A_EXPR_KIND_UNDEFINED A_Expr_Kind = 0
	A_Expr_Kind_AEXPR_OP              A_Expr_Kind = 1
	A_Expr_Kind_AEXPR_OP_ANY          A_Expr_Kind = 2
	A_Expr_Kind_AEXPR_OP_ALL          A_Expr_Kind = 3
	A_Expr_Kind_AEXPR_DISTINCT        A_Expr_Kind = 4
	A_Expr_Kind_AEXPR_NOT_DISTINCT    A_Expr_Kind = 5
	A_Expr_Kind_AEXPR_NULLIF          A_Expr_Kind = 6
	A_Expr_Kind_AEXPR_IN              A_Expr_Kind = 7
	A_Expr_Kind_AEXPR_LIKE            A_Expr_Kind = 8
	A_Expr_Kind_AEXPR_ILIKE           A_Expr_Kind = 9
	A_Expr_Kind_AEXPR_SIMILAR         A_Expr_Kind = 10
	A_Expr_Kind_AEXPR_BETWEEN         A_Expr_Kind = 11
	A_Expr_Kind_AEXPR_NOT_BETWEEN     A_Expr_Kind = 12
	A_Expr_Kind_AEXPR_BETWEEN_SYM     A_Expr_Kind = 13
	A_Expr_Kind_AEXPR_NOT_BETWEEN_SYM A_Expr_Kind = 14
)

// RoleSpecType tells which role a RoleSpec names.
type RoleSpecType int32

// Values of RoleSpecType. The JSON writes each by its name without the
// RoleSpecType_ prefix.
const (
	RoleSpecType_ROLE_SPEC_TYPE_UNDEFINED RoleSpecType = 0
	RoleSpecType_ROLESPEC_CSTRING         RoleSpecType = 1
	RoleSpecType_ROLESPEC_CURRENT_ROLE    RoleSpecType = 2
	RoleSpecType_ROLESPEC_CURRENT_USER    RoleSpecType = 3
	RoleSpecType_ROLESPEC_SESSION_USER    RoleSpecType = 4
	RoleSpecType_ROLESPEC_PUBLIC          RoleSpecType = 5
)

// DefElemAction is what ALTER ... OPTIONS does with a DefElem: SET, ADD or
// DROP.
type DefElemAction int32

// Values of DefElemAction. The JSON writes each by its name without the
// DefElemAction_ prefix.
const (
	DefElemAction_DEF_ELEM_ACTION_UNDEFINED DefElemAction = 0
	DefElemAction_DEFELEM_UNSPEC            DefElemAction = 1
	DefElemAction_DEFELEM_SET               DefElemAction = 2
	DefElemAction_DEFELEM_ADD               DefElemAction = 3
	DefElemAction_DEFELEM_DROP              DefElemAction = 4
)

// PartitionStrategy is the method of a PartitionSpec: LIST, RANGE or HASH.
type PartitionStrategy int32

// Values of PartitionStrategy. The JSON writes each by its name without the
// PartitionStrategy_ prefix.
const (
	PartitionStrategy_PARTITION_STRATEGY_UNDEFINED PartitionStrategy = 0
	PartitionStrategy_PARTITION_STRATEGY_LIST      PartitionStrategy = 1
	PartitionStrategy_PARTITION_STRATEGY_RANGE     PartitionStrategy = 2
	PartitionStrategy_PARTITION_STRATEGY_HASH      PartitionStrategy = 3
)

// GroupingSetKind tells which form a GroupingSet has.
type GroupingSetKind int32

// Values of GroupingSetKind. The JSON writes each by its name without the
// GroupingSetKind_ prefix.
const (
	GroupingSetKind_GROUPING_SET_KIND_UNDEFINED GroupingSetKind = 0
	GroupingSetKind_GROUPING_SET_EMPTY          GroupingSetKind = 1
	GroupingSetKind_GROUPING_SET_SIMPLE         GroupingSetKind = 2
	GroupingSetKind_GROUPING_SET_ROLLUP         GroupingSetKind = 3
	GroupingSetKind_GROUPING_SET_CUBE           GroupingSetKind = 4
	GroupingSetKind_GROUPING_SET_SETS           GroupingSetKind = 5
)

// CTEMaterialize is the [NOT] MATERIALIZED setting of a CommonTableExpr.
type CTEMaterialize int32

// Values of CTEMaterialize. The JSON writes each by its name without the
// CTEMaterialize_ prefix.
const (
	CTEMaterialize_CTEMATERIALIZE_UNDEFINED CTEMaterialize = 0
	CTEMaterialize_CTEMaterializeDefault    CTEMaterialize = 1
	CTEMaterialize_CTEMaterializeAlways     CTEMaterialize = 2
	CTEMaterialize_CTEMaterializeNever      CTEMaterialize = 3
)

// JsonQuotes is the KEEP QUOTES or OMIT QUOTES setting of JSON_QUERY.
type JsonQuotes int32

// Values of JsonQuotes. The JSON writes each by its name without the
// JsonQuotes_ prefix.
const (
	JsonQuotes_JSON_QUOTES_UNDEFINED JsonQuotes = 0
	JsonQuotes_JS_QUOTES_UNSPEC      JsonQuotes = 1
	JsonQuotes_JS_QUOTES_KEEP        JsonQuotes = 2
	JsonQuotes_JS_QUOTES_OMIT        JsonQuotes = 3
)

// JsonTableColumnType tells which kind of JSON_TABLE column a JsonTableColumn
// is.
type JsonTableColumnType int32

// Values of JsonTableColumnType. The JSON writes each by its name without the
// JsonTableColumnType_ prefix.
const (
	JsonTableColumnType_JSON_TABLE_COLUMN_TYPE_UNDEFINED JsonTableColumnType = 0
	JsonTableColumnType_JTC_FOR_ORDINALITY               JsonTableColumnType = 1
	JsonTableColumnType_JTC_REGULAR                      JsonTableColumnType = 2
	JsonTableColumnType_JTC_EXISTS                       JsonTableColumnType = 3
	JsonTableColumnType_JTC_FORMATTED                    JsonTableColumnType = 4
	JsonTableColumnType_JTC_NESTED                       JsonTableColumnType = 5
)

// SetOperation is the set operation of a SelectStmt, or none for a plain
// SELECT.
type SetOperation int32

// Values of SetOperation. The JSON writes each by its name without the
// SetOperation_ prefix.
const (
	SetOperation_SET_OPERATION_UNDEFINED SetOperation = 0
	SetOperation_SETOP_NONE              SetOperation = 1
	SetOperation_SETOP_UNION             SetOperation = 2
	SetOperation_SETOP_INTERSECT         SetOperation = 3
	SetOperation_SETOP_EXCEPT            SetOperation = 4
)

// ObjectType is the kind of object a statement acts on, as in COMMENT ON
// TABLE or ALTER INDEX.
type ObjectType int32

// Values of ObjectType. The JSON writes each by its name without the
// ObjectType_ prefix.
const (
	ObjectType_OBJECT_TYPE_UNDEFINED        ObjectType = 0
	ObjectType_OBJECT_ACCESS_METHOD         ObjectType = 1
	ObjectType_OBJECT_AGGREGATE             ObjectType = 2
	ObjectType_OBJECT_AMOP                  ObjectType = 3
	ObjectType_OBJECT_AMPROC                ObjectType = 4
	ObjectType_OBJECT_ATTRIBUTE             ObjectType = 5
	ObjectType_OBJECT_CAST                  ObjectType = 6
	ObjectType_OBJECT_COLUMN                ObjectType = 7
	ObjectType_OBJECT_COLLATION             ObjectType = 8
	ObjectType_OBJECT_CONVERSION            ObjectType = 9
	ObjectType_OBJECT_DATABASE              ObjectType = 10
	ObjectType_OBJECT_DEFAULT               ObjectType = 11
	ObjectType_OBJECT_DEFACL                ObjectType = 12
	ObjectType_OBJECT_DOMAIN                ObjectType = 13
	ObjectType_OBJECT_DOMCONSTRAINT         ObjectType = 14
	ObjectType_OBJECT_EVENT_TRIGGER         ObjectType = 15
	ObjectType_OBJECT_EXTENSION             ObjectType = 16
	ObjectType_OBJECT_FDW                   ObjectType = 17
	ObjectType_OBJECT_FOREIGN_SERVER        ObjectType = 18
	ObjectType_OBJECT_FOREIGN_TABLE         ObjectType = 19
	ObjectType_OBJECT_FUNCTION              ObjectType = 20
	ObjectType_OBJECT_INDEX                 ObjectType = 21
	ObjectType_OBJECT_LANGUAGE              ObjectType = 22
	ObjectType_OBJECT_LARGEOBJECT           ObjectType = 23
	ObjectType_OBJECT_MATVIEW               ObjectType = 24
	ObjectType_OBJECT_OPCLASS               ObjectType = 25
	ObjectType_OBJECT_OPERATOR              ObjectType = 26
	ObjectType_OBJECT_OPFAMILY              ObjectType = 27
	ObjectType_OBJECT_PARAMETER_ACL         ObjectType = 28
	ObjectType_OBJECT_POLICY                ObjectType = 29
	ObjectType_OBJECT_PROCEDURE             ObjectType = 30
	ObjectType_OBJECT_PUBLICATION           ObjectType = 31
	ObjectType_OBJECT_PUBLICATION_NAMESPACE ObjectType = 32
	ObjectType_OBJECT_PUBLICATION_REL       ObjectType = 33
	ObjectType_OBJECT_ROLE                  ObjectType = 34
	ObjectType_OBJECT_ROUTINE               ObjectType = 35
	ObjectType_OBJECT_RULE                  ObjectType = 36
	ObjectType_OBJECT_SCHEMA                ObjectType = 37
	ObjectType_OBJECT_SEQUENCE              ObjectType = 38
	ObjectType_OBJECT_SUBSCRIPTION          ObjectType = 39
	ObjectType_OBJECT_STATISTIC_EXT         ObjectType = 40
	ObjectType_OBJECT_TABCONSTRAINT         ObjectType = 41
	ObjectType_OBJECT_TABLE                 ObjectType = 42
	ObjectType_OBJECT_TABLESPACE            ObjectType = 43
	ObjectType_OBJECT_TRANSFORM             ObjectType = 44
	ObjectType_OBJECT_TRIGGER               ObjectType = 45
	ObjectType_OBJECT_TSCONFIGURATION       ObjectType = 46
	ObjectType_OBJECT_TSDICTIONARY          ObjectType = 47
	ObjectType_OBJECT_TSPARSER              ObjectType = 48
	ObjectType_OBJECT_TSTEMPLATE            ObjectType = 49
	ObjectType_OBJECT_TYPE                  ObjectType = 50
	ObjectType_OBJECT_USER_MAPPING          ObjectType = 51
	ObjectType_OBJECT_VIEW                  ObjectType = 52
)

// DropBehavior is RESTRICT or CASCADE.
type DropBehavior int32

// Values of DropBehavior. The JSON writes each by its name without the
// DropBehavior_ prefix.
const (
	DropBehavior_DROP_BEHAVIOR_UNDEFINED DropBehavior = 0
	DropBehavior_DROP_RESTRICT           DropBehavior = 1
	DropBehavior_DROP_CASCADE            DropBehavior = 2
)

// AlterTableType tells which command an AlterTableCmd is.
type AlterTableType int32

// Values of AlterTableType. The JSON writes each by its name without the
// AlterTableType_ prefix.
const (
	AlterTableType_ALTER_TABLE_TYPE_UNDEFINED   AlterTableType = 0
	AlterTableType_AT_AddColumn                 AlterTableType = 1
	AlterTableType_AT_AddColumnToView           AlterTableType = 2
	AlterTableType_AT_ColumnDefault             AlterTableType = 3
	AlterTableType_AT_CookedColumnDefault       AlterTableType = 4
	AlterTableType_AT_DropNotNull               AlterTableType = 5
	AlterTableType_AT_SetNotNull                AlterTableType = 6
	AlterTableType_AT_SetExpression             AlterTableType = 7
	AlterTableType_AT_DropExpression            AlterTableType = 8
	AlterTableType_AT_CheckNotNull              AlterTableType = 9
	AlterTableType_AT_SetStatistics             AlterTableType = 10
	AlterTableType_AT_SetOptions                AlterTableType = 11
	AlterTableType_AT_ResetOptions              AlterTableType = 12
	AlterTableType_AT_SetStorage                AlterTableType = 13
	AlterTableType_AT_SetCompression            AlterTableType = 14
	AlterTableType_AT_DropColumn                AlterTableType = 15
	AlterTableType_AT_AddIndex                  AlterTableType = 16
	AlterTableType_AT_ReAddIndex                AlterTableType = 17
	AlterTableType_AT_AddConstraint             AlterTableType = 18
	AlterTableType_AT_ReAddConstraint           AlterTableType = 19
	AlterTableType_AT_ReAddDomainConstraint     AlterTableType = 20
	AlterTableType_AT_AlterConstraint           AlterTableType = 21
	AlterTableType_AT_ValidateConstraint        AlterTableType = 22
	AlterTableType_AT_AddIndexConstraint        AlterTableType = 23
	AlterTableType_AT_DropConstraint            AlterTableType = 24
	AlterTableType_AT_ReAddComment              AlterTableType = 25
	AlterTableType_AT_AlterColumnType           AlterTableType = 26
	AlterTableType_AT_AlterColumnGenericOptions AlterTableType = 27
	AlterTableType_AT_ChangeOwner               AlterTableType = 28
	AlterTableType_AT_ClusterOn                 AlterTableType = 29
	AlterTableType_AT_DropCluster               AlterTableType = 30
	AlterTableType_AT_SetLogged                 AlterTableType = 31
	AlterTableType_AT_SetUnLogged               AlterTableType = 32
	AlterTableType_AT_DropOids                  AlterTableType = 33
	AlterTableType_AT_SetAccessMethod           AlterTableType = 34
	AlterTableType_AT_SetTableSpace             AlterTableType = 35
	AlterTableType_AT_SetRelOptions             AlterTableType = 36
	AlterTableType_AT_ResetRelOptions           AlterTableType = 37
	AlterTableType_AT_ReplaceRelOptions         AlterTableType = 38
	AlterTableType_AT_EnableTrig                AlterTableType = 39
	AlterTableType_AT_EnableAlwaysTrig          AlterTableType = 40
	AlterTableType_AT_EnableReplicaTrig         AlterTableType = 41
	AlterTableType_AT_DisableTrig               AlterTableType = 42
	AlterTableType_AT_EnableTrigAll             AlterTableType = 43
	AlterTableType_AT_DisableTrigAll            AlterTableType = 44
	AlterTableType_AT_EnableTrigUser            AlterTableType = 45
	AlterTableType_AT_DisableTrigUser           AlterTableType = 46
	AlterTableType_AT_EnableRule                AlterTableType = 47
	AlterTableType_AT_EnableAlwaysRule          AlterTableType = 48
	AlterTableType_AT_EnableReplicaRule         AlterTableType = 49
	AlterTableType_AT_DisableRule               AlterTableType = 50
	AlterTableType_AT_AddInherit                AlterTableType = 51
	AlterTableType_AT_DropInherit               AlterTableType = 52
	AlterTableType_AT_AddOf                     AlterTableType = 53
	AlterTableType_AT_DropOf                    AlterTableType = 54
	AlterTableType_AT_ReplicaIdentity           AlterTableType = 55
	AlterTableType_AT_EnableRowSecurity         AlterTableType = 56
	AlterTableType_AT_DisableRowSecurity        AlterTableType = 57
	AlterTableType_AT_ForceRowSecurity          AlterTableType = 58
	AlterTableType_AT_NoForceRowSecurity        AlterTableType = 59
	AlterTableType_AT_GenericOptions            AlterTableType = 60
	AlterTableType_AT_AttachPartition           AlterTableType = 61
	AlterTableType_AT_DetachPartition           AlterTableType = 62
	AlterTableType_AT_DetachPartitionFinalize   AlterTableType = 63
	AlterTableType_AT_AddIdentity               AlterTableType = 64
	AlterTableType_AT_SetIdentity               AlterTableType = 65
	AlterTableType_AT_DropIdentity              AlterTableType = 66
	AlterTableType_AT_ReAddStatistics           AlterTableType = 67
)

// GrantTargetType tells whether a GrantStmt names objects, all objects in
// schemas, or default privileges.
type GrantTargetType int32

// Values of GrantTargetType. The JSON writes each by its name without the
// GrantTargetType_ prefix.
const (
	GrantTargetType_GRANT_TARGET_TYPE_UNDEFINED GrantTargetType = 0
	GrantTargetType_ACL_TARGET_OBJECT           GrantTargetType = 1
	GrantTargetType_ACL_TARGET_ALL_IN_SCHEMA    GrantTargetType = 2
	GrantTargetType_ACL_TARGET_DEFAULTS         GrantTargetType = 3
)

// VariableSetKind tells which form of SET or RESET a VariableSetStmt is.
type VariableSetKind int32

// Values of VariableSetKind. The JSON writes each by its name without the
// VariableSetKind_ prefix.
const (
	VariableSetKind_VARIABLE_SET_KIND_UNDEFINED VariableSetKind = 0
	VariableSetKind_VAR_SET_VALUE               VariableSetKind = 1
	VariableSetKind_VAR_SET_DEFAULT             VariableSetKind = 2
	VariableSetKind_VAR_SET_CURRENT             VariableSetKind = 3
	VariableSetKind_VAR_SET_MULTI               VariableSetKind = 4
	VariableSetKind_VAR_RESET                   VariableSetKind = 5
	VariableSetKind_VAR_RESET_ALL               VariableSetKind = 6
)

// ConstrType tells which kind of constraint a Constraint is.
type ConstrType int32

// Values of ConstrType. The JSON writes each by its name without the
// ConstrType_ prefix.
const (
	ConstrType_CONSTR_TYPE_UNDEFINED      ConstrType = 0
	ConstrType_CONSTR_NULL                ConstrType = 1
	ConstrType_CONSTR_NOTNULL             ConstrType = 2
	ConstrType_CONSTR_DEFAULT             ConstrType = 3
	ConstrType_CONSTR_IDENTITY            ConstrType = 4
	ConstrType_CONSTR_GENERATED           ConstrType = 5
	ConstrType_CONSTR_CHECK               ConstrType = 6
	ConstrType_CONSTR_PRIMARY             ConstrType = 7
	ConstrType_CONSTR_UNIQUE              ConstrType = 8
	ConstrType_CONSTR_EXCLUSION           ConstrType = 9
	ConstrType_CONSTR_FOREIGN             ConstrType = 10
	ConstrType_CONSTR_ATTR_DEFERRABLE     ConstrType = 11
	ConstrType_CONSTR_ATTR_NOT_DEFERRABLE ConstrType = 12
	ConstrType_CONSTR_ATTR_DEFERRED       ConstrType = 13
	ConstrType_CONSTR_ATTR_IMMEDIATE      ConstrType = 14
)

// ViewCheckOption is the WITH [LOCAL | CASCADED] CHECK OPTION of a view.
type ViewCheckOption int32

// Values of ViewCheckOption. The JSON writes each by its name without the
// ViewCheckOption_ prefix.
const (
	ViewCheckOption_VIEW_CHECK_OPTION_UNDEFINED ViewCheckOption = 0
	ViewCheckOption_NO_CHECK_OPTION             ViewCheckOption = 1
	ViewCheckOption_LOCAL_CHECK_OPTION          ViewCheckOption = 2
	ViewCheckOption_CASCADED_CHECK_OPTION       ViewCheckOption = 3
)

// OnCommitAction is the ON COMMIT clause of a temporary table.
type OnCommitAction int32

// Values of OnCommitAction. The JSON writes each by its name without the
// OnCommitAction_ prefix.
const (
	OnCommitAction_ON_COMMIT_ACTION_UNDEFINED OnCommitAction = 0
	OnCommitAction_ONCOMMIT_NOOP              OnCommitAction = 1
	OnCommitAction_ONCOMMIT_PRESERVE_ROWS     OnCommitAction = 2
	OnCommitAction_ONCOMMIT_DELETE_ROWS       OnCommitAction = 3
	OnCommitAction_ONCOMMIT_DROP              OnCommitAction = 4
)

// CoercionForm tells how a function call or cast is written in SQL.
type CoercionForm int32

// Values of CoercionForm. The JSON writes each by its name without the
// CoercionForm_ prefix.
const (
	CoercionForm_COERCION_FORM_UNDEFINED CoercionForm = 0
	CoercionForm_COERCE_EXPLICIT_CALL    CoercionForm = 1
	CoercionForm_COERCE_EXPLICIT_CAST    CoercionForm = 2
	CoercionForm_COERCE_IMPLICIT_CAST    CoercionForm = 3
	CoercionForm_COERCE_SQL_SYNTAX       CoercionForm = 4
)

// BoolExprType is the operator of a BoolExpr: AND, OR or NOT.
type BoolExprType int32

// Values of BoolExprType. The JSON writes each by its name without the
// BoolExprType_ prefix.
const (
	BoolExprType_BOOL_EXPR_TYPE_UNDEFINED BoolExprType = 0
	BoolExprType_AND_EXPR                 BoolExprType = 1
	BoolExprType_OR_EXPR                  BoolExprType = 2
	BoolExprType_NOT_EXPR                 BoolExprType = 3
)

// SubLinkType tells which kind of subquery a SubLink is.
type SubLinkType int32

// Values of SubLinkType. The JSON writes each by its name without the
// SubLinkType_ prefix.
const (
	SubLinkType_SUB_LINK_TYPE_UNDEFINED SubLinkType = 0
	SubLinkType_EXISTS_SUBLINK          SubLinkType = 1
	SubLinkType_ALL_SUBLINK             SubLinkType = 2
	SubLinkType_ANY_SUBLINK             SubLinkType = 3
	SubLinkType_ROWCOMPARE_SUBLINK      SubLinkType = 4
	SubLinkType_EXPR_SUBLINK            SubLinkType = 5
	SubLinkType_MULTIEXPR_SUBLINK       SubLinkType = 6
	SubLinkType_ARRAY_SUBLINK           SubLinkType = 7
	SubLinkType_CTE_SUBLINK             SubLinkType = 8
)

// MinMaxOp is the function of a MinMaxExpr: GREATEST or LEAST.
type MinMaxOp int32

// Values of MinMaxOp. The JSON writes each by its name without the MinMaxOp_
// prefix.
const (
	MinMaxOp_MIN_MAX_OP_UNDEFINED MinMaxOp = 0
	MinMaxOp_IS_GREATEST          MinMaxOp = 1
	MinMaxOp_IS_LEAST             MinMaxOp = 2
)

// SQLValueFunctionOp tells which function a SQLValueFunction is.
type SQLValueFunctionOp int32

// Values of SQLValueFunctionOp. The JSON writes each by its name without the
// SQLValueFunctionOp_ prefix.
const (
	SQLValueFunctionOp_SQLVALUE_FUNCTION_OP_UNDEFINED SQLValueFunctionOp = 0
	SQLValueFunctionOp_SVFOP_CURRENT_DATE             SQLValueFunctionOp = 1
	SQLValueFunctionOp_SVFOP_CURRENT_TIME             SQLValueFunctionOp = 2
	SQLValueFunctionOp_SVFOP_CURRENT_TIME_N           SQLValueFunctionOp = 3
	SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP        SQLValueFunctionOp = 4
	SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP_N      SQLValueFunctionOp = 5
	SQLValueFunctionOp_SVFOP_LOCALTIME                SQLValueFunctionOp = 6
	SQLValueFunctionOp_SVFOP_LOCALTIME_N              SQLValueFunctionOp = 7
	SQLValueFunctionOp_SVFOP_LOCALTIMESTAMP           SQLValueFunctionOp = 8
	SQLValueFunctionOp_SVFOP_LOCALTIMESTAMP_N         SQLValueFunctionOp = 9
	SQLValueFunctionOp_SVFOP_CURRENT_ROLE             SQLValueFunctionOp = 10
	SQLValueFunctionOp_SVFOP_CURRENT_USER             SQLValueFunctionOp = 11
	SQLValueFunctionOp_SVFOP_USER                     SQLValueFunctionOp = 12
	SQLValueFunctionOp_SVFOP_SESSION_USER             SQLValueFunctionOp = 13
	SQLValueFunctionOp_SVFOP_CURRENT_CATALOG          SQLValueFunctionOp = 14
	SQLValueFunctionOp_SVFOP_CURRENT_SCHEMA           SQLValueFunctionOp = 15
)

// XmlExprOp tells which SQL/XML function an XmlExpr is.
type XmlExprOp int32

// Values of XmlExprOp. The JSON writes each by its name without the
// XmlExprOp_ prefix.
const (
	XmlExprOp_XML_EXPR_OP_UNDEFINED XmlExprOp = 0
	XmlExprOp_IS_XMLCONCAT          XmlExprOp = 1
	XmlExprOp_IS_XMLELEMENT         XmlExprOp = 2
	XmlExprOp_IS_XMLFOREST          XmlExprOp = 3
	XmlExprOp_IS_XMLPARSE           XmlExprOp = 4
	XmlExprOp_IS_XMLPI              XmlExprOp = 5
	XmlExprOp_IS_XMLROOT            XmlExprOp = 6
	XmlExprOp_IS_XMLSERIALIZE       XmlExprOp = 7
	XmlExprOp_IS_DOCUMENT           XmlExprOp = 8
)

// XmlOptionType is DOCUMENT or CONTENT in XMLPARSE and XMLSERIALIZE.
type XmlOptionType int32

// Values of XmlOptionType. The JSON writes each by its name without the
// XmlOptionType_ prefix.
const (
	XmlOptionType_XML_OPTION_TYPE_UNDEFINED XmlOptionType = 0
	XmlOptionType_XMLOPTION_DOCUMENT        XmlOptionType = 1
	XmlOptionType_XMLOPTION_CONTENT         XmlOptionType = 2
)

// JsonEncoding is the ENCODING of a JsonFormat.
type JsonEncoding int32

// Values of JsonEncoding. The JSON writes each by its name without the
// JsonEncoding_ prefix.
const (
	JsonEncoding_JSON_ENCODING_UNDEFINED JsonEncoding = 0
	JsonEncoding_JS_ENC_DEFAULT          JsonEncoding = 1
	JsonEncoding_JS_ENC_UTF8             JsonEncoding = 2
	JsonEncoding_JS_ENC_UTF16            JsonEncoding = 3
	JsonEncoding_JS_ENC_UTF32            JsonEncoding = 4
)

// JsonFormatType is the format of a JsonFormat: JSON or JSONB.
type JsonFormatType int32

// Values of JsonFormatType. The JSON writes each by its name without the
// JsonFormatType_ prefix.
const (
	JsonFormatType_JSON_FORMAT_TYPE_UNDEFINED JsonFormatType = 0
	JsonFormatType_JS_FORMAT_DEFAULT          JsonFormatType = 1
	JsonFormatType_JS_FORMAT_JSON             JsonFormatType = 2
	JsonFormatType_JS_FORMAT_JSONB            JsonFormatType = 3
)

// JsonValueType is the item type an IS JSON predicate tests for.
type JsonValueType int32

// Values of JsonValueType. The JSON writes each by its name without the
// JsonValueType_ prefix.
const (
	JsonValueType_JSON_VALUE_TYPE_UNDEFINED JsonValueType = 0
	JsonValueType_JS_TYPE_ANY               JsonValueType = 1
	JsonValueType_JS_TYPE_OBJECT            JsonValueType = 2
	JsonValueType_JS_TYPE_ARRAY             JsonValueType = 3
	JsonValueType_JS_TYPE_SCALAR            JsonValueType = 4
)

// JsonWrapper is the WITH or WITHOUT [CONDITIONAL | UNCONDITIONAL] WRAPPER
// setting of JSON_QUERY.
type JsonWrapper int32

// Values of JsonWrapper. The JSON writes each by its name without the
// JsonWrapper_ prefix.
const (
	JsonWrapper_JSON_WRAPPER_UNDEFINED JsonWrapper = 0
	JsonWrapper_JSW_UNSPEC             JsonWrapper = 1
	JsonWrapper_JSW_NONE               JsonWrapper = 2
	JsonWrapper_JSW_CONDITIONAL        JsonWrapper = 3
	JsonWrapper_JSW_UNCONDITIONAL      JsonWrapper = 4
)

// JsonBehaviorType tells which ON EMPTY or ON ERROR behaviour a JsonBehavior
// is.
type JsonBehaviorType int32

// Values of JsonBehaviorType. The JSON writes each by its name without the
// JsonBehaviorType_ prefix.
const (
	JsonBehaviorType_JSON_BEHAVIOR_TYPE_UNDEFINED JsonBehaviorType = 0
	JsonBehaviorType_JSON_BEHAVIOR_NULL           JsonBehaviorType = 1
	JsonBehaviorType_JSON_BEHAVIOR_ERROR          JsonBehaviorType = 2
	JsonBehaviorType_JSON_BEHAVIOR_EMPTY          JsonBehaviorType = 3
	JsonBehaviorType_JSON_BEHAVIOR_TRUE           JsonBehaviorType = 4
	JsonBehaviorType_JSON_BEHAVIOR_FALSE          JsonBehaviorType = 5
	JsonBehaviorType_JSON_BEHAVIOR_UNKNOWN        JsonBehaviorType = 6
	JsonBehaviorType_JSON_BEHAVIOR_EMPTY_ARRAY    JsonBehaviorType = 7
	JsonBehaviorType_JSON_BEHAVIOR_EMPTY_OBJECT   JsonBehaviorType = 8
	JsonBehaviorType_JSON_BEHAVIOR_DEFAULT        JsonBehaviorType = 9
)

// JsonExprOp tells which SQL/JSON query function a JsonFuncExpr is.
type JsonExprOp int32

// Values of JsonExprOp. The JSON writes each by its name without the
// JsonExprOp_ prefix.
const (
	JsonExprOp_JSON_EXPR_OP_UNDEFINED JsonExprOp = 0
	JsonExprOp_JSON_EXISTS_OP         JsonExprOp = 1
	JsonExprOp_JSON_QUERY_OP          JsonExprOp = 2
	JsonExprOp_JSON_VALUE_OP          JsonExprOp = 3
	JsonExprOp_JSON_TABLE_OP          JsonExprOp = 4
)

// NullTestType is IS NULL or IS NOT NULL.
type NullTestType int32

// Values of NullTestType. The JSON writes each by its name without the
// NullTestType_ prefix.
const (
	NullTestType_NULL_TEST_TYPE_UNDEFINED NullTestType = 0
	NullTestType_IS_NULL                  NullTestType = 1
	NullTestType_IS_NOT_NULL              NullTestType = 2
)

// BoolTestType tells which test a BooleanTest makes.
type BoolTestType int32

// Values of BoolTestType. The JSON writes each by its name without the
// BoolTestType_ prefix.
const (
	BoolTestType_BOOL_TEST_TYPE_UNDEFINED BoolTestType = 0
	BoolTestType_IS_TRUE                  BoolTestType = 1
	BoolTestType_IS_NOT_TRUE              BoolTestType = 2
	BoolTestType_IS_FALSE                 BoolTestType = 3
	BoolTestType_IS_NOT_FALSE             BoolTestType = 4
	BoolTestType_IS_UNKNOWN               BoolTestType = 5
	BoolTestType_IS_NOT_UNKNOWN           BoolTestType = 6
)

// JoinType is the kind of a JoinExpr: INNER, LEFT, FULL, RIGHT and the like.
type JoinType int32

// Values of JoinType. The JSON writes each by its name without the JoinType_
// prefix.
const (
	JoinType_JOIN_TYPE_UNDEFINED JoinType = 0
	JoinType_JOIN_INNER          JoinType = 1
	JoinType_JOIN_LEFT           JoinType = 2
	JoinType_JOIN_FULL           JoinType = 3
	JoinType_JOIN_RIGHT          JoinType = 4
	JoinType_JOIN_SEMI           JoinType = 5
	JoinType_JOIN_ANTI           JoinType = 6
	JoinType_JOIN_RIGHT_ANTI     JoinType = 7
	JoinType_JOIN_UNIQUE_OUTER   JoinType = 8
	JoinType_JOIN_UNIQUE_INNER   JoinType = 9
)

// LimitOption is how a SelectStmt limits its rows: by a count (LIMIT or FETCH
// ... ONLY), by FETCH ... WITH TIES, or not at all.
type LimitOption int32

// Values of LimitOption. The JSON writes each by its name without the
// LimitOption_ prefix.
const (
	LimitOption_LIMIT_OPTION_UNDEFINED LimitOption = 0
	LimitOption_LIMIT_OPTION_DEFAULT   LimitOption = 1
	LimitOption_LIMIT_OPTION_COUNT     LimitOption = 2
	LimitOption_LIMIT_OPTION_WITH_TIES LimitOption = 3
)

// LockClauseStrength is the lock a LockingClause takes: FOR KEY SHARE, SHARE,
// NO KEY UPDATE or UPDATE.
type LockClauseStrength int32

// Values of LockClauseStrength. The JSON writes each by its name without the
// LockClauseStrength_ prefix.
const (
	LockClauseStrength_LOCK_CLAUSE_STRENGTH_UNDEFINED LockClauseStrength = 0
	LockClauseStrength_LCS_NONE                       LockClauseStrength = 1
	LockClauseStrength_LCS_FORKEYSHARE                LockClauseStrength = 2
	LockClauseStrength_LCS_FORSHARE                   LockClauseStrength = 3
	LockClauseStrength_LCS_FORNOKEYUPDATE             LockClauseStrength = 4
	LockClauseStrength_LCS_FORUPDATE                  LockClauseStrength = 5
)

// LockWaitPolicy is what a LockingClause does when a row is locked: wait,
// SKIP LOCKED or NOWAIT.
type LockWaitPolicy int32

// Values of LockWaitPolicy. The JSON writes each by its name without the
// LockWaitPolicy_ prefix.
const (
	LockWaitPolicy_LOCK_WAIT_POLICY_UNDEFINED LockWaitPolicy = 0
	LockWaitPolicy_LockWaitBlock              LockWaitPolicy = 1
	LockWaitPolicy_LockWaitSkip               LockWaitPolicy = 2
	LockWaitPolicy_LockWaitError              LockWaitPolicy = 3
)
