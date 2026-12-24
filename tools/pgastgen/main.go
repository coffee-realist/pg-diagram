// Command pgastgen writes the generated code of package pgast from its
// schema, the hand-maintained files schema_*.go: getters, oneof wrappers,
// enum names, the walker and the JSON codec of oneofs.
//
//	go generate ./pkg/pgast
//	go run ./tools/pgastgen -dir pkg/pgast
//
// # Schema
//
// A schema file declares node structs and enums and nothing else.
//
// A struct is a parse node. Every exported field has a json tag with the
// key that libpg_query's JSON uses for it. The tags are the ones
// encoding/json reads, so they also hold the rules of the JSON output:
// `json:"key,omitempty"` is left out when it holds the zero value, as
// libpg_query does for almost every field, and `json:"key"` is always
// written (libpg_query writes the fields of the value nodes String, Float,
// BitString and Boolean even when they are empty). Integers, uint64 among
// them, are written as JSON numbers, as libpg_query writes them.
//
// A field whose type is an interface named is<Message>_<Field>, tagged
// `json:"-"`, is a oneof: it holds one of several variants. The generator
// declares the interface and writes the JSON of the struct by hand: the
// variant that is set becomes one more key. A struct has at most one oneof.
//
// Directives, in the doc comment of a struct, say the rest:
//
//   - //pgast:node makes the struct a variant of Node.Node: the generator
//     writes a wrapper Node_X{X *T} and a getter Node.GetX, where X is T
//     without underscores, and the JSON key is the name of T. //pgast:node X
//     gives X when it is not that name, as for String (String_) and
//     CTECycleClause (CtecycleClause); these names are part of the API.
//   - //pgast:variant Message.Field makes a struct with a single field a
//     variant of that oneof, written by hand; its field's json tag is the
//     JSON key of the variant (A_Const_Ival holds the "ival" of an A_Const).
//   - //pgast:custom-marshal says the MarshalJSON of a struct with a oneof
//     is written by hand in another file of the package; the generator
//     writes only its UnmarshalJSON. A_Const uses it, as libpg_query writes
//     it by rules of its own.
//
// An enum is a defined type of int32 with typed constants named
// Enum_VALUE; the JSON writes VALUE. Zero is the value Enum_..._UNDEFINED.
//
// Decoding of every generated UnmarshalJSON refuses unknown keys and more
// than one variant.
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
	"slices"
	"strconv"
	"strings"
)

type enumValue struct {
	name   string // Go constant, e.g. SetOperation_SETOP_NONE
	json   string // name in JSON, e.g. SETOP_NONE
	number int64
}

type enum struct {
	name   string
	values []enumValue
}

type field struct {
	name string // Go name
	typ  string // Go type as written in the schema
	json string // JSON key, "-" for a oneof
	// oneof is the interface type of a oneof field, empty for other fields.
	oneof string
}

type message struct {
	name          string
	fields        []field
	customMarshal bool
}

// variant is one case of a oneof: the wrapper struct and its single field.
type variant struct {
	wrapper string // e.g. Node_SelectStmt
	field   string // e.g. SelectStmt
	typ     string // e.g. *SelectStmt
	json    string // key in JSON, e.g. SelectStmt
	// generated is true for a wrapper the generator declares (Node's).
	generated bool
}

type schema struct {
	enums    []enum
	messages []message
	oneofs   map[string][]variant // interface name -> variants in schema order
}

// nodeOneof is the oneof that //pgast:node adds variants to.
const nodeOneof = "isNode_Node"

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

// decl is a type of the schema with its directives.
type decl struct {
	pos        token.Position
	name       string
	st         *ast.StructType
	directives map[string]string // name -> argument
}

