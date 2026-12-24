package pgast

// Visitor is what Walk calls for every message of a tree. If the visitor w
// that Visit returns is not nil, Walk visits each child of the message with
// w, followed by a call of w.Visit(nil).
type Visitor interface {
	Visit(node any) (w Visitor)
}

// Walk traverses a parse tree depth first, as ast.Walk of go/ast does: it
// calls v.Visit(node) and, unless that returns nil, walks the children of
// node with the returned visitor and then calls its Visit(nil).
//
// The nodes are pointers to messages such as *SelectStmt or *RangeVar. A
// *Node is never visited itself: Walk visits the message it holds, so a
// type switch in Visit sees the same types wherever a message sits in the
// tree. Nil messages are skipped.
func Walk(v Visitor, node any) {
	if n, ok := node.(*Node); ok {
		if node = nodeInner(n); node == nil {
			return
		}
	}
	if v = v.Visit(node); v == nil {
		return
	}
	walkChildren(v, node)
	v.Visit(nil)
}

type inspector func(any) bool

func (f inspector) Visit(node any) Visitor {
	if f(node) {
		return f
	}
	return nil
}

// Inspect traverses a parse tree depth first, as ast.Inspect of go/ast
// does: it calls f(node) and, if that returns true, inspects the children
// of node, followed by a call of f(nil).
func Inspect(node any, f func(any) bool) {
	Walk(inspector(f), node)
}
