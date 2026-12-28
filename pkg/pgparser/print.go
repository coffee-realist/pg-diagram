package pgparser

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// The printer turns parse trees back into SQL text exactly as libpg_query's
// deparser does. It is written from the observed output of libpg_query
// (the oracle tables in testdata/parser/ast and tools/pgoracle), not from
// its source, and works in two stages:
//
//  1. The node printers (methods of printer in print_*.go) append tokens to
//     a stream: words, punctuation and a few markers. They decide what is
//     written and where parentheses go, never how blanks are placed.
//  2. render joins the tokens into text. Each token says whether it sticks
//     to its left or right neighbour; between two tokens that do not stick
//     the renderer writes one blank.
//
// The joining rules of libpg_query, as observed:
//
//   - Words are separated by one blank: "x IS NOT NULL", "a + b".
//   - "(" and "[" stick to what follows and ")", "]" and "," to what
//     precedes: "f(a, b)", "x[1:2]". An opening parenthesis sticks to its
//     left neighbour after a function name or ARRAY and a subscript
//     ("f(", "ARRAY[", "a[1]"), but not after keywords ("IN (", "OVER (",
//     "TRIM (", "extract (", "EXISTS (").
//   - "::" and "." stick on both sides: "x::int", "(a).b".
//   - An empty operand still takes its blank, which is how the doubled
//     blanks of libpg_query come out: TRIM (BOTH  FROM x) has no trim
//     characters, x IS  NORMALIZED no normal form, and IS NORMALIZED and
//     OVERLAPS end in an empty operand, which leaves a blank before what
//     follows ("f(x IS  NORMALIZED )"). The printers write such an operand
//     as blank().
//   - In a few places libpg_query drops the blanks written so far before it
//     goes on (before AND, after the operand and the results of CASE, after
//     the lists of a window and at its end, and at the end of the text);
//     the printers mark them with trim().
//   - "USING op" in an ORDER BY item sticks to a following NULLS FIRST or
//     NULLS LAST: "y USING >NULLS LAST".
//
// Parenthesisation is a model of classes and positions (exprClass and
// operand positions in print_expr.go): every expression node has a class,
// every operand position names the set of classes it wraps in parentheses,
// and the parentheses of the source play no part, since the parser does
// not keep them.

// maxPrintDepth bounds the nesting the printer follows, so that a deep or
// cyclic tree fails with errPrintDepth instead of exhausting the stack. It
// counts one level per expression, statement, FROM item, grouping set and
// NESTED column of JSON_TABLE, and two for an array constructor and an
// indirection.
const maxPrintDepth = 2000

var (
	// errNotPrintable is the error, wrapped with the node kind, for nodes
	// that libpg_query does not deparse in the place where they stand or
	// that the printer does not support.
	errNotPrintable = errors.New("pgparser: cannot print node")
	// errPrintDepth is the error for trees nested deeper than maxPrintDepth.
	errPrintDepth = errors.New("pgparser: tree nested too deeply to print")
)

// printExpr prints an expression as libpg_query prints it in a select list:
// the deparse of "SELECT <expr>" without "SELECT ".
func printExpr(n pgast.Node) (out string, err error) {
	defer recoverPrint(&err)
	p := &printer{}
	p.checkTree(n)
	p.expr(n)
	return p.result()
}

// printSelect prints a SELECT statement as libpg_query deparses it.
func printSelect(sel *pgast.SelectStmt) (out string, err error) {
	defer recoverPrint(&err)
	p := &printer{}
	p.checkTree(sel)
	p.selectStmt(sel)
	return p.result()
}

// recoverPrint turns a runtime error of a printer into errNotPrintable.
// The printers expect the trees the parser builds; a tree built by hand
// may lack what they rely on, such as a type name in a cast, and must give
// an error rather than a crash.
func recoverPrint(err *error) {
	r := recover()
	if r == nil {
		return
	}
	re, ok := r.(runtime.Error)
	if !ok {
		panic(r)
	}
	*err = fmt.Errorf("%w: malformed tree: %v", errNotPrintable, re)
}

// checkTree fails the print of a tree that holds a nil pointer as a Node or
// a Value, such as Node((*ColumnRef)(nil)), which the parser never builds.
// It walks the tree without recursion and visits a shared node once, so a
// deep or cyclic tree is left to the depth bound of the printers.
func (p *printer) checkTree(root pgast.Node) {
	stack := []reflect.Value{reflect.ValueOf(&root).Elem()}
	seen := map[uintptr]bool{}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch v.Kind() {
		case reflect.Interface:
			if v.IsNil() {
				continue
			}
			if e := v.Elem(); e.Kind() == reflect.Pointer && e.IsNil() {
				p.fail(fmt.Errorf("%w: nil %s", errNotPrintable, e.Type()))
				return
			}
			stack = append(stack, v.Elem())
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				continue
			}
			seen[v.Pointer()] = true
			stack = append(stack, v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				stack = append(stack, v.Field(i))
			}
		case reflect.Slice:
			for i := range v.Len() {
				stack = append(stack, v.Index(i))
			}
		default:
		}
	}
}

