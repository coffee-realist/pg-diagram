// Command pgastgen writes the generated code of package pgast from its
// schema, the hand-maintained files schema_*.go: the methods that make the
// structs nodes, getters, enum names, the walker and the JSON codec of the
// nodes that hold other nodes.
//
//	go generate ./pkg/pgast
//	go run ./tools/pgastgen -dir pkg/pgast
//
// # Schema
//
// A schema file declares node structs and enums and nothing else.
//
// Every struct is a parse node: the generator gives it the method of the
// interface Node, so that a field or a list of type Node can hold it. Node
// and Value, the interface of the value nodes, are declared by hand in
// node.go, never in the schema.
//
// Every exported field has a json tag with the key that libpg_query's JSON
// uses for it. The tags are the ones encoding/json reads, so they also hold
// the rules of the JSON output: `json:"key,omitempty"` is left out when it
// holds the zero value, as libpg_query does for almost every field, and
// `json:"key"` is always written (libpg_query writes the fields of the value
// nodes String, Float, BitString and Boolean even when they are empty).
// Integers, uint64 among them, are written as JSON numbers, as libpg_query
// writes them. An enum field has no omitempty: libpg_query writes every
// enum, even the value that is 0 in C, as in "op":"SETOP_NONE".
//
// A field holds a string, a bool, an int32, uint32, int64, uint64 or
// float64, an enum, a pointer to a struct of the schema, a slice of such
// pointers, a Node or a []Node; a Node or a list is never held through a
// pointer, and its tag has omitempty, as libpg_query leaves out a NULL
// field. A Node is written as libpg_query writes it, as an object with one
// key, the name of the node's struct ({"ColumnRef":{...}}); a nil pointer in
// a Node, or a nil element of a list, is written as {}. The generator writes the JSON of each struct with a
// Node or []Node field; encoding/json handles the other structs by their
// tags.
//
// One directive, //pgast:custom-json in the doc comment of a struct, says
// that the MarshalJSON and UnmarshalJSON of the struct are written by hand
// in another file of the package; the generator writes no JSON code for it.
// Only such a struct may have a field of type Value or with the json key -.
// A_Const uses it, as libpg_query writes it by rules of its own.
//
// An enum is a defined type of int32 with its values in one constant group
// of the iota form, numbered from zero in PostgreSQL's order:
//
//	const (
//		SortByDefault SortByDir = iota // SORTBY_DEFAULT
//		SortByAsc                      // SORTBY_ASC
//	)
//
// The first constant has the enum type and the value iota, the others only
// a name, and the line comment of each is its PostgreSQL name, which is its
// name in JSON. Any other form is refused.
//
// Every generated UnmarshalJSON refuses unknown keys, a Node object with
// more than one key and an unknown node name.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type enumValue struct {
	name string // Go constant, e.g. SetOperationNone
	json string // name in JSON, e.g. SETOP_NONE
}

type enum struct {
	name   string
	values []enumValue // in the order of their numbers, from 0
}

// kind tells how a field takes part in walking and in the JSON of nodes.
type kind int

const (
	scalar   kind = iota
	message1      // *Msg
	messages      // []*Msg
	node1         // Node or Value
	nodes         // []Node or []Value
)

type field struct {
	name   string // Go name
	typ    string // Go type as written in the schema
	tag    string // the tag literal, quotes included
	json   string // JSON key
	omit   bool   // the json tag has omitempty
	kind   kind
	isEnum bool
}

type message struct {
	name       string
	fields     []field
	customJSON bool
}

// hasNodes reports whether m holds a Node or a []Node, whose JSON the
// generator writes.
func (m message) hasNodes() bool {
	return slices.ContainsFunc(m.fields, func(f field) bool { return f.kind == node1 || f.kind == nodes })
}

type schema struct {
	enums    []enum
	messages []message
}

