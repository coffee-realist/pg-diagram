package pgast

// SQL/JSON constructors, functions, predicates and JSON_TABLE.

// JsonFormat is a FORMAT JSON [ENCODING ...] clause of SQL/JSON.
//
//pgast:node
type JsonFormat struct {
	FormatType JsonFormatType `json:"format_type,omitempty"`
	Encoding   JsonEncoding   `json:"encoding,omitempty"`
	Location   int32          `json:"location,omitempty"`
}

// JsonReturning is the RETURNING type [FORMAT ...] clause of a SQL/JSON
// function.
//
//pgast:node
type JsonReturning struct {
	Format *JsonFormat `json:"format,omitempty"`
	Typid  uint32      `json:"typid,omitempty"`
	Typmod int32       `json:"typmod,omitempty"`
}

// JsonValueExpr is an expression used as a JSON value, with its optional
// FORMAT clause.
//
//pgast:node
type JsonValueExpr struct {
	RawExpr       *Node       `json:"raw_expr,omitempty"`
	FormattedExpr *Node       `json:"formatted_expr,omitempty"`
	Format        *JsonFormat `json:"format,omitempty"`
}

// JsonIsPredicate is expr IS [NOT] JSON [VALUE | ARRAY | OBJECT | SCALAR]
// [WITH UNIQUE KEYS].
//
//pgast:node
type JsonIsPredicate struct {
	Expr       *Node         `json:"expr,omitempty"`
	Format     *JsonFormat   `json:"format,omitempty"`
	ItemType   JsonValueType `json:"item_type,omitempty"`
	UniqueKeys bool          `json:"unique_keys,omitempty"`
	Location   int32         `json:"location,omitempty"`
}

// JsonBehavior is an ON EMPTY or ON ERROR clause of a SQL/JSON query
// function, such as DEFAULT expr ON ERROR.
//
//pgast:node
type JsonBehavior struct {
	Btype    JsonBehaviorType `json:"btype,omitempty"`
	Expr     *Node            `json:"expr,omitempty"`
	Coerce   bool             `json:"coerce,omitempty"`
	Location int32            `json:"location,omitempty"`
}

// JsonOutput is the RETURNING clause of a SQL/JSON constructor or function.
//
//pgast:node
type JsonOutput struct {
	TypeName  *TypeName      `json:"typeName,omitempty"`
	Returning *JsonReturning `json:"returning,omitempty"`
}

// JsonArgument is one expr AS name item of the PASSING clause of a SQL/JSON
// function.
//
//pgast:node
type JsonArgument struct {
	Val  *JsonValueExpr `json:"val,omitempty"`
	Name string         `json:"name,omitempty"`
}

// JsonFuncExpr is a SQL/JSON query function: JSON_EXISTS, JSON_QUERY or
// JSON_VALUE.
//
//pgast:node
type JsonFuncExpr struct {
	Op          JsonExprOp     `json:"op,omitempty"`
	ColumnName  string         `json:"column_name,omitempty"`
	ContextItem *JsonValueExpr `json:"context_item,omitempty"`
	Pathspec    *Node          `json:"pathspec,omitempty"`
	Passing     []*Node        `json:"passing,omitempty"`
	Output      *JsonOutput    `json:"output,omitempty"`
	OnEmpty     *JsonBehavior  `json:"on_empty,omitempty"`
	OnError     *JsonBehavior  `json:"on_error,omitempty"`
	Wrapper     JsonWrapper    `json:"wrapper,omitempty"`
	Quotes      JsonQuotes     `json:"quotes,omitempty"`
	Location    int32          `json:"location,omitempty"`
}

// JsonTablePathSpec is a path of JSON_TABLE: a string constant with an
// optional AS name.
//
//pgast:node
type JsonTablePathSpec struct {
	String_      *Node  `json:"string,omitempty"`
	Name         string `json:"name,omitempty"`
	NameLocation int32  `json:"name_location,omitempty"`
	Location     int32  `json:"location,omitempty"`
}

// JsonTable is JSON_TABLE(...) in FROM.
//
//pgast:node
type JsonTable struct {
	ContextItem *JsonValueExpr     `json:"context_item,omitempty"`
	Pathspec    *JsonTablePathSpec `json:"pathspec,omitempty"`
	Passing     []*Node            `json:"passing,omitempty"`
	Columns     []*Node            `json:"columns,omitempty"`
	OnError     *JsonBehavior      `json:"on_error,omitempty"`
	Alias       *Alias             `json:"alias,omitempty"`
	Lateral     bool               `json:"lateral,omitempty"`
	Location    int32              `json:"location,omitempty"`
}

