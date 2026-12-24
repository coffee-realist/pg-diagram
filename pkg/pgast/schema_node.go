package pgast

// The root of a tree, Node, and the value nodes.

// ParseResult is the tree of a parsed SQL string: the statements in source
// order.
type ParseResult struct {
	Version int32      `json:"version,omitempty"`
	Stmts   []*RawStmt `json:"stmts,omitempty"`
}

// Node holds one parse node of any kind, so that a list or a field can take
// nodes of different kinds. It can hold the types marked with a
// //pgast:node directive.
type Node struct {
	Node isNode_Node `json:"-"`
}

// Integer is an integer value: a number in an option, an array bound or the
// value of an integer A_Const.
//
//pgast:node
type Integer struct {
	Ival int32 `json:"ival,omitempty"`
}

// Float is a numeric value written as text, such as 1.5 or a number too large
// for Integer.
//
//pgast:node
type Float struct {
	Fval string `json:"fval"`
}

// Boolean is a boolean value: true or false.
//
//pgast:node
type Boolean struct {
	Boolval bool `json:"boolval"`
}

// String is a string value: a name, a part of a qualified name or the value
// of a string A_Const.
//
//pgast:node String_
type String struct {
	Sval string `json:"sval"`
}

// BitString is a bit-string value: B'101' or X'1F', kept as the lower-case
// prefix letter and the digits ("b101", "x1F").
//
//pgast:node
type BitString struct {
	Bsval string `json:"bsval"`
}

// List is a list of nodes inside a list, as in the rows of VALUES or the
// argument types of an operator name.
//
//pgast:node
type List struct {
	Items []*Node `json:"items,omitempty"`
}

// A_Const is a literal constant: 1, 1.5, 'text', B'101', true or NULL.
//
//pgast:node
//pgast:custom-marshal
type A_Const struct {
	Val      isA_Const_Val `json:"-"`
	Isnull   bool          `json:"isnull,omitempty"`
	Location int32         `json:"location,omitempty"`
}

// A_Const_Ival holds the value of an integer A_Const.
//
//pgast:variant A_Const.Val
type A_Const_Ival struct {
	Ival *Integer `json:"ival"`
}

// A_Const_Fval holds the value of a numeric A_Const.
//
//pgast:variant A_Const.Val
type A_Const_Fval struct {
	Fval *Float `json:"fval"`
}

// A_Const_Boolval holds the value of a boolean A_Const.
//
//pgast:variant A_Const.Val
type A_Const_Boolval struct {
	Boolval *Boolean `json:"boolval"`
}

// A_Const_Sval holds the value of a string A_Const.
//
//pgast:variant A_Const.Val
type A_Const_Sval struct {
	Sval *String `json:"sval"`
}

// A_Const_Bsval holds the value of a bit-string A_Const.
//
//pgast:variant A_Const.Val
type A_Const_Bsval struct {
	Bsval *BitString `json:"bsval"`
}

// RawStmt is one statement of a SQL string with its place in the source: the
// offset of its first byte and its length.
//
//pgast:node
type RawStmt struct {
	Stmt         *Node `json:"stmt,omitempty"`
	StmtLocation int32 `json:"stmt_location,omitempty"`
	StmtLen      int32 `json:"stmt_len,omitempty"`
}
