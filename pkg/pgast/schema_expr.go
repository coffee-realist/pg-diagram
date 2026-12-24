package pgast

// Expressions, names, types and the items of FROM.

// Alias is a table alias with optional column aliases: AS t (a, b).
//
//pgast:node
type Alias struct {
	Aliasname string  `json:"aliasname,omitempty"`
	Colnames  []*Node `json:"colnames,omitempty"`
}

// RangeVar is a table, view or sequence named in a statement:
// [catalog.][schema.]name, with an alias in FROM.
//
//pgast:node
type RangeVar struct {
	Catalogname    string `json:"catalogname,omitempty"`
	Schemaname     string `json:"schemaname,omitempty"`
	Relname        string `json:"relname,omitempty"`
	Inh            bool   `json:"inh,omitempty"`
	Relpersistence string `json:"relpersistence,omitempty"`
	Alias          *Alias `json:"alias,omitempty"`
	Location       int32  `json:"location,omitempty"`
}

// GroupingFunc is a GROUPING(a, b) call in a query with grouping sets.
//
//pgast:node
type GroupingFunc struct {
	Xpr         *Node   `json:"xpr,omitempty"`
	Args        []*Node `json:"args,omitempty"`
	Refs        []*Node `json:"refs,omitempty"`
	Agglevelsup uint32  `json:"agglevelsup,omitempty"`
	Location    int32   `json:"location,omitempty"`
}

// MergeSupportFunc is a MERGE_ACTION() call in the RETURNING list of MERGE.
//
//pgast:node
type MergeSupportFunc struct {
	Xpr       *Node  `json:"xpr,omitempty"`
	Msftype   uint32 `json:"msftype,omitempty"`
	Msfcollid uint32 `json:"msfcollid,omitempty"`
	Location  int32  `json:"location,omitempty"`
}

// NamedArgExpr is a named argument of a function call: name => value.
//
//pgast:node
type NamedArgExpr struct {
	Xpr       *Node  `json:"xpr,omitempty"`
	Arg       *Node  `json:"arg,omitempty"`
	Name      string `json:"name,omitempty"`
	Argnumber int32  `json:"argnumber,omitempty"`
	Location  int32  `json:"location,omitempty"`
}

// NullIfExpr is NULLIF(a, b).
//
//pgast:node
type NullIfExpr struct {
	Xpr          *Node   `json:"xpr,omitempty"`
	Opno         uint32  `json:"opno,omitempty"`
	Opresulttype uint32  `json:"opresulttype,omitempty"`
	Opretset     bool    `json:"opretset,omitempty"`
	Opcollid     uint32  `json:"opcollid,omitempty"`
	Inputcollid  uint32  `json:"inputcollid,omitempty"`
	Args         []*Node `json:"args,omitempty"`
	Location     int32   `json:"location,omitempty"`
}

// BoolExpr is a boolean combination of conditions: a AND b, a OR b or NOT a.
//
//pgast:node
type BoolExpr struct {
	Xpr      *Node        `json:"xpr,omitempty"`
	Boolop   BoolExprType `json:"boolop,omitempty"`
	Args     []*Node      `json:"args,omitempty"`
	Location int32        `json:"location,omitempty"`
}

// SubLink is a subquery inside an expression: EXISTS (...), x IN (...), x op
// ANY (...), ARRAY(...) or a scalar (SELECT ...).
//
//pgast:node
type SubLink struct {
	Xpr         *Node       `json:"xpr,omitempty"`
	SubLinkType SubLinkType `json:"subLinkType,omitempty"`
	SubLinkId   int32       `json:"subLinkId,omitempty"`
	Testexpr    *Node       `json:"testexpr,omitempty"`
	OperName    []*Node     `json:"operName,omitempty"`
	Subselect   *Node       `json:"subselect,omitempty"`
	Location    int32       `json:"location,omitempty"`
}

// CaseExpr is a CASE expression, simple or searched.
//
//pgast:node
type CaseExpr struct {
	Xpr        *Node   `json:"xpr,omitempty"`
	Casetype   uint32  `json:"casetype,omitempty"`
	Casecollid uint32  `json:"casecollid,omitempty"`
	Arg        *Node   `json:"arg,omitempty"`
	Args       []*Node `json:"args,omitempty"`
	Defresult  *Node   `json:"defresult,omitempty"`
	Location   int32   `json:"location,omitempty"`
}

