package pgast

// The root of a tree, the value nodes and A_Const.

// ParseResult is the tree of a parsed SQL string: the statements in source
// order.
type ParseResult struct {
	Version int32      `json:"version,omitempty"`
	Stmts   []*RawStmt `json:"stmts,omitempty"`
}

// Integer is an integer value: a number in an option, an array bound or the
// value of an integer A_Const.
type Integer struct {
	Ival int32 `json:"ival,omitempty"`
}

// Float is a numeric value written as text, such as 1.5 or a number too large
// for Integer.
type Float struct {
	Fval string `json:"fval"`
}

// Boolean is a boolean value: true or false.
type Boolean struct {
	Boolval bool `json:"boolval"`
}

// String is a string value: a name, a part of a qualified name or the value
// of a string A_Const.
type String struct {
	Sval string `json:"sval"`
}

// BitString is a bit-string value: B'101' or X'1F', kept as the lower-case
// prefix letter and the digits ("b101", "x1F").
type BitString struct {
	Bsval string `json:"bsval"`
}

// List is a list of nodes inside a list, as in the rows of VALUES or the
// argument types of an operator name.
type List struct {
	Items []Node `json:"items,omitempty"`
}

// A_Const is a literal constant: 1, 1.5, 'text', B'101', true or NULL. Val holds
// the value, nil for NULL; its JSON is written by hand.
//
//pgast:custom-json
type A_Const struct {
	Val      Value `json:"-"`
	Isnull   bool  `json:"isnull,omitempty"`
	Location int32 `json:"location,omitempty"`
}

// RawStmt is one statement of a SQL string with its place in the source: the
// offset of its first byte and its length.
type RawStmt struct {
	Stmt         Node  `json:"stmt,omitempty"`
	StmtLocation int32 `json:"stmt_location,omitempty"`
	StmtLen      int32 `json:"stmt_len,omitempty"`
}
