package pgast

// Constructors of the nodes that the grammar builds most often, each
// wrapped in a Node. A location is the byte offset of the node in the
// source, or -1 when it has none.

// MakeStrNode returns a String node: a name, a part of a qualified name or
// a keyword used as an option value.
func MakeStrNode(str string) *Node {
	return &Node{Node: &Node_String_{String_: &String{Sval: str}}}
}

// MakeAConstStrNode returns the string literal str.
func MakeAConstStrNode(str string, location int32) *Node {
	return &Node{Node: &Node_AConst{AConst: &A_Const{
		Val:      &A_Const_Sval{Sval: &String{Sval: str}},
		Location: location,
	}}}
}

// MakeIntNode returns an Integer node, as in an array bound or an option
// value. Integer holds 32 bits, as in PostgreSQL; the callers pass integer
// tokens, which the lexer makes only of values that fit.
func MakeIntNode(ival int64) *Node {
	return &Node{Node: &Node_Integer{Integer: &Integer{Ival: int32(ival)}}} //nolint:gosec // see above
}

// MakeAConstIntNode returns the integer literal ival, which fits in 32
// bits as for MakeIntNode.
func MakeAConstIntNode(ival int64, location int32) *Node {
	return &Node{Node: &Node_AConst{AConst: &A_Const{
		Val:      &A_Const_Ival{Ival: &Integer{Ival: int32(ival)}}, //nolint:gosec // see MakeIntNode
		Location: location,
	}}}
}

// MakeListNode returns a List node of items, as a list inside a list.
func MakeListNode(items []*Node) *Node {
	return &Node{Node: &Node_List{List: &List{Items: items}}}
}

// MakeResTargetNodeWithVal returns a ResTarget without a name: an item of a
// SELECT list.
func MakeResTargetNodeWithVal(val *Node, location int32) *Node {
	return &Node{Node: &Node_ResTarget{ResTarget: &ResTarget{Val: val, Location: location}}}
}

// MakeColumnRefNode returns a ColumnRef of fields, String nodes with an
// A_Star last for t.*.
func MakeColumnRefNode(fields []*Node, location int32) *Node {
	return &Node{Node: &Node_ColumnRef{ColumnRef: &ColumnRef{Fields: fields, Location: location}}}
}
