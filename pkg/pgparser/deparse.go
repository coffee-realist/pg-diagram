package pgparser

import (
	"errors"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The deparser ports the expression part of libpg_query's deparser
// (postgres_deparse.c of pg_query_go v6.2) without pretty printing. That
// deparser writes into "parts" that it joins at the end with single
// spaces, dropping one trailing space of each part and the space before a
// part that starts with ")"; the odd spacing that results, such as the two
// spaces of "x IS  NORMALIZED", is part of what must be reproduced, so the
// parts are kept here too.

// errNoDeparse is returned for nodes the deparser does not print.
var errNoDeparse = errors.New("pgparser: cannot deparse")

// maxDeparseDepth bounds the recursion of the deparser; trees from the
// parser are shallower.
const maxDeparseDepth = 2000

// deparseCtx is DeparseNodeContext: what the caller of a node expects,
// which changes how some nodes print.
type deparseCtx uint8

const (
	ctxNone deparseCtx = iota
	ctxAExpr
	ctxFuncExpr
	ctxConstant
	ctxSetOp // a branch of a set operation
)

// deparser is the state of printing one expression.
type deparser struct {
	parts [][]byte
	// touched has an entry per nesting level: whether the level has a part
	// group yet, which the C code creates on the first write.
	touched []bool
	depth   int
	err     error
}

// deparseNode prints an expression as libpg_query's deparser prints it in a
// select list: the deparse of "SELECT <expr>" without "SELECT ".
func deparseNode(n pgast.Node) (string, error) {
	if n == nil {
		return "", errNoDeparse
	}
	d := &deparser{parts: make([][]byte, 1), touched: []bool{true}}
	if as[*pgast.ColumnRef](n) != nil {
		d.columnRef(as[*pgast.ColumnRef](n))
	} else {
		d.expr(n, ctxAExpr)
	}
	// deparseTargetList and deparseSelectStmt end the list like this.
	d.writeByte(' ')
	d.removeTrailingSpace()
	if d.err != nil {
		return "", d.err
	}
	return d.emit(), nil
}

// cur returns the current part.
func (d *deparser) cur() *[]byte {
	d.touched[len(d.touched)-1] = true
	return &d.parts[len(d.parts)-1]
}

func (d *deparser) write(s string) {
	p := d.cur()
	*p = append(*p, s...)
}

func (d *deparser) writeByte(c byte) {
	p := d.cur()
	*p = append(*p, c)
}

// removeTrailingSpace drops one space at the end of the current part.
func (d *deparser) removeTrailingSpace() {
	p := d.cur()
	if n := len(*p); n > 0 && (*p)[n-1] == ' ' {
		*p = (*p)[:n-1]
	}
}

// appendPart starts a new part; dedupe drops the current one if empty.
func (d *deparser) appendPart(dedupe bool) {
	if dedupe && len(*d.cur()) == 0 && len(d.parts) > 1 {
		d.parts = d.parts[:len(d.parts)-1]
	}
	d.parts = append(d.parts, nil)
}

// appendPartGroup starts a clause such as WHEN or ELSE: its keyword stands
// apart from what follows it as a part of its own.
func (d *deparser) appendPartGroup(keyword string) {
	if d.touched[len(d.touched)-1] {
		d.removeTrailingSpace()
	}
	d.appendPart(false)
	d.write(keyword)
	d.appendPart(false)
}

// increaseNesting and decreaseNesting bracket nested clauses; only the new
// part after the nesting shows in the output without pretty printing.
func (d *deparser) increaseNesting() {
	d.cur()
	d.touched = append(d.touched, false)
}

func (d *deparser) decreaseNesting() {
	d.touched = d.touched[:len(d.touched)-1]
	d.appendPart(true)
}

// emit joins the parts as deparseEmit does.
func (d *deparser) emit() string {
	parts := d.parts
	if len(parts) > 0 && len(parts[len(parts)-1]) == 0 {
		parts = parts[:len(parts)-1]
	}
	var out []byte
	trim := func() {
		if n := len(out); n > 0 && out[n-1] == ' ' {
			out = out[:n-1]
		}
	}
	for i := range parts {
		s := parts[i]
		if len(s) > 0 && (s[0] == ')' || s[0] == ';') {
			trim()
		}
		out = append(out, s...)
		trim()
		if i < len(parts)-1 && (len(out) == 0 || out[len(out)-1] != '(') {
			out = append(out, ' ')
		}
	}
	return string(out)
}

// enter counts a level of recursion; it fails the deparse past the bound.
func (d *deparser) enter() bool {
	d.depth++
	if d.depth > maxDeparseDepth && d.err == nil {
		d.err = errNoDeparse
	}
	return d.err == nil
}

func (d *deparser) leave() { d.depth-- }

// fail records that the tree holds something the deparser does not print.
func (d *deparser) fail() {
	if d.err == nil {
		d.err = errNoDeparse
	}
}