func main() {
	dir := flag.String("dir", ".", "directory of package pgast")
	flag.Parse()
	files, err := generate(*dir)
	if err == nil {
		err = write(*dir, files)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgastgen:", err)
		os.Exit(1)
	}
}

func write(dir string, files map[string][]byte) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		// Source files, readable by all like the rest of the tree.
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil { //nolint:gosec // see above
			return err
		}
	}
	return nil
}

// generate reads the schema files of dir and returns the generated files
// by name, formatted.
func generate(dir string) (map[string][]byte, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "schema_*.go"))
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	s, err := load(fset, files)
	if err != nil {
		return nil, err
	}
	return render(s)
}

func render(s *schema) (map[string][]byte, error) {
	writers := map[string]func(*bytes.Buffer, *schema){
		"ast_gen.go":  writeTypes,
		"walk_gen.go": writeWalk,
		"json_gen.go": writeJSON,
	}
	out := map[string][]byte{}
	for name, w := range writers {
		var b bytes.Buffer
		b.WriteString("// Code generated by pgastgen from schema_*.go. DO NOT EDIT.\n\npackage pgast\n\n")
		w(&b, s)
		src, err := format.Source(b.Bytes())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = src
	}
	return out, nil
}

// decl is a struct of the schema with its directives.
type decl struct {
	pos        token.Position
	name       string
	st         *ast.StructType
	directives map[string]bool
}

// handWritten are the types of package pgast that the schema uses but does
// not declare.
var handWritten = []string{"Node", "Value"}

func load(fset *token.FileSet, files []*ast.File) (*schema, error) {
	s := &schema{}
	enums := map[string]int{} // name -> index in s.enums
	var structs []decl
	var consts []*ast.GenDecl
	used := map[*ast.Comment]bool{} // directive comments read from a type's doc
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.TYPE && g.Tok != token.CONST {
				return nil, fmt.Errorf("%s: only types and constants belong in a schema file", fset.Position(d.Pos()))
			}
			if g.Tok == token.CONST {
				consts = append(consts, g)
				continue
			}
			for _, spec := range g.Specs {
				sp, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				doc := sp.Doc
				if doc == nil && len(g.Specs) == 1 {
					doc = g.Doc
				}
				dc := decl{pos: fset.Position(sp.Pos()), name: sp.Name.Name}
				var err error
				if dc.directives, err = directives(doc, used); err != nil {
					return nil, fmt.Errorf("%s: %w", dc.pos, err)
				}
				if slices.Contains(handWritten, dc.name) {
					return nil, fmt.Errorf("%s: %s is declared by hand in node.go, not in the schema", dc.pos, dc.name)
				}
				switch t := sp.Type.(type) {
				case *ast.Ident:
					if t.Name != "int32" || len(dc.directives) > 0 {
						return nil, fmt.Errorf("%s: %s: an enum is a defined type of int32 without directives", dc.pos, dc.name)
					}
					enums[dc.name] = len(s.enums)
					s.enums = append(s.enums, enum{name: dc.name})
				case *ast.StructType:
					dc.st = t
					structs = append(structs, dc)
				default:
					return nil, fmt.Errorf("%s: %s is neither a struct nor an enum", dc.pos, dc.name)
				}
			}
		}
		// A directive anywhere else would be ignored, and the code it asks
		// for would silently go missing.
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				text := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"), " \t")
				if strings.HasPrefix(text, "pgast:") && !used[c] {
					return nil, fmt.Errorf("%s: a directive belongs, as //pgast:..., in the doc comment of a type alone in its declaration", fset.Position(c.Pos()))
				}
			}
		}
	}
	for _, g := range consts {
		if err := readEnumValues(fset, g, s.enums, enums); err != nil {
			return nil, err
		}
	}
	for _, e := range s.enums {
		if len(e.values) == 0 {
			return nil, fmt.Errorf("enum %s has no values", e.name)
		}
	}
	structNames := map[string]bool{}
	for _, dc := range structs {
		structNames[dc.name] = true
	}
	for _, dc := range structs {
		m, err := readMessage(fset, dc, structNames, enums)
		if err != nil {
			return nil, err
		}
		s.messages = append(s.messages, m)
	}
	if len(s.messages) == 0 {
		return nil, errors.New("no schema structs found")
	}
	return s, nil
}