// CaseWhen is one WHEN condition THEN result arm of a CaseExpr.
//
//pgast:node
type CaseWhen struct {
	Xpr      *Node `json:"xpr,omitempty"`
	Expr     *Node `json:"expr,omitempty"`
	Result   *Node `json:"result,omitempty"`
	Location int32 `json:"location,omitempty"`
}

// RowExpr is a row constructor: ROW(a, b) or (a, b).
//
//pgast:node
type RowExpr struct {
	Xpr       *Node        `json:"xpr,omitempty"`
	Args      []*Node      `json:"args,omitempty"`
	RowTypeid uint32       `json:"row_typeid,omitempty"`
	RowFormat CoercionForm `json:"row_format,omitempty"`
	Colnames  []*Node      `json:"colnames,omitempty"`
	Location  int32        `json:"location,omitempty"`
}

// CoalesceExpr is COALESCE(a, b, ...).
//
//pgast:node
type CoalesceExpr struct {
	Xpr            *Node   `json:"xpr,omitempty"`
	Coalescetype   uint32  `json:"coalescetype,omitempty"`
	Coalescecollid uint32  `json:"coalescecollid,omitempty"`
	Args           []*Node `json:"args,omitempty"`
	Location       int32   `json:"location,omitempty"`
}

// MinMaxExpr is GREATEST(a, b, ...) or LEAST(a, b, ...).
//
//pgast:node
type MinMaxExpr struct {
	Xpr          *Node    `json:"xpr,omitempty"`
	Minmaxtype   uint32   `json:"minmaxtype,omitempty"`
	Minmaxcollid uint32   `json:"minmaxcollid,omitempty"`
	Inputcollid  uint32   `json:"inputcollid,omitempty"`
	Op           MinMaxOp `json:"op,omitempty"`
	Args         []*Node  `json:"args,omitempty"`
	Location     int32    `json:"location,omitempty"`
}

// SQLValueFunction is a function of the SQL standard called without
// parentheses, such as CURRENT_DATE, CURRENT_TIMESTAMP(3) or CURRENT_USER.
//
//pgast:node SqlvalueFunction
type SQLValueFunction struct {
	Xpr      *Node              `json:"xpr,omitempty"`
	Op       SQLValueFunctionOp `json:"op,omitempty"`
	Type     uint32             `json:"type,omitempty"`
	Typmod   int32              `json:"typmod,omitempty"`
	Location int32              `json:"location,omitempty"`
}

// XmlExpr is one of the SQL/XML functions with special syntax: XMLELEMENT,
// XMLFOREST, XMLPARSE, XMLPI, XMLROOT, XMLCONCAT or IS DOCUMENT.
//
//pgast:node
type XmlExpr struct {
	Xpr       *Node         `json:"xpr,omitempty"`
	Op        XmlExprOp     `json:"op,omitempty"`
	Name      string        `json:"name,omitempty"`
	NamedArgs []*Node       `json:"named_args,omitempty"`
	ArgNames  []*Node       `json:"arg_names,omitempty"`
	Args      []*Node       `json:"args,omitempty"`
	Xmloption XmlOptionType `json:"xmloption,omitempty"`
	Indent    bool          `json:"indent,omitempty"`
	Type      uint32        `json:"type,omitempty"`
	Typmod    int32         `json:"typmod,omitempty"`
	Location  int32         `json:"location,omitempty"`
}

// NullTest is expr IS [NOT] NULL.
//
//pgast:node
type NullTest struct {
	Xpr          *Node        `json:"xpr,omitempty"`
	Arg          *Node        `json:"arg,omitempty"`
	Nulltesttype NullTestType `json:"nulltesttype,omitempty"`
	Argisrow     bool         `json:"argisrow,omitempty"`
	Location     int32        `json:"location,omitempty"`
}

// BooleanTest is expr IS [NOT] TRUE, FALSE or UNKNOWN.
//
//pgast:node
type BooleanTest struct {
	Xpr          *Node        `json:"xpr,omitempty"`
	Arg          *Node        `json:"arg,omitempty"`
	Booltesttype BoolTestType `json:"booltesttype,omitempty"`
	Location     int32        `json:"location,omitempty"`
}

