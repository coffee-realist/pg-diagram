package pgast

// Visitor is what Walk calls for every node of a tree. If the visitor w
// that Visit returns is not nil, Walk visits each child of the node with
// w, followed by a call of w.Visit(nil).
type Visitor interface {
	Visit(node Node) (w Visitor)
}

// Walk traverses a parse tree depth first, as ast.Walk of go/ast does: it
// calls v.Visit(node) and, unless that returns nil, walks the children of
// node with the returned visitor and then calls its Visit(nil). The
// children are the nodes in the fields of node, in the order of the fields.
// A nil node, or a nil pointer in node, is not visited: Walk returns at
// once.
func Walk(v Visitor, node Node) {
	if isNil(node) {
		return
	}
	if v = v.Visit(node); v == nil {
		return
	}
	walkChildren(v, node)
	v.Visit(nil)
}

type inspector func(Node) bool

func (f inspector) Visit(node Node) Visitor {
	if f(node) {
		return f
	}
	return nil
}

// Inspect traverses a parse tree depth first, as ast.Inspect of go/ast
// does: it calls f(node) and, if that returns true, inspects the children
// of node, followed by a call of f(nil).
func Inspect(node Node, f func(Node) bool) {
	Walk(inspector(f), node)
}