// tokenFlags say how a token joins its neighbours.
type tokenFlags uint8

const (
	// stickLeft: no blank between this token and the one before it.
	stickLeft tokenFlags = 1 << iota
	// stickRight: no blank between this token and the one after it.
	stickRight
	// markTrim: not text; the renderer drops the blanks written so far.
	markTrim
	// markStick: not text; the next token sticks to the one before it.
	markStick
)

// printToken is one element of the stream the node printers write.
type printToken struct {
	text  string
	flags tokenFlags
}

// printer collects the token stream of one statement or expression. Its
// methods append tokens; the first failure is kept in err and makes the
// whole print fail, so printers need not check for errors after each call.
//
// The methods for the printers of other files:
//
//   - word, words, ident, name: text tokens;
//   - open, call, close, comma, attach, sub, subClose, glued, parens:
//     punctuation;
//   - blank, trim, stick: the markers of the joining rules above;
//   - expr, exprAt, exprList, typeName, sortList, windowDef: nested nodes;
//   - fail, failNode: errors.
type printer struct {
	toks  []printToken
	depth int
	err   error
}

func (p *printer) add(text string, flags tokenFlags) {
	p.toks = append(p.toks, printToken{text: text, flags: flags})
}

// word appends a word: a keyword, a literal, an operator or a name already
// quoted. It is separated from its neighbours by blanks.
func (p *printer) word(s string) { p.add(s, 0) }

// words appends several words.
func (p *printer) words(ws ...string) {
	for _, w := range ws {
		p.word(w)
	}
}

// ident appends an identifier, quoted as quote_identifier does.
func (p *printer) ident(s string) { p.word(quoteIdent(s)) }

// name appends a qualified name of String nodes: quoted parts joined with
// dots. An empty name and other nodes in the list fail.
func (p *printer) name(names []pgast.Node) {
	if len(names) == 0 {
		p.fail(fmt.Errorf("%w: empty name", errNotPrintable))
		return
	}
	parts := make([]string, 0, len(names))
	for _, n := range names {
		s, ok := n.(*pgast.String)
		if !ok || s == nil {
			p.failNode(n)
			return
		}
		parts = append(parts, quoteIdent(s.Sval))
	}
	p.word(strings.Join(parts, "."))
}

// open appends "(" after a keyword or at the start of an operand: a blank
// before it, none after.
func (p *printer) open() { p.add("(", stickRight) }

// call appends "(" that sticks on both sides, after a function name, ARRAY
// and the like.
func (p *printer) call() { p.add("(", stickLeft|stickRight) }

// close appends ")".
func (p *printer) close() { p.add(")", stickLeft) }

// comma appends "," between list items.
func (p *printer) comma() { p.add(",", stickLeft) }

// attach appends punctuation that sticks to what precedes it and takes a
// blank before what follows, such as the ":" after a key of JSON_OBJECT.
func (p *printer) attach(s string) { p.add(s, stickLeft) }

// sub appends "[" of a subscript or of ARRAY[.
func (p *printer) sub() { p.add("[", stickLeft|stickRight) }

// subClose appends "]".
func (p *printer) subClose() { p.add("]", stickLeft) }

// glued appends text that sticks on both sides, such as "::", "." or ":".
func (p *printer) glued(s string) { p.add(s, stickLeft|stickRight) }

// blank appends an empty operand: it takes its blank before it like a word
// and adds no text (see the joining rules).
func (p *printer) blank() { p.add("", 0) }

// trim marks a place where libpg_query drops the blanks written so far.
func (p *printer) trim() { p.add("", markTrim) }

// stick makes the next token stick to the one before it.
func (p *printer) stick() { p.add("", markStick) }

// parens appends "(", what body appends and ")".
func (p *printer) parens(body func()) {
	p.open()
	body()
	p.close()
}

// fail records err unless an error is already recorded.
func (p *printer) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// failNode records that n cannot be printed where it stands.
func (p *printer) failNode(n pgast.Node) {
	p.fail(fmt.Errorf("%w: %T", errNotPrintable, n))
}

// enter counts one level of nesting and reports whether printing may go
// on; leave undoes it.
func (p *printer) enter() bool {
	p.depth++
	if p.depth >= maxPrintDepth {
		p.fail(errPrintDepth)
	}
	return p.err == nil
}

func (p *printer) leave() { p.depth-- }

func (p *printer) result() (string, error) {
	if p.err != nil {
		return "", p.err
	}
	return render(p.toks), nil
}

// render joins a token stream into text by the joining rules above.
func render(toks []printToken) string {
	var b []byte
	stuck := true // no blank before the first token
	for _, t := range toks {
		switch {
		case t.flags&markTrim != 0:
			b = trimBlanks(b)
		case t.flags&markStick != 0:
			stuck = true
		default:
			if !stuck && t.flags&stickLeft == 0 {
				b = append(b, ' ')
			}
			b = append(b, t.text...)
			stuck = t.flags&stickRight != 0
		}
	}
	return string(trimBlanks(b))
}

func trimBlanks(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == ' ' {
		b = b[:len(b)-1]
	}
	return b
}
