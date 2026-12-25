package pgast

// Enumerations: the kinds and options that nodes hold as numbers.

// SortByDir is the order of a SortBy or IndexElem: ASC, DESC or USING an
// operator.
type SortByDir int32

// Values of SortByDir. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	SortByDefault SortByDir = iota // SORTBY_DEFAULT
	SortByAsc                      // SORTBY_ASC
	SortByDesc                     // SORTBY_DESC
	SortByUsing                    // SORTBY_USING
)

// SortByNulls is the NULLS FIRST or NULLS LAST of a SortBy or IndexElem.
type SortByNulls int32

// Values of SortByNulls. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	SortByNullsDefault SortByNulls = iota // SORTBY_NULLS_DEFAULT
	SortByNullsFirst                      // SORTBY_NULLS_FIRST
	SortByNullsLast                       // SORTBY_NULLS_LAST
)

// A_Expr_Kind tells which construct an A_Expr stands for.
type A_Expr_Kind int32

// Values of A_Expr_Kind. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	AExprOp            A_Expr_Kind = iota // AEXPR_OP
	AExprOpAny                            // AEXPR_OP_ANY
	AExprOpAll                            // AEXPR_OP_ALL
	AExprDistinct                         // AEXPR_DISTINCT
	AExprNotDistinct                      // AEXPR_NOT_DISTINCT
	AExprNullIf                           // AEXPR_NULLIF
	AExprIn                               // AEXPR_IN
	AExprLike                             // AEXPR_LIKE
	AExprILike                            // AEXPR_ILIKE
	AExprSimilar                          // AEXPR_SIMILAR
	AExprBetween                          // AEXPR_BETWEEN
	AExprNotBetween                       // AEXPR_NOT_BETWEEN
	AExprBetweenSym                       // AEXPR_BETWEEN_SYM
	AExprNotBetweenSym                    // AEXPR_NOT_BETWEEN_SYM
)

// RoleSpecType tells which role a RoleSpec names.
type RoleSpecType int32

// Values of RoleSpecType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	RoleSpecCString     RoleSpecType = iota // ROLESPEC_CSTRING
	RoleSpecCurrentRole                     // ROLESPEC_CURRENT_ROLE
	RoleSpecCurrentUser                     // ROLESPEC_CURRENT_USER
	RoleSpecSessionUser                     // ROLESPEC_SESSION_USER
	RoleSpecPublic                          // ROLESPEC_PUBLIC
)

// DefElemAction is what ALTER ... OPTIONS does with a DefElem: SET, ADD or
// DROP.
type DefElemAction int32

// Values of DefElemAction. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	DefElemUnspec DefElemAction = iota // DEFELEM_UNSPEC
	DefElemSet                         // DEFELEM_SET
	DefElemAdd                         // DEFELEM_ADD
	DefElemDrop                        // DEFELEM_DROP
)

// PartitionStrategy is the method of a PartitionSpec: LIST, RANGE or HASH.
type PartitionStrategy int32

// Values of PartitionStrategy. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	PartitionStrategyList  PartitionStrategy = iota // PARTITION_STRATEGY_LIST
	PartitionStrategyRange                          // PARTITION_STRATEGY_RANGE
	PartitionStrategyHash                           // PARTITION_STRATEGY_HASH
)

// GroupingSetKind tells which form a GroupingSet has.
type GroupingSetKind int32

// Values of GroupingSetKind. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	GroupingSetEmpty  GroupingSetKind = iota // GROUPING_SET_EMPTY
	GroupingSetSimple                        // GROUPING_SET_SIMPLE
	GroupingSetRollup                        // GROUPING_SET_ROLLUP
	GroupingSetCube                          // GROUPING_SET_CUBE
	GroupingSetSets                          // GROUPING_SET_SETS
)

// CTEMaterialize is the [NOT] MATERIALIZED setting of a CommonTableExpr.
type CTEMaterialize int32

// Values of CTEMaterialize. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	CTEMaterializeDefault CTEMaterialize = iota // CTEMaterializeDefault
	CTEMaterializeAlways                        // CTEMaterializeAlways
	CTEMaterializeNever                         // CTEMaterializeNever
)

// JsonQuotes is the KEEP QUOTES or OMIT QUOTES setting of JSON_QUERY.
type JsonQuotes int32