func load(fset *token.FileSet, files []*ast.File) (*schema, error) {
	s := &schema{oneofs: map[string][]variant{}}
	enums := map[string]int{} // name -> index in s.enums
	var structs []decl
	var consts []*ast.ValueSpec
	used := map[*ast.Comment]bool{} // directive comments read from a type's doc
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				return nil, fmt.Errorf("%s: only types and constants belong in a schema file", fset.Position(d.Pos()))
			}
			for _, sp := range g.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					doc := sp.Doc
					if doc == nil && len(g.Specs) == 1 {
						doc = g.Doc
					}
					dc := decl{pos: fset.Position(sp.Pos()), name: sp.Name.Name}
					var err error
					if dc.directives, err = directives(doc, used); err != nil {
						return nil, fmt.Errorf("%s: %w", dc.pos, err)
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
				case *ast.ValueSpec:
					consts = append(consts, sp)
				}
			}
		}
		// A directive anywhere else would be ignored, and the node it should
		// make would silently go missing.
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				text := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"), " \t")
				if strings.HasPrefix(text, "pgast:") && !used[c] {
					return nil, fmt.Errorf("%s: a directive belongs, as //pgast:..., in the doc comment of a type alone in its declaration", fset.Position(c.Pos()))
				}
			}
		}
	}
	for _, sp := range consts {
		if err := readEnumValue(fset, sp, s.enums, enums); err != nil {
			return nil, err
		}
	}
	for _, e := range s.enums {
		if !slices.ContainsFunc(e.values, func(v enumValue) bool { return v.number == 0 && strings.HasSuffix(v.name, "_UNDEFINED") }) {
			return nil, fmt.Errorf("enum %s has no zero value named ..._UNDEFINED", e.name)
		}
	}
	type variantOf struct {
		pos   token.Position
		oneof string // Message.Field
		v     variant
	}
	var hand []variantOf
	for _, dc := range structs {
		if target, ok := dc.directives["variant"]; ok {
			v, err := readVariant(fset, dc)
			if err != nil {
				return nil, err
			}
			hand = append(hand, variantOf{dc.pos, target, v})
			continue
		}
		m, err := readMessage(fset, dc)
		if err != nil {
			return nil, err
		}
		s.messages = append(s.messages, m)
		if fld, ok := dc.directives["node"]; ok {
			if fld == "" {
				fld = strings.ReplaceAll(dc.name, "_", "")
			}
			s.oneofs[nodeOneof] = append(s.oneofs[nodeOneof], variant{
				wrapper: "Node_" + fld, field: fld, typ: "*" + dc.name, json: dc.name, generated: true,
			})
		}
	}
	oneofOf := map[string]string{} // Message.Field -> interface
	for _, m := range s.messages {
		for _, f := range m.fields {
			if f.oneof != "" {
				oneofOf[m.name+"."+f.name] = f.oneof
			}
		}
	}
	for _, h := range hand {
		iface, ok := oneofOf[h.oneof]
		if !ok {
			return nil, fmt.Errorf("%s: %s: no oneof %s", h.pos, h.v.wrapper, h.oneof)
		}
		s.oneofs[iface] = append(s.oneofs[iface], h.v)
	}
	for _, m := range s.messages {
		for _, f := range m.fields {
			if f.oneof == "" {
				continue
			}
			if len(s.oneofs[f.oneof]) == 0 {
				return nil, fmt.Errorf("%s.%s: oneof %s has no variants", m.name, f.name, f.oneof)
			}
			// The variants' keys sit next to the plain fields' in one JSON
			// object, where encoding/json would drop clashing keys silently.
			keys := map[string]bool{}
			for _, o := range m.fields {
				keys[o.json] = true
			}
			for _, v := range s.oneofs[f.oneof] {
				if keys[v.json] {
					return nil, fmt.Errorf("%s.%s: variant %s has the JSON key %q of another field or variant", m.name, f.name, v.wrapper, v.json)
				}
				keys[v.json] = true
			}
		}
	}
	if _, ok := oneofOf["Node.Node"]; !ok && len(s.oneofs[nodeOneof]) > 0 {
		return nil, errors.New("//pgast:node needs a struct Node with a oneof field Node")
	}
	if len(s.messages) == 0 {
		return nil, errors.New("no schema structs found")
	}
	return s, nil
}

// directives returns the //pgast: directives of a doc comment and marks
// their comments in used.
func directives(doc *ast.CommentGroup, used map[*ast.Comment]bool) (map[string]string, error) {
	ds := map[string]string{}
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
		arg = strings.TrimSpace(arg)
		switch name {
		case "node", "variant", "custom-marshal":
		default:
			return nil, fmt.Errorf("unknown directive //pgast:%s", name)
		}
		if _, dup := ds[name]; dup {
			return nil, fmt.Errorf("directive //pgast:%s given twice", name)
		}
		// variant needs an argument, custom-marshal takes none, node may have one.
		if name == "variant" && arg == "" || name == "custom-marshal" && arg != "" {
			return nil, fmt.Errorf("directive //pgast:%s: wrong argument %q", name, arg)
		}
		ds[name] = arg
	}
	return ds, nil
}

