package pgast

import "reflect"

// Node is a parse node. All node types implement it: the pointers to the
// structs of this package, such as *SelectStmt, *ColumnRef and *String. A
// field or a list of type Node holds nodes of any kind, where PostgreSQL has
// a Node pointer or a List of them, and a type switch tells the kind:
//
//	switch n := stmt.(type) {
//	case *SelectStmt:
//		...
//	case *CreateStmt:
//		...
//	}
//
// A nil Node and a nil pointer in a Node, such as Node((*ColumnRef)(nil)),
// both stand for no node, and Walk visits neither. In JSON a nil Node field
// is left out and a nil pointer is written as {}, as are both in a list.
type Node interface {
	node()
}

// Value is a value node of PostgreSQL's value.h: *Integer, *Float,
// *Boolean, *String or *BitString. It is the type of the value of an
// A_Const.
type Value interface {
	Node
	value()
}

func (*Integer) value()   {}
func (*Float) value()     {}
func (*Boolean) value()   {}
func (*String) value()    {}
func (*BitString) value() {}

// isNil reports whether n holds no node: n is nil or a nil pointer, as
// every node type is a pointer.
func isNil(n Node) bool {
	return n == nil || reflect.ValueOf(n).IsNil()
}

// GetIval returns the value of an integer constant, or nil when x holds a
// value of another kind.
func (x *A_Const) GetIval() *Integer {
	v, _ := x.GetVal().(*Integer)
	return v
}

// GetFval returns the value of a numeric constant, or nil when x holds a
// value of another kind.
func (x *A_Const) GetFval() *Float {
	v, _ := x.GetVal().(*Float)
	return v
}

// GetBoolval returns the value of a boolean constant, or nil when x holds a
// value of another kind.
func (x *A_Const) GetBoolval() *Boolean {
	v, _ := x.GetVal().(*Boolean)
	return v
}

// GetSval returns the value of a string constant, or nil when x holds a
// value of another kind.
func (x *A_Const) GetSval() *String {
	v, _ := x.GetVal().(*String)
	return v
}

// GetBsval returns the value of a bit-string constant, or nil when x holds
// a value of another kind.
func (x *A_Const) GetBsval() *BitString {
	v, _ := x.GetVal().(*BitString)
	return v
}