// Values of JsonQuotes. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	JSQuotesUnspec JsonQuotes = iota // JS_QUOTES_UNSPEC
	JSQuotesKeep                     // JS_QUOTES_KEEP
	JSQuotesOmit                     // JS_QUOTES_OMIT
)

// JsonTableColumnType tells which kind of JSON_TABLE column a JsonTableColumn
// is.
type JsonTableColumnType int32

// Values of JsonTableColumnType. The comment of each value is its
// PostgreSQL name, written in JSON.
const (
	JTCForOrdinality JsonTableColumnType = iota // JTC_FOR_ORDINALITY
	JTCRegular                                  // JTC_REGULAR
	JTCExists                                   // JTC_EXISTS
	JTCFormatted                                // JTC_FORMATTED
	JTCNested                                   // JTC_NESTED
)

// SetOperation is the set operation of a SelectStmt, or none for a plain
// SELECT.
type SetOperation int32

// Values of SetOperation. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	SetOpNone      SetOperation = iota // SETOP_NONE
	SetOpUnion                         // SETOP_UNION
	SetOpIntersect                     // SETOP_INTERSECT
	SetOpExcept                        // SETOP_EXCEPT
)

// ObjectType is the kind of object a statement acts on, as in COMMENT ON
// TABLE or ALTER INDEX.
type ObjectType int32

// Values of ObjectType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	ObjectAccessMethod         ObjectType = iota // OBJECT_ACCESS_METHOD
	ObjectAggregate                              // OBJECT_AGGREGATE
	ObjectAMOp                                   // OBJECT_AMOP
	ObjectAMProc                                 // OBJECT_AMPROC
	ObjectAttribute                              // OBJECT_ATTRIBUTE
	ObjectCast                                   // OBJECT_CAST
	ObjectColumn                                 // OBJECT_COLUMN
	ObjectCollation                              // OBJECT_COLLATION
	ObjectConversion                             // OBJECT_CONVERSION
	ObjectDatabase                               // OBJECT_DATABASE
	ObjectDefault                                // OBJECT_DEFAULT
	ObjectDefACL                                 // OBJECT_DEFACL
	ObjectDomain                                 // OBJECT_DOMAIN
	ObjectDomConstraint                          // OBJECT_DOMCONSTRAINT
	ObjectEventTrigger                           // OBJECT_EVENT_TRIGGER
	ObjectExtension                              // OBJECT_EXTENSION
	ObjectFDW                                    // OBJECT_FDW
	ObjectForeignServer                          // OBJECT_FOREIGN_SERVER
	ObjectForeignTable                           // OBJECT_FOREIGN_TABLE
	ObjectFunction                               // OBJECT_FUNCTION
	ObjectIndex                                  // OBJECT_INDEX
	ObjectLanguage                               // OBJECT_LANGUAGE
	ObjectLargeObject                            // OBJECT_LARGEOBJECT
	ObjectMatView                                // OBJECT_MATVIEW
	ObjectOpClass                                // OBJECT_OPCLASS
	ObjectOperator                               // OBJECT_OPERATOR
	ObjectOpFamily                               // OBJECT_OPFAMILY
	ObjectParameterACL                           // OBJECT_PARAMETER_ACL
	ObjectPolicy                                 // OBJECT_POLICY
	ObjectProcedure                              // OBJECT_PROCEDURE
	ObjectPublication                            // OBJECT_PUBLICATION
	ObjectPublicationNamespace                   // OBJECT_PUBLICATION_NAMESPACE
	ObjectPublicationRel                         // OBJECT_PUBLICATION_REL
	ObjectRole                                   // OBJECT_ROLE
	ObjectRoutine                                // OBJECT_ROUTINE
	ObjectRule                                   // OBJECT_RULE
	ObjectSchema                                 // OBJECT_SCHEMA
	ObjectSequence                               // OBJECT_SEQUENCE
	ObjectSubscription                           // OBJECT_SUBSCRIPTION
	ObjectStatisticExt                           // OBJECT_STATISTIC_EXT
	ObjectTabConstraint                          // OBJECT_TABCONSTRAINT
	ObjectTable                                  // OBJECT_TABLE
	ObjectTablespace                             // OBJECT_TABLESPACE
	ObjectTransform                              // OBJECT_TRANSFORM
	ObjectTrigger                                // OBJECT_TRIGGER
	ObjectTSConfiguration                        // OBJECT_TSCONFIGURATION
	ObjectTSDictionary                           // OBJECT_TSDICTIONARY
	ObjectTSParser                               // OBJECT_TSPARSER
	ObjectTSTemplate                             // OBJECT_TSTEMPLATE
	ObjectDataType                               // OBJECT_TYPE
	ObjectUserMapping                            // OBJECT_USER_MAPPING
	ObjectView                                   // OBJECT_VIEW
)