// directives returns the //pgast: directives of a doc comment and marks
// their comments in used.
func directives(doc *ast.CommentGroup, used map[*ast.Comment]bool) (map[string]bool, error) {
	ds := map[string]bool{}
	if doc == nil {
		return ds, nil
	}
	for _, c := range doc.List {
		text, ok := strings.CutPrefix(c.Text, "//pgast:")
		if !ok {
			continue
		}
		used[c] = true
		name, arg, _ := strings.Cut(text, " ")
		if name != "custom-json" {
			return nil, fmt.Errorf("unknown directive //pgast:%s", name)
		}
		if ds[name] {
			return nil, fmt.Errorf("directive //pgast:%s given twice", name)
		}
		if arg = strings.TrimSpace(arg); arg != "" {
			return nil, fmt.Errorf("directive //pgast:%s takes no argument, got %q", name, arg)
		}
		ds[name] = true
	}
	return ds, nil
}

// jsonName matches the PostgreSQL name of an enum value.
var jsonName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// readEnumValues reads a constant group of the iota form into the enum it
// is of.
func readEnumValues(fset *token.FileSet, g *ast.GenDecl, all []enum, byName map[string]int) error {
	if len(g.Specs) == 0 {
		return fmt.Errorf("%s: an empty constant group", fset.Position(g.Pos()))
	}
	first, ok := g.Specs[0].(*ast.ValueSpec)
	if !ok {
		return fmt.Errorf("%s: not a constant", fset.Position(g.Pos()))
	}
	pos := fset.Position(first.Pos())
	id, ok := first.Type.(*ast.Ident)
	if !ok {
		return fmt.Errorf("%s: the first constant of a group needs an enum type", pos)
	}
	i, ok := byName[id.Name]
	if !ok {
		return fmt.Errorf("%s: %s is not an enum of the schema", pos, id.Name)
	}
	e := &all[i]
	if len(e.values) > 0 {
		return fmt.Errorf("%s: enum %s has values in another constant group already", pos, e.name)
	}
	seen := map[string]bool{}
	for k, spec := range g.Specs {
		sp, ok := spec.(*ast.ValueSpec)
		if !ok {
			return fmt.Errorf("%s: not a constant", fset.Position(spec.Pos()))
		}
		pos := fset.Position(sp.Pos())
		if len(sp.Names) != 1 {
			return fmt.Errorf("%s: an enum constant is declared alone in its line", pos)
		}
		name := sp.Names[0].Name
		var isIota bool
		if len(sp.Values) == 1 {
			v, ok := sp.Values[0].(*ast.Ident)
			isIota = ok && v.Name == "iota"
		}
		if k == 0 && !isIota {
			return fmt.Errorf("%s: %s: an enum's first constant has the value iota, as in %s %s = iota", pos, name, name, e.name)
		}
		if k > 0 && (sp.Type != nil || sp.Values != nil) {
			return fmt.Errorf("%s: %s: an enum constant after the first is a bare name, numbered by iota", pos, name)
		}
		if sp.Comment == nil || len(sp.Comment.List) != 1 {
			return fmt.Errorf("%s: %s: an enum constant needs a line comment with its PostgreSQL name", pos, name)
		}
		pgName := strings.TrimSpace(strings.TrimPrefix(sp.Comment.List[0].Text, "//"))
		if !jsonName.MatchString(pgName) {
			return fmt.Errorf("%s: %s: the line comment %q is not a PostgreSQL name", pos, name, sp.Comment.List[0].Text)
		}
		if seen[pgName] {
			return fmt.Errorf("%s: %s: enum %s has the name %s twice", pos, name, e.name, pgName)
		}
		seen[pgName] = true
		e.values = append(e.values, enumValue{name: name, json: pgName})
	}
	return nil
}