func readEnumValue(fset *token.FileSet, sp *ast.ValueSpec, all []enum, byName map[string]int) error {
	pos := fset.Position(sp.Pos())
	id, ok := sp.Type.(*ast.Ident)
	if !ok || len(sp.Names) != 1 || len(sp.Values) != 1 {
		return fmt.Errorf("%s: a constant needs an enum type and a value of its own", pos)
	}
	i, ok := byName[id.Name]
	if !ok {
		return fmt.Errorf("%s: %s is not an enum of the schema", pos, id.Name)
	}
	e := &all[i]
	name := sp.Names[0].Name
	json, ok := strings.CutPrefix(name, e.name+"_")
	if !ok {
		return fmt.Errorf("%s: %s does not start with %s_", pos, name, e.name)
	}
	lit, ok := sp.Values[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return fmt.Errorf("%s: %s: the value is not an integer literal", pos, name)
	}
	n, err := strconv.ParseInt(lit.Value, 0, 32)
	if err != nil {
		return fmt.Errorf("%s: %s: %w", pos, name, err)
	}
	e.values = append(e.values, enumValue{name: name, json: json, number: n})
	return nil
}

// jsonKey returns the key of the json tag of f, "-" for a oneof.
func jsonKey(fset *token.FileSet, owner string, f *ast.Field) (string, error) {
	name := f.Names[0].Name
	if f.Tag == nil {
		return "", fmt.Errorf("%s: %s.%s has no json tag", fset.Position(f.Pos()), owner, name)
	}
	tag, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return "", fmt.Errorf("%s: %s.%s: %w", fset.Position(f.Pos()), owner, name, err)
	}
	key, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
	if key == "" {
		return "", fmt.Errorf("%s: %s.%s has no json key", fset.Position(f.Pos()), owner, name)
	}
	return key, nil
}

func readMessage(fset *token.FileSet, dc decl) (message, error) {
	m := message{name: dc.name}
	_, m.customMarshal = dc.directives["custom-marshal"]
	for _, f := range dc.st.Fields.List {
		if len(f.Names) != 1 || !f.Names[0].IsExported() {
			return m, fmt.Errorf("%s: %s: every field is exported and named alone", fset.Position(f.Pos()), dc.name)
		}
		key, err := jsonKey(fset, dc.name, f)
		if err != nil {
			return m, err
		}
		fl := field{name: f.Names[0].Name, typ: exprString(fset, f.Type), json: key}
		if want := "is" + dc.name + "_" + fl.name; fl.typ == want {
			fl.oneof = want
		}
		if (fl.oneof != "") != (key == "-") {
			return m, fmt.Errorf("%s: %s.%s: only a oneof of type is%s_%s has the json key -", fset.Position(f.Pos()), dc.name, fl.name, dc.name, fl.name)
		}
		if fl.oneof != "" && slices.ContainsFunc(m.fields, func(o field) bool { return o.oneof != "" }) {
			return m, fmt.Errorf("%s: %s has more than one oneof", fset.Position(f.Pos()), dc.name)
		}
		m.fields = append(m.fields, fl)
	}
	if m.customMarshal && !slices.ContainsFunc(m.fields, func(f field) bool { return f.oneof != "" }) {
		return m, fmt.Errorf("%s: //pgast:custom-marshal on %s, which has no oneof", dc.pos, dc.name)
	}
	return m, nil
}

func readVariant(fset *token.FileSet, dc decl) (variant, error) {
	if len(dc.directives) != 1 || len(dc.st.Fields.List) != 1 || len(dc.st.Fields.List[0].Names) != 1 {
		return variant{}, fmt.Errorf("%s: variant %s has one field and no other directive", dc.pos, dc.name)
	}
	f := dc.st.Fields.List[0]
	key, err := jsonKey(fset, dc.name, f)
	if err != nil {
		return variant{}, err
	}
	return variant{wrapper: dc.name, field: f.Names[0].Name, typ: exprString(fset, f.Type), json: key}, nil
}