// DropBehavior is RESTRICT or CASCADE.
type DropBehavior int32

// Values of DropBehavior. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	DropRestrict DropBehavior = iota // DROP_RESTRICT
	DropCascade                      // DROP_CASCADE
)

// AlterTableType tells which command an AlterTableCmd is.
type AlterTableType int32

// Values of AlterTableType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	ATAddColumn                 AlterTableType = iota // AT_AddColumn
	ATAddColumnToView                                 // AT_AddColumnToView
	ATColumnDefault                                   // AT_ColumnDefault
	ATCookedColumnDefault                             // AT_CookedColumnDefault
	ATDropNotNull                                     // AT_DropNotNull
	ATSetNotNull                                      // AT_SetNotNull
	ATSetExpression                                   // AT_SetExpression
	ATDropExpression                                  // AT_DropExpression
	ATCheckNotNull                                    // AT_CheckNotNull
	ATSetStatistics                                   // AT_SetStatistics
	ATSetOptions                                      // AT_SetOptions
	ATResetOptions                                    // AT_ResetOptions
	ATSetStorage                                      // AT_SetStorage
	ATSetCompression                                  // AT_SetCompression
	ATDropColumn                                      // AT_DropColumn
	ATAddIndex                                        // AT_AddIndex
	ATReAddIndex                                      // AT_ReAddIndex
	ATAddConstraint                                   // AT_AddConstraint
	ATReAddConstraint                                 // AT_ReAddConstraint
	ATReAddDomainConstraint                           // AT_ReAddDomainConstraint
	ATAlterConstraint                                 // AT_AlterConstraint
	ATValidateConstraint                              // AT_ValidateConstraint
	ATAddIndexConstraint                              // AT_AddIndexConstraint
	ATDropConstraint                                  // AT_DropConstraint
	ATReAddComment                                    // AT_ReAddComment
	ATAlterColumnType                                 // AT_AlterColumnType
	ATAlterColumnGenericOptions                       // AT_AlterColumnGenericOptions
	ATChangeOwner                                     // AT_ChangeOwner
	ATClusterOn                                       // AT_ClusterOn
	ATDropCluster                                     // AT_DropCluster
	ATSetLogged                                       // AT_SetLogged
	ATSetUnLogged                                     // AT_SetUnLogged
	ATDropOids                                        // AT_DropOids
	ATSetAccessMethod                                 // AT_SetAccessMethod
	ATSetTableSpace                                   // AT_SetTableSpace
	ATSetRelOptions                                   // AT_SetRelOptions
	ATResetRelOptions                                 // AT_ResetRelOptions
	ATReplaceRelOptions                               // AT_ReplaceRelOptions
	ATEnableTrig                                      // AT_EnableTrig
	ATEnableAlwaysTrig                                // AT_EnableAlwaysTrig
	ATEnableReplicaTrig                               // AT_EnableReplicaTrig
	ATDisableTrig                                     // AT_DisableTrig
	ATEnableTrigAll                                   // AT_EnableTrigAll
	ATDisableTrigAll                                  // AT_DisableTrigAll
	ATEnableTrigUser                                  // AT_EnableTrigUser
	ATDisableTrigUser                                 // AT_DisableTrigUser
	ATEnableRule                                      // AT_EnableRule
	ATEnableAlwaysRule                                // AT_EnableAlwaysRule
	ATEnableReplicaRule                               // AT_EnableReplicaRule
	ATDisableRule                                     // AT_DisableRule
	ATAddInherit                                      // AT_AddInherit
	ATDropInherit                                     // AT_DropInherit
	ATAddOf                                           // AT_AddOf
	ATDropOf                                          // AT_DropOf
	ATReplicaIdentity                                 // AT_ReplicaIdentity
	ATEnableRowSecurity                               // AT_EnableRowSecurity
	ATDisableRowSecurity                              // AT_DisableRowSecurity
	ATForceRowSecurity                                // AT_ForceRowSecurity
	ATNoForceRowSecurity                              // AT_NoForceRowSecurity
	ATGenericOptions                                  // AT_GenericOptions
	ATAttachPartition                                 // AT_AttachPartition
	ATDetachPartition                                 // AT_DetachPartition
	ATDetachPartitionFinalize                         // AT_DetachPartitionFinalize
	ATAddIdentity                                     // AT_AddIdentity
	ATSetIdentity                                     // AT_SetIdentity
	ATDropIdentity                                    // AT_DropIdentity
	ATReAddStatistics                                 // AT_ReAddStatistics
)