// SetToDefault is the keyword DEFAULT used as a value, as in VALUES
// (DEFAULT).
//
//pgast:node
type SetToDefault struct {
	Xpr       *Node  `json:"xpr,omitempty"`
	TypeId    uint32 `json:"typeId,omitempty"`
	TypeMod   int32  `json:"typeMod,omitempty"`
	Collation uint32 `json:"collation,omitempty"`
	Location  int32  `json:"location,omitempty"`
}

// JoinExpr is a join in FROM: a JOIN b ON ..., USING (...), NATURAL or CROSS.
//
//pgast:node
type JoinExpr struct {
	Jointype       JoinType `json:"jointype,omitempty"`
	IsNatural      bool     `json:"isNatural,omitempty"`
	Larg           *Node    `json:"larg,omitempty"`
	Rarg           *Node    `json:"rarg,omitempty"`
	UsingClause    []*Node  `json:"usingClause,omitempty"`
	JoinUsingAlias *Alias   `json:"join_using_alias,omitempty"`
	Quals          *Node    `json:"quals,omitempty"`
	Alias          *Alias   `json:"alias,omitempty"`
	Rtindex        int32    `json:"rtindex,omitempty"`
}

// TypeName is a type as written in SQL: its name, modifiers such as
// varchar(10), array bounds and SETOF.
//
//pgast:node
type TypeName struct {
	Names       []*Node `json:"names,omitempty"`
	TypeOid     uint32  `json:"typeOid,omitempty"`
	Setof       bool    `json:"setof,omitempty"`
	PctType     bool    `json:"pct_type,omitempty"`
	Typmods     []*Node `json:"typmods,omitempty"`
	Typemod     int32   `json:"typemod,omitempty"`
	ArrayBounds []*Node `json:"arrayBounds,omitempty"`
	Location    int32   `json:"location,omitempty"`
}

// ColumnRef is a column reference: a, t.a or t.*.
//
//pgast:node
type ColumnRef struct {
	Fields   []*Node `json:"fields,omitempty"`
	Location int32   `json:"location,omitempty"`
}

// ParamRef is a positional parameter: $1.
//
//pgast:node
type ParamRef struct {
	Number   int32 `json:"number,omitempty"`
	Location int32 `json:"location,omitempty"`
}

// A_Expr is an operator expression of the grammar: a + b, a = ANY (b), a
// BETWEEN b AND c, a LIKE b and the like; the kind tells which.
//
//pgast:node
type A_Expr struct {
	Kind     A_Expr_Kind `json:"kind,omitempty"`
	Name     []*Node     `json:"name,omitempty"`
	Lexpr    *Node       `json:"lexpr,omitempty"`
	Rexpr    *Node       `json:"rexpr,omitempty"`
	Location int32       `json:"location,omitempty"`
}

// TypeCast is a cast: CAST(a AS t), a::t or a typed literal such as date
// '2020-01-01'.
//
//pgast:node
type TypeCast struct {
	Arg      *Node     `json:"arg,omitempty"`
	TypeName *TypeName `json:"typeName,omitempty"`
	Location int32     `json:"location,omitempty"`
}

// CollateClause is expr COLLATE name.
//
//pgast:node
type CollateClause struct {
	Arg      *Node   `json:"arg,omitempty"`
	Collname []*Node `json:"collname,omitempty"`
	Location int32   `json:"location,omitempty"`
}

// RoleSpec names a role: a role name, CURRENT_USER, SESSION_USER,
// CURRENT_ROLE or PUBLIC.
//
//pgast:node
type RoleSpec struct {
	Roletype RoleSpecType `json:"roletype,omitempty"`
	Rolename string       `json:"rolename,omitempty"`
	Location int32        `json:"location,omitempty"`
}

// FuncCall is a function call as written, with its arguments and the optional
// ORDER BY, FILTER, WITHIN GROUP and OVER parts.
//
//pgast:node
type FuncCall struct {
	Funcname       []*Node      `json:"funcname,omitempty"`
	Args           []*Node      `json:"args,omitempty"`
	AggOrder       []*Node      `json:"agg_order,omitempty"`
	AggFilter      *Node        `json:"agg_filter,omitempty"`
	Over           *WindowDef   `json:"over,omitempty"`
	AggWithinGroup bool         `json:"agg_within_group,omitempty"`
	AggStar        bool         `json:"agg_star,omitempty"`
	AggDistinct    bool         `json:"agg_distinct,omitempty"`
	FuncVariadic   bool         `json:"func_variadic,omitempty"`
	Funcformat     CoercionForm `json:"funcformat,omitempty"`
	Location       int32        `json:"location,omitempty"`
}