// JsonTableColumn is one column of JSON_TABLE, including a NESTED PATH column
// with columns of its own.
//
//pgast:node
type JsonTableColumn struct {
	Coltype  JsonTableColumnType `json:"coltype,omitempty"`
	Name     string              `json:"name,omitempty"`
	TypeName *TypeName           `json:"typeName,omitempty"`
	Pathspec *JsonTablePathSpec  `json:"pathspec,omitempty"`
	Format   *JsonFormat         `json:"format,omitempty"`
	Wrapper  JsonWrapper         `json:"wrapper,omitempty"`
	Quotes   JsonQuotes          `json:"quotes,omitempty"`
	Columns  []*Node             `json:"columns,omitempty"`
	OnEmpty  *JsonBehavior       `json:"on_empty,omitempty"`
	OnError  *JsonBehavior       `json:"on_error,omitempty"`
	Location int32               `json:"location,omitempty"`
}

// JsonKeyValue is one key : value pair of JSON_OBJECT or JSON_OBJECTAGG.
//
//pgast:node
type JsonKeyValue struct {
	Key   *Node          `json:"key,omitempty"`
	Value *JsonValueExpr `json:"value,omitempty"`
}

// JsonParseExpr is JSON(expr), which parses text into a json value.
//
//pgast:node
type JsonParseExpr struct {
	Expr       *JsonValueExpr `json:"expr,omitempty"`
	Output     *JsonOutput    `json:"output,omitempty"`
	UniqueKeys bool           `json:"unique_keys,omitempty"`
	Location   int32          `json:"location,omitempty"`
}

// JsonScalarExpr is JSON_SCALAR(expr).
//
//pgast:node
type JsonScalarExpr struct {
	Expr     *Node       `json:"expr,omitempty"`
	Output   *JsonOutput `json:"output,omitempty"`
	Location int32       `json:"location,omitempty"`
}

// JsonSerializeExpr is JSON_SERIALIZE(expr [RETURNING type]).
//
//pgast:node
type JsonSerializeExpr struct {
	Expr     *JsonValueExpr `json:"expr,omitempty"`
	Output   *JsonOutput    `json:"output,omitempty"`
	Location int32          `json:"location,omitempty"`
}

// JsonObjectConstructor is JSON_OBJECT(...).
//
//pgast:node
type JsonObjectConstructor struct {
	Exprs        []*Node     `json:"exprs,omitempty"`
	Output       *JsonOutput `json:"output,omitempty"`
	AbsentOnNull bool        `json:"absent_on_null,omitempty"`
	Unique       bool        `json:"unique,omitempty"`
	Location     int32       `json:"location,omitempty"`
}

// JsonArrayConstructor is JSON_ARRAY(a, b, ...).
//
//pgast:node
type JsonArrayConstructor struct {
	Exprs        []*Node     `json:"exprs,omitempty"`
	Output       *JsonOutput `json:"output,omitempty"`
	AbsentOnNull bool        `json:"absent_on_null,omitempty"`
	Location     int32       `json:"location,omitempty"`
}

// JsonArrayQueryConstructor is JSON_ARRAY(query), which makes an array of the
// rows of a query.
//
//pgast:node
type JsonArrayQueryConstructor struct {
	Query        *Node       `json:"query,omitempty"`
	Output       *JsonOutput `json:"output,omitempty"`
	Format       *JsonFormat `json:"format,omitempty"`
	AbsentOnNull bool        `json:"absent_on_null,omitempty"`
	Location     int32       `json:"location,omitempty"`
}

// JsonAggConstructor holds the parts shared by JSON_OBJECTAGG and
// JSON_ARRAYAGG: RETURNING, FILTER, ORDER BY and OVER.
//
//pgast:node
type JsonAggConstructor struct {
	Output    *JsonOutput `json:"output,omitempty"`
	AggFilter *Node       `json:"agg_filter,omitempty"`
	AggOrder  []*Node     `json:"agg_order,omitempty"`
	Over      *WindowDef  `json:"over,omitempty"`
	Location  int32       `json:"location,omitempty"`
}

// JsonObjectAgg is the aggregate JSON_OBJECTAGG(key : value).
//
//pgast:node
type JsonObjectAgg struct {
	Constructor  *JsonAggConstructor `json:"constructor,omitempty"`
	Arg          *JsonKeyValue       `json:"arg,omitempty"`
	AbsentOnNull bool                `json:"absent_on_null,omitempty"`
	Unique       bool                `json:"unique,omitempty"`
}

// JsonArrayAgg is the aggregate JSON_ARRAYAGG(expr).
//
//pgast:node
type JsonArrayAgg struct {
	Constructor  *JsonAggConstructor `json:"constructor,omitempty"`
	Arg          *JsonValueExpr      `json:"arg,omitempty"`
	AbsentOnNull bool                `json:"absent_on_null,omitempty"`
}