// GrantTargetType tells whether a GrantStmt names objects, all objects in
// schemas, or default privileges.
type GrantTargetType int32

// Values of GrantTargetType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	ACLTargetObject      GrantTargetType = iota // ACL_TARGET_OBJECT
	ACLTargetAllInSchema                        // ACL_TARGET_ALL_IN_SCHEMA
	ACLTargetDefaults                           // ACL_TARGET_DEFAULTS
)

// VariableSetKind tells which form of SET or RESET a VariableSetStmt is.
type VariableSetKind int32

// Values of VariableSetKind. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	VarSetValue   VariableSetKind = iota // VAR_SET_VALUE
	VarSetDefault                        // VAR_SET_DEFAULT
	VarSetCurrent                        // VAR_SET_CURRENT
	VarSetMulti                          // VAR_SET_MULTI
	VarReset                             // VAR_RESET
	VarResetAll                          // VAR_RESET_ALL
)

// ConstrType tells which kind of constraint a Constraint is.
type ConstrType int32

// Values of ConstrType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	ConstrNull              ConstrType = iota // CONSTR_NULL
	ConstrNotNull                             // CONSTR_NOTNULL
	ConstrDefault                             // CONSTR_DEFAULT
	ConstrIdentity                            // CONSTR_IDENTITY
	ConstrGenerated                           // CONSTR_GENERATED
	ConstrCheck                               // CONSTR_CHECK
	ConstrPrimary                             // CONSTR_PRIMARY
	ConstrUnique                              // CONSTR_UNIQUE
	ConstrExclusion                           // CONSTR_EXCLUSION
	ConstrForeign                             // CONSTR_FOREIGN
	ConstrAttrDeferrable                      // CONSTR_ATTR_DEFERRABLE
	ConstrAttrNotDeferrable                   // CONSTR_ATTR_NOT_DEFERRABLE
	ConstrAttrDeferred                        // CONSTR_ATTR_DEFERRED
	ConstrAttrImmediate                       // CONSTR_ATTR_IMMEDIATE
)

// ViewCheckOption is the WITH [LOCAL | CASCADED] CHECK OPTION of a view.
type ViewCheckOption int32

// Values of ViewCheckOption. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	NoCheckOption       ViewCheckOption = iota // NO_CHECK_OPTION
	LocalCheckOption                           // LOCAL_CHECK_OPTION
	CascadedCheckOption                        // CASCADED_CHECK_OPTION
)

// OnCommitAction is the ON COMMIT clause of a temporary table.
type OnCommitAction int32

// Values of OnCommitAction. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	OnCommitNoop         OnCommitAction = iota // ONCOMMIT_NOOP
	OnCommitPreserveRows                       // ONCOMMIT_PRESERVE_ROWS
	OnCommitDeleteRows                         // ONCOMMIT_DELETE_ROWS
	OnCommitDrop                               // ONCOMMIT_DROP
)

// CoercionForm tells how a function call or cast is written in SQL.
type CoercionForm int32

// Values of CoercionForm. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	CoerceExplicitCall CoercionForm = iota // COERCE_EXPLICIT_CALL
	CoerceExplicitCast                     // COERCE_EXPLICIT_CAST
	CoerceImplicitCast                     // COERCE_IMPLICIT_CAST
	CoerceSQLSyntax                        // COERCE_SQL_SYNTAX
)

// BoolExprType is the operator of a BoolExpr: AND, OR or NOT.
type BoolExprType int32

// Values of BoolExprType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	AndExpr BoolExprType = iota // AND_EXPR
	OrExpr                      // OR_EXPR
	NotExpr                     // NOT_EXPR
)

// SubLinkType tells which kind of subquery a SubLink is.
type SubLinkType int32

// Values of SubLinkType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	ExistsSubLink     SubLinkType = iota // EXISTS_SUBLINK
	AllSubLink                           // ALL_SUBLINK
	AnySubLink                           // ANY_SUBLINK
	RowCompareSubLink                    // ROWCOMPARE_SUBLINK
	ExprSubLink                          // EXPR_SUBLINK
	MultiExprSubLink                     // MULTIEXPR_SUBLINK
	ArraySubLink                         // ARRAY_SUBLINK
	CTESubLink                           // CTE_SUBLINK
)