// A_Star is the * of t.* or of SELECT *.
//
//pgast:node
type A_Star struct {
}

// A_Indices is an array subscript or slice: [i] or [lo:hi].
//
//pgast:node
type A_Indices struct {
	IsSlice bool  `json:"is_slice,omitempty"`
	Lidx    *Node `json:"lidx,omitempty"`
	Uidx    *Node `json:"uidx,omitempty"`
}

// A_Indirection is a field selection or subscript applied to an expression:
// (expr).field or (expr)[i].
//
//pgast:node
type A_Indirection struct {
	Arg         *Node   `json:"arg,omitempty"`
	Indirection []*Node `json:"indirection,omitempty"`
}

// A_ArrayExpr is an array constructor: ARRAY[a, b].
//
//pgast:node
type A_ArrayExpr struct {
	Elements []*Node `json:"elements,omitempty"`
	Location int32   `json:"location,omitempty"`
}

// RangeSubselect is a subquery in FROM: [LATERAL] (SELECT ...) AS alias.
//
//pgast:node
type RangeSubselect struct {
	Lateral  bool   `json:"lateral,omitempty"`
	Subquery *Node  `json:"subquery,omitempty"`
	Alias    *Alias `json:"alias,omitempty"`
}

// RangeFunction is a function call in FROM, possibly ROWS FROM (...), WITH
// ORDINALITY or with a column definition list.
//
//pgast:node
type RangeFunction struct {
	Lateral    bool    `json:"lateral,omitempty"`
	Ordinality bool    `json:"ordinality,omitempty"`
	IsRowsfrom bool    `json:"is_rowsfrom,omitempty"`
	Functions  []*Node `json:"functions,omitempty"`
	Alias      *Alias  `json:"alias,omitempty"`
	Coldeflist []*Node `json:"coldeflist,omitempty"`
}

// RangeTableFunc is XMLTABLE(...) in FROM.
//
//pgast:node
type RangeTableFunc struct {
	Lateral    bool    `json:"lateral,omitempty"`
	Docexpr    *Node   `json:"docexpr,omitempty"`
	Rowexpr    *Node   `json:"rowexpr,omitempty"`
	Namespaces []*Node `json:"namespaces,omitempty"`
	Columns    []*Node `json:"columns,omitempty"`
	Alias      *Alias  `json:"alias,omitempty"`
	Location   int32   `json:"location,omitempty"`
}

// RangeTableFuncCol is one column of XMLTABLE: name type [PATH expr] [DEFAULT
// expr] [NOT NULL], or name FOR ORDINALITY.
//
//pgast:node
type RangeTableFuncCol struct {
	Colname       string    `json:"colname,omitempty"`
	TypeName      *TypeName `json:"typeName,omitempty"`
	ForOrdinality bool      `json:"for_ordinality,omitempty"`
	IsNotNull     bool      `json:"is_not_null,omitempty"`
	Colexpr       *Node     `json:"colexpr,omitempty"`
	Coldefexpr    *Node     `json:"coldefexpr,omitempty"`
	Location      int32     `json:"location,omitempty"`
}

// RangeTableSample is a table in FROM with TABLESAMPLE method (args)
// [REPEATABLE (seed)].
//
//pgast:node
type RangeTableSample struct {
	Relation   *Node   `json:"relation,omitempty"`
	Method     []*Node `json:"method,omitempty"`
	Args       []*Node `json:"args,omitempty"`
	Repeatable *Node   `json:"repeatable,omitempty"`
	Location   int32   `json:"location,omitempty"`
}

// XmlSerialize is XMLSERIALIZE(DOCUMENT | CONTENT expr AS type).
//
//pgast:node
type XmlSerialize struct {
	Xmloption XmlOptionType `json:"xmloption,omitempty"`
	Expr      *Node         `json:"expr,omitempty"`
	TypeName  *TypeName     `json:"typeName,omitempty"`
	Indent    bool          `json:"indent,omitempty"`
	Location  int32         `json:"location,omitempty"`
}