func exprString(fset *token.FileSet, e ast.Expr) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, e); err != nil {
		panic(err) // printing a parsed expression into memory cannot fail
	}
	return b.String()
}

// kind tells how a field takes part in walking.
type kind int

const (
	scalar   kind = iota
	message1      // *Msg
	messages      // []*Msg
	oneof
)

func fieldKind(f field) kind {
	switch {
	case f.oneof != "":
		return oneof
	case strings.HasPrefix(f.typ, "[]*"):
		return messages
	case strings.HasPrefix(f.typ, "*"):
		return message1
	}
	return scalar
}

func zero(typ string) string {
	switch {
	case typ == "string":
		return `""`
	case typ == "bool":
		return "false"
	case strings.HasPrefix(typ, "*"), strings.HasPrefix(typ, "[]"), strings.HasPrefix(typ, "map["), strings.HasPrefix(typ, "is"):
		return "nil"
	}
	return "0"
}

func writeTypes(b *bytes.Buffer, s *schema) {
	b.WriteString("import \"strconv\"\n\n")
	for _, e := range s.enums {
		fmt.Fprintf(b, "var %s_name = map[%s]string{\n", e.name, e.name)
		for _, v := range e.values {
			fmt.Fprintf(b, "\t%d: %q,\n", v.number, v.json)
		}
		fmt.Fprintf(b, "}\n\nvar %s_value = map[string]%s{\n", e.name, e.name)
		for _, v := range e.values {
			fmt.Fprintf(b, "\t%q: %d,\n", v.json, v.number)
		}
		fmt.Fprintf(b, "}\n\n")
		fmt.Fprintf(b, "// String returns the name of x in libpg_query's JSON, or its number when it has none.\n")
		fmt.Fprintf(b, "func (x %s) String() string {\n\tif s, ok := %s_name[x]; ok {\n\t\treturn s\n\t}\n\treturn strconv.Itoa(int(x))\n}\n\n", e.name, e.name)
		fmt.Fprintf(b, "// MarshalText writes x by name, as libpg_query's JSON does.\n")
		fmt.Fprintf(b, "func (x %s) MarshalText() ([]byte, error) { return []byte(x.String()), nil }\n\n", e.name)
		fmt.Fprintf(b, "// UnmarshalText reads x by name or number.\n")
		fmt.Fprintf(b, "func (x *%s) UnmarshalText(b []byte) error {\n\tif v, ok := %s_value[string(b)]; ok {\n\t\t*x = v\n\t\treturn nil\n\t}\n", e.name, e.name)
		fmt.Fprintf(b, "\tn, err := strconv.ParseInt(string(b), 10, 32)\n\tif err != nil {\n\t\treturn &enumError{%q, string(b)}\n\t}\n\t*x = %s(n)\n\treturn nil\n}\n\n", e.name, e.name)
	}
	for _, m := range s.messages {
		for _, f := range m.fields {
			fmt.Fprintf(b, "func (x *%s) Get%s() %s {\n\tif x != nil {\n\t\treturn x.%s\n\t}\n\treturn %s\n}\n\n", m.name, f.name, f.typ, f.name, zero(f.typ))
			if f.oneof == "" {
				continue
			}
			for _, v := range s.oneofs[f.oneof] {
				fmt.Fprintf(b, "func (x *%s) Get%s() %s {\n\tif x, ok := x.Get%s().(*%s); ok {\n\t\treturn x.%s\n\t}\n\treturn nil\n}\n\n",
					m.name, v.field, v.typ, f.name, v.wrapper, v.field)
			}
		}
	}
	for _, iface := range slices.Sorted(maps.Keys(s.oneofs)) {
		fmt.Fprintf(b, "type %s interface {\n\t%s()\n}\n\n", iface, iface)
		for _, v := range s.oneofs[iface] {
			if v.generated {
				fmt.Fprintf(b, "type %s struct {\n\t%s %s\n}\n\n", v.wrapper, v.field, v.typ)
			}
		}
		for _, v := range s.oneofs[iface] {
			fmt.Fprintf(b, "func (*%s) %s() {}\n", v.wrapper, iface)
		}
		b.WriteString("\n")
	}
}