// MinMaxOp is the function of a MinMaxExpr: GREATEST or LEAST.
type MinMaxOp int32

// Values of MinMaxOp. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	IsGreatest MinMaxOp = iota // IS_GREATEST
	IsLeast                    // IS_LEAST
)

// SQLValueFunctionOp tells which function a SQLValueFunction is.
type SQLValueFunctionOp int32

// Values of SQLValueFunctionOp. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	SVFOpCurrentDate       SQLValueFunctionOp = iota // SVFOP_CURRENT_DATE
	SVFOpCurrentTime                                 // SVFOP_CURRENT_TIME
	SVFOpCurrentTimeN                                // SVFOP_CURRENT_TIME_N
	SVFOpCurrentTimestamp                            // SVFOP_CURRENT_TIMESTAMP
	SVFOpCurrentTimestampN                           // SVFOP_CURRENT_TIMESTAMP_N
	SVFOpLocalTime                                   // SVFOP_LOCALTIME
	SVFOpLocalTimeN                                  // SVFOP_LOCALTIME_N
	SVFOpLocalTimestamp                              // SVFOP_LOCALTIMESTAMP
	SVFOpLocalTimestampN                             // SVFOP_LOCALTIMESTAMP_N
	SVFOpCurrentRole                                 // SVFOP_CURRENT_ROLE
	SVFOpCurrentUser                                 // SVFOP_CURRENT_USER
	SVFOpUser                                        // SVFOP_USER
	SVFOpSessionUser                                 // SVFOP_SESSION_USER
	SVFOpCurrentCatalog                              // SVFOP_CURRENT_CATALOG
	SVFOpCurrentSchema                               // SVFOP_CURRENT_SCHEMA
)

// XmlExprOp tells which SQL/XML function an XmlExpr is.
type XmlExprOp int32

// Values of XmlExprOp. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	IsXMLConcat    XmlExprOp = iota // IS_XMLCONCAT
	IsXMLElement                    // IS_XMLELEMENT
	IsXMLForest                     // IS_XMLFOREST
	IsXMLParse                      // IS_XMLPARSE
	IsXMLPI                         // IS_XMLPI
	IsXMLRoot                       // IS_XMLROOT
	IsXMLSerialize                  // IS_XMLSERIALIZE
	IsDocument                      // IS_DOCUMENT
)

// XmlOptionType is DOCUMENT or CONTENT in XMLPARSE and XMLSERIALIZE.
type XmlOptionType int32

// Values of XmlOptionType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	XMLOptionDocument XmlOptionType = iota // XMLOPTION_DOCUMENT
	XMLOptionContent                       // XMLOPTION_CONTENT
)

// JsonEncoding is the ENCODING of a JsonFormat.
type JsonEncoding int32

// Values of JsonEncoding. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	JSEncDefault JsonEncoding = iota // JS_ENC_DEFAULT
	JSEncUTF8                        // JS_ENC_UTF8
	JSEncUTF16                       // JS_ENC_UTF16
	JSEncUTF32                       // JS_ENC_UTF32
)

// JsonFormatType is the format of a JsonFormat: JSON or JSONB.
type JsonFormatType int32

// Values of JsonFormatType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	JSFormatDefault JsonFormatType = iota // JS_FORMAT_DEFAULT
	JSFormatJSON                          // JS_FORMAT_JSON
	JSFormatJSONB                         // JS_FORMAT_JSONB
)

// JsonValueType is the item type an IS JSON predicate tests for.
type JsonValueType int32

// Values of JsonValueType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	JSTypeAny    JsonValueType = iota // JS_TYPE_ANY
	JSTypeObject                      // JS_TYPE_OBJECT
	JSTypeArray                       // JS_TYPE_ARRAY
	JSTypeScalar                      // JS_TYPE_SCALAR
)

// JsonWrapper is the WITH or WITHOUT [CONDITIONAL | UNCONDITIONAL] WRAPPER
// setting of JSON_QUERY.
type JsonWrapper int32

// Values of JsonWrapper. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	JSWUnspec        JsonWrapper = iota // JSW_UNSPEC
	JSWNone                             // JSW_NONE
	JSWConditional                      // JSW_CONDITIONAL
	JSWUnconditional                    // JSW_UNCONDITIONAL
)