// jsonTag returns the key of the json tag of f and whether it has
// omitempty, refusing options the generated code would not keep.
func jsonTag(fset *token.FileSet, owner string, f *ast.Field) (key string, omit bool, err error) {
	name := f.Names[0].Name
	pos := fset.Position(f.Pos())
	if f.Tag == nil {
		return "", false, fmt.Errorf("%s: %s.%s has no json tag", pos, owner, name)
	}
	tag, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return "", false, fmt.Errorf("%s: %s.%s: %w", pos, owner, name, err)
	}
	key, opts, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
	if key == "" {
		return "", false, fmt.Errorf("%s: %s.%s has no json key", pos, owner, name)
	}
	switch opts {
	case "":
	case "omitempty":
		omit = true
	default:
		return "", false, fmt.Errorf("%s: %s.%s: json option %q, only omitempty is known", pos, owner, name, opts)
	}
	return key, omit, nil
}

// scalars are the types of plain fields, which encoding/json writes as
// libpg_query does.
var scalars = map[string]bool{"string": true, "bool": true, "int32": true, "uint32": true, "int64": true, "uint64": true, "float64": true}

func readMessage(fset *token.FileSet, dc decl, structs map[string]bool, enums map[string]int) (message, error) {
	m := message{name: dc.name, customJSON: dc.directives["custom-json"]}
	keys := map[string]bool{}
	for _, f := range dc.st.Fields.List {
		pos := fset.Position(f.Pos())
		if len(f.Names) != 1 || !f.Names[0].IsExported() {
			return m, fmt.Errorf("%s: %s: every field is exported and named alone", pos, dc.name)
		}
		key, omit, err := jsonTag(fset, dc.name, f)
		if err != nil {
			return m, err
		}
		fl := field{name: f.Names[0].Name, typ: exprString(fset, f.Type), tag: f.Tag.Value, json: key, omit: omit}
		where := dc.name + "." + fl.name
		elem, isSlice := strings.CutPrefix(fl.typ, "[]")
		target, isPtr := strings.CutPrefix(elem, "*")
		_, fl.isEnum = enums[fl.typ]
		switch {
		case slices.Contains(handWritten, target) && isPtr:
			return m, fmt.Errorf("%s: %s: %s is an interface, held as %s, not through a pointer", pos, where, target, strings.Replace(fl.typ, "*", "", 1))
		case target == "Value" && !m.customJSON:
			return m, fmt.Errorf("%s: %s: a Value field needs //pgast:custom-json on %s", pos, where, dc.name)
		case slices.Contains(handWritten, target):
			fl.kind = node1
			if isSlice {
				fl.kind = nodes
			}
		case isPtr && structs[target]:
			fl.kind = message1
			if isSlice {
				fl.kind = messages
			}
		case structs[fl.typ]:
			return m, fmt.Errorf("%s: %s: a node is held through a pointer, as *%s", pos, where, fl.typ)
		case !fl.isEnum && !scalars[fl.typ]:
			return m, fmt.Errorf("%s: %s: type %s is not one a field may have", pos, where, fl.typ)
		}
		if (fl.kind == node1 || fl.kind == nodes) && !omit && !m.customJSON {
			return m, fmt.Errorf("%s: %s: a Node or list field has omitempty, as libpg_query leaves out a NULL one", pos, where)
		}
		if key == "-" && !m.customJSON {
			return m, fmt.Errorf("%s: %s: only a struct with //pgast:custom-json has a field with the json key -", pos, where)
		}
		if fl.isEnum && omit {
			return m, fmt.Errorf("%s: %s: an enum field has no omitempty, as libpg_query writes every enum", pos, where)
		}
		if key != "-" && keys[key] {
			return m, fmt.Errorf("%s: %s: the json key %q is taken by another field", pos, where, key)
		}
		keys[key] = true
		m.fields = append(m.fields, fl)
	}
	return m, nil
}