func writeWalk(b *bytes.Buffer, s *schema) {
	b.WriteString("// nodeInner returns the message n holds, or nil.\n")
	fmt.Fprintf(b, "func nodeInner(n *Node) any {\n\tswitch o := n.GetNode().(type) {\n")
	for _, vr := range s.oneofs[nodeOneof] {
		fmt.Fprintf(b, "\tcase *%s:\n\t\tif o.%s != nil {\n\t\t\treturn o.%s\n\t\t}\n", vr.wrapper, vr.field, vr.field)
	}
	b.WriteString("\t}\n\treturn nil\n}\n\n")
	b.WriteString("// walkChildren calls Walk(v, c) for every message c directly below node.\n")
	b.WriteString("func walkChildren(v Visitor, node any) {\n\tswitch n := node.(type) {\n")
	for _, m := range s.messages {
		if m.name == "Node" {
			continue // Walk visits what a Node holds, never the Node
		}
		var body bytes.Buffer
		for _, f := range m.fields {
			switch fieldKind(f) {
			case message1:
				fmt.Fprintf(&body, "\t\tif n.%s != nil {\n\t\t\tWalk(v, n.%s)\n\t\t}\n", f.name, f.name)
			case messages:
				fmt.Fprintf(&body, "\t\tfor _, c := range n.%s {\n\t\t\tif c != nil {\n\t\t\t\tWalk(v, c)\n\t\t\t}\n\t\t}\n", f.name)
			case oneof:
				fmt.Fprintf(&body, "\t\tswitch o := n.%s.(type) {\n", f.name)
				for _, vr := range s.oneofs[f.oneof] {
					fmt.Fprintf(&body, "\t\tcase *%s:\n\t\t\tif o.%s != nil {\n\t\t\t\tWalk(v, o.%s)\n\t\t\t}\n", vr.wrapper, vr.field, vr.field)
				}
				body.WriteString("\t\t}\n")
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
	for _, m := range s.messages {
		i := slices.IndexFunc(m.fields, func(f field) bool { return f.oneof != "" })
		if i < 0 {
			continue // encoding/json handles it by the struct tags
		}
		of := m.fields[i]
		vs := s.oneofs[of.oneof]
		lower := strings.ToLower(m.name[:1]) + m.name[1:]
		// The JSON of a message with a oneof is its plain fields plus one key
		// for the variant that is set.
		fmt.Fprintf(b, "type %sJSON struct {\n\t*%sPlain\n", lower, lower)
		for _, v := range vs {
			fmt.Fprintf(b, "\t%s %s `json:%q`\n", v.field, v.typ, v.json+",omitempty")
		}
		fmt.Fprintf(b, "}\n\ntype %sPlain %s\n\n", lower, m.name)
		if !m.customMarshal {
			fmt.Fprintf(b, "// MarshalJSON writes x as libpg_query does, with the set variant of %s as one more key.\n", of.name)
			fmt.Fprintf(b, "func (x *%s) MarshalJSON() ([]byte, error) {\n\tj := %sJSON{%sPlain: (*%sPlain)(x)}\n\tswitch o := x.%s.(type) {\n",
				m.name, lower, lower, lower, of.name)
			for _, v := range vs {
				fmt.Fprintf(b, "\tcase *%s:\n\t\tj.%s = o.%s\n", v.wrapper, v.field, v.field)
			}
			b.WriteString("\t}\n\treturn json.Marshal(j)\n}\n\n")
		}
		fmt.Fprintf(b, "// UnmarshalJSON reads x as libpg_query writes it, refusing unknown keys.\n")
		fmt.Fprintf(b, "func (x *%s) UnmarshalJSON(data []byte) error {\n\t*x = %s{}\n\tj := %sJSON{%sPlain: (*%sPlain)(x)}\n\tif err := decodeStrict(data, &j); err != nil {\n\t\treturn err\n\t}\n\tset := 0\n",
			m.name, m.name, lower, lower, lower)
		for _, v := range vs {
			fmt.Fprintf(b, "\tif j.%s != nil {\n\t\tx.%s = &%s{%s: j.%s}\n\t\tset++\n\t}\n", v.field, of.name, v.wrapper, v.field, v.field)
		}
		fmt.Fprintf(b, "\tif set > 1 {\n\t\treturn &oneofError{%q}\n\t}\n\treturn nil\n}\n\n", m.name)
	}
}