// JsonBehaviorType tells which ON EMPTY or ON ERROR behaviour a JsonBehavior
// is.
type JsonBehaviorType int32

// Values of JsonBehaviorType. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	JSONBehaviorNull        JsonBehaviorType = iota // JSON_BEHAVIOR_NULL
	JSONBehaviorError                               // JSON_BEHAVIOR_ERROR
	JSONBehaviorEmpty                               // JSON_BEHAVIOR_EMPTY
	JSONBehaviorTrue                                // JSON_BEHAVIOR_TRUE
	JSONBehaviorFalse                               // JSON_BEHAVIOR_FALSE
	JSONBehaviorUnknown                             // JSON_BEHAVIOR_UNKNOWN
	JSONBehaviorEmptyArray                          // JSON_BEHAVIOR_EMPTY_ARRAY
	JSONBehaviorEmptyObject                         // JSON_BEHAVIOR_EMPTY_OBJECT
	JSONBehaviorDefault                             // JSON_BEHAVIOR_DEFAULT
)

// JsonExprOp tells which SQL/JSON query function a JsonFuncExpr is.
type JsonExprOp int32

// Values of JsonExprOp. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	JSONExistsOp JsonExprOp = iota // JSON_EXISTS_OP
	JSONQueryOp                    // JSON_QUERY_OP
	JSONValueOp                    // JSON_VALUE_OP
	JSONTableOp                    // JSON_TABLE_OP
)

// NullTestType is IS NULL or IS NOT NULL.
type NullTestType int32

// Values of NullTestType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	IsNull    NullTestType = iota // IS_NULL
	IsNotNull                     // IS_NOT_NULL
)

// BoolTestType tells which test a BooleanTest makes.
type BoolTestType int32

// Values of BoolTestType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	IsTrue       BoolTestType = iota // IS_TRUE
	IsNotTrue                        // IS_NOT_TRUE
	IsFalse                          // IS_FALSE
	IsNotFalse                       // IS_NOT_FALSE
	IsUnknown                        // IS_UNKNOWN
	IsNotUnknown                     // IS_NOT_UNKNOWN
)

// JoinType is the kind of a JoinExpr: INNER, LEFT, FULL, RIGHT and the like.
type JoinType int32

// Values of JoinType. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	JoinInner       JoinType = iota // JOIN_INNER
	JoinLeft                        // JOIN_LEFT
	JoinFull                        // JOIN_FULL
	JoinRight                       // JOIN_RIGHT
	JoinSemi                        // JOIN_SEMI
	JoinAnti                        // JOIN_ANTI
	JoinRightAnti                   // JOIN_RIGHT_ANTI
	JoinUniqueOuter                 // JOIN_UNIQUE_OUTER
	JoinUniqueInner                 // JOIN_UNIQUE_INNER
)

// LimitOption is how a SelectStmt limits its rows: by a count (LIMIT or FETCH
// ... ONLY), by FETCH ... WITH TIES, or not at all.
type LimitOption int32

// Values of LimitOption. The comment of each value is its PostgreSQL name,
// written in JSON.
const (
	LimitOptionDefault  LimitOption = iota // LIMIT_OPTION_DEFAULT
	LimitOptionCount                       // LIMIT_OPTION_COUNT
	LimitOptionWithTies                    // LIMIT_OPTION_WITH_TIES
)

// LockClauseStrength is the lock a LockingClause takes: FOR KEY SHARE, SHARE,
// NO KEY UPDATE or UPDATE.
type LockClauseStrength int32

// Values of LockClauseStrength. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	LCSNone           LockClauseStrength = iota // LCS_NONE
	LCSForKeyShare                              // LCS_FORKEYSHARE
	LCSForShare                                 // LCS_FORSHARE
	LCSForNoKeyUpdate                           // LCS_FORNOKEYUPDATE
	LCSForUpdate                                // LCS_FORUPDATE
)

// LockWaitPolicy is what a LockingClause does when a row is locked: wait,
// SKIP LOCKED or NOWAIT.
type LockWaitPolicy int32

// Values of LockWaitPolicy. The comment of each value is its PostgreSQL
// name, written in JSON.
const (
	LockWaitBlock LockWaitPolicy = iota // LockWaitBlock
	LockWaitSkip                        // LockWaitSkip
	LockWaitError                       // LockWaitError
)