func exprString(fset *token.FileSet, e ast.Expr) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, e); err != nil {
		panic(err) // printing a parsed expression into memory cannot fail
	}
	return b.String()
}

func zero(f field) string {
	switch {
	case f.typ == "string":
		return `""`
	case f.typ == "bool":
		return "false"
	case f.kind != scalar, strings.HasPrefix(f.typ, "*"), strings.HasPrefix(f.typ, "[]"), strings.HasPrefix(f.typ, "map["):
		return "nil"
	}
	return "0"
}

func writeTypes(b *bytes.Buffer, s *schema) {
	b.WriteString("import \"strconv\"\n\n")
	for _, e := range s.enums {
		names := "_" + e.name + "_names"
		fmt.Fprintf(b, "var %s = [...]string{\n", names)
		for _, v := range e.values {
			fmt.Fprintf(b, "\t%s: %q,\n", v.name, v.json)
		}
		b.WriteString("}\n\n")
		fmt.Fprintf(b, "// String returns the PostgreSQL name of x, its name in JSON, or\n// %s(n) for a number n that is no value.\n", e.name)
		fmt.Fprintf(b, "func (x %s) String() string {\n\tif x >= 0 && int(x) < len(%s) {\n\t\treturn %s[x]\n\t}\n\treturn \"%s(\" + strconv.Itoa(int(x)) + \")\"\n}\n\n",
			e.name, names, names, e.name)
		fmt.Fprintf(b, "// MarshalText writes x by name, as libpg_query's JSON does.\n")
		fmt.Fprintf(b, "func (x %s) MarshalText() ([]byte, error) {\n\tif x >= 0 && int(x) < len(%s) {\n\t\treturn []byte(%s[x]), nil\n\t}\n\treturn nil, &enumError{%q, strconv.Itoa(int(x))}\n}\n\n",
			e.name, names, names, e.name)
		fmt.Fprintf(b, "// UnmarshalText reads x by its PostgreSQL name.\n")
		fmt.Fprintf(b, "func (x *%s) UnmarshalText(b []byte) error {\n\tswitch string(b) {\n", e.name)
		for _, v := range e.values {
			fmt.Fprintf(b, "\tcase %q:\n\t\t*x = %s\n", v.json, v.name)
		}
		fmt.Fprintf(b, "\tdefault:\n\t\treturn &enumError{%q, string(b)}\n\t}\n\treturn nil\n}\n\n", e.name)
	}
	for _, m := range s.messages {
		fmt.Fprintf(b, "func (*%s) node() {}\n", m.name)
	}
	b.WriteString("\n")
	for _, m := range s.messages {
		for _, f := range m.fields {
			fmt.Fprintf(b, "func (x *%s) Get%s() %s {\n\tif x != nil {\n\t\treturn x.%s\n\t}\n\treturn %s\n}\n\n", m.name, f.name, f.typ, f.name, zero(f))
		}
	}
}

func writeWalk(b *bytes.Buffer, s *schema) {
	b.WriteString("// walkChildren calls Walk(v, c) for every node c directly below node.\n")
	b.WriteString("func walkChildren(v Visitor, node Node) {\n\tswitch n := node.(type) {\n")
	for _, m := range s.messages {
		var body bytes.Buffer
		for _, f := range m.fields {
			switch f.kind {
			case message1, node1:
				// Walk skips a nil pointer in a Node, too.
				fmt.Fprintf(&body, "\t\tif n.%s != nil {\n\t\t\tWalk(v, n.%s)\n\t\t}\n", f.name, f.name)
			case messages:
				fmt.Fprintf(&body, "\t\tfor _, c := range n.%s {\n\t\t\tif c != nil {\n\t\t\t\tWalk(v, c)\n\t\t\t}\n\t\t}\n", f.name)
			case nodes:
				fmt.Fprintf(&body, "\t\tfor _, c := range n.%s {\n\t\t\tWalk(v, c)\n\t\t}\n", f.name)
			case scalar:
			}
		}
		if body.Len() == 0 {
			continue
		}
		fmt.Fprintf(b, "\tcase *%s:\n", m.name)
		b.Write(body.Bytes())
	}
	b.WriteString("\t}\n}\n")
}

func writeJSON(b *bytes.Buffer, s *schema) {
	b.WriteString("import \"encoding/json\"\n\n")
	b.WriteString("// newNode returns a new node of the struct named name, or nil when there\n// is no such struct.\n")
	b.WriteString("func newNode(name string) Node {\n\tswitch name {\n")
	for _, m := range s.messages {
		fmt.Fprintf(b, "\tcase %q:\n\t\treturn new(%s)\n", m.name, m.name)
	}
	b.WriteString("\t}\n\treturn nil\n}\n\n")
	for _, m := range s.messages {
		if m.customJSON || !m.hasNodes() {
			continue // written by hand, or by encoding/json from the tags
		}
		// The mirror has the fields of m in their order, each Node in a
		// jsonNode, which writes it as an object keyed by its name.
		mirror := strings.ToLower(m.name[:1]) + m.name[1:] + "JSON"
		fmt.Fprintf(b, "type %s struct {\n", mirror)
		for _, f := range m.fields {
			switch f.kind {
			case node1:
				opt := ""
				if f.omit {
					opt = ",omitzero" // jsonNode.IsZero is true for a nil Node only
				}
				fmt.Fprintf(b, "\t%s jsonNode `json:\"%s%s\"`\n", f.name, f.json, opt)
			case nodes:
				fmt.Fprintf(b, "\t%s []jsonNode %s\n", f.name, f.tag)
			case scalar, message1, messages:
				fmt.Fprintf(b, "\t%s %s %s\n", f.name, f.typ, f.tag)
			}
		}
		b.WriteString("}\n\n")
		fmt.Fprintf(b, "// MarshalJSON writes x as libpg_query does, each Node as an object keyed by\n// the name of its struct.\n")
		fmt.Fprintf(b, "func (x *%s) MarshalJSON() ([]byte, error) {\n\treturn json.Marshal(&%s{\n", m.name, mirror)
		for _, f := range m.fields {
			switch f.kind {
			case node1:
				fmt.Fprintf(b, "\t\t%s: jsonNode{x.%s},\n", f.name, f.name)
			case nodes:
				fmt.Fprintf(b, "\t\t%s: wrapNodes(x.%s),\n", f.name, f.name)
			case scalar, message1, messages:
				fmt.Fprintf(b, "\t\t%s: x.%s,\n", f.name, f.name)
			}
		}
		b.WriteString("\t})\n}\n\n")
		fmt.Fprintf(b, "// UnmarshalJSON reads x as libpg_query writes it, refusing unknown keys.\n")
		fmt.Fprintf(b, "func (x *%s) UnmarshalJSON(data []byte) error {\n\tvar j %s\n\tif err := decodeStrict(data, &j); err != nil {\n\t\treturn err\n\t}\n\t*x = %s{\n",
			m.name, mirror, m.name)
		for _, f := range m.fields {
			switch f.kind {
			case node1:
				fmt.Fprintf(b, "\t\t%s: j.%s.n,\n", f.name, f.name)
			case nodes:
				fmt.Fprintf(b, "\t\t%s: unwrapNodes(j.%s),\n", f.name, f.name)
			case scalar, message1, messages:
				fmt.Fprintf(b, "\t\t%s: j.%s,\n", f.name, f.name)
			}
		}
		b.WriteString("\t}\n\treturn nil\n}\n\n")
	}
}
