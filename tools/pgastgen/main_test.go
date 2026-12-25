package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGeneratedFilesUpToDate fails when a generated file of pkg/pgast is
// not what the generator writes from the schema now.
func TestGeneratedFilesUpToDate(t *testing.T) {
	dir := filepath.Join("..", "..", "pkg", "pgast")
	files, err := generate(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("pkg/pgast/%s is stale: run go generate ./pkg/pgast", name)
		}
	}
}

func loadSource(src string) (*schema, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "schema_test.go", "package pgast\n"+src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return load(fset, []*ast.File{f})
}

func TestLoad(t *testing.T) {
	s, err := loadSource(`
type A_Star struct{}

type Kind int32

const (
	KindOne Kind = iota // KIND_ONE
	KindTwo             // KIND_TWO
)

type Expr struct {
	Kind Kind   ` + "`json:\"kind\"`" + `
	Arg  Node   ` + "`json:\"arg,omitempty\"`" + `
	Args []Node ` + "`json:\"args,omitempty\"`" + `
	Star *A_Star ` + "`json:\"star,omitempty\"`" + `
}

//pgast:custom-json
type Const struct {
	Val Value ` + "`json:\"-\"`" + `
}
`)
	if err != nil {
		t.Fatal(err)
	}
	files, err := render(s)
	if err != nil {
		t.Fatal(err)
	}
	for file, wants := range map[string][]string{
		"ast_gen.go": {
			"func (*A_Star) node()",
			"func (*Expr) node()",
			"func (x *Expr) GetArg() Node {\n\tif x != nil {\n\t\treturn x.Arg\n\t}\n\treturn nil\n}",
			"func (x *Const) GetVal() Value {",
			"KindOne: \"KIND_ONE\",",
			"case \"KIND_TWO\":\n\t\t*x = KindTwo",
			"return \"Kind(\" + strconv.Itoa(int(x)) + \")\"",
		},
		"json_gen.go": {
			"Arg  jsonNode   `json:\"arg,omitzero\"`",
			"Args []jsonNode `json:\"args,omitempty\"`",
			"func (x *Expr) MarshalJSON() ([]byte, error) {",
			"func (x *Expr) UnmarshalJSON(data []byte) error {",
			"case \"Const\":\n\t\treturn new(Const)",
		},
		"walk_gen.go": {
			"case *Expr:\n\t\tif n.Arg != nil {",
			"for _, c := range n.Args {\n\t\t\tWalk(v, c)\n\t\t}",
			"case *Const:\n\t\tif n.Val != nil {",
		},
	} {
		for _, want := range wants {
			if !strings.Contains(string(files[file]), want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
	// Const has its JSON written by hand, A_Star by encoding/json.
	for _, unwanted := range []string{"func (x *Const) MarshalJSON", "func (x *A_Star) MarshalJSON", "UnmarshalJSON(data []byte) error {\n\tvar j constJSON"} {
		if strings.Contains(string(files["json_gen.go"]), unwanted) {
			t.Errorf("generated code has %q", unwanted)
		}
	}
}

func TestLoadRefusesBadSchema(t *testing.T) {
	tag := func(s string) string { return "`json:\"" + s + "\"`" }
	const kind = "type K int32\nconst (\n\tKA K = iota // K_A\n\tKB // K_B\n)\n"
	for _, tc := range []struct{ name, src, err string }{
		{"unknown directive", "//pgast:node\ntype A struct{}", "unknown directive"},
		{"directive with an argument", "//pgast:custom-json A\ntype A struct{}", "takes no argument"},
		{"directive twice", "//pgast:custom-json\n//pgast:custom-json\ntype A struct{}", "given twice"},
		{"directive apart from its type", "//pgast:custom-json\n\ntype A struct{}", "a directive belongs"},
		{"directive on a group", "//pgast:custom-json\ntype (\n\tA struct{}\n\tB struct{}\n)", "a directive belongs"},
		{"directive with a space", "// pgast:custom-json\ntype A struct{}", "a directive belongs"},
		{"directive on a field", "type A struct{\n\t//pgast:custom-json\n\tB int32 " + tag("b") + "\n}", "a directive belongs"},
		{"no json tag", "type A struct{ B int32 }", "no json tag"},
		{"unknown json option", "type A struct{ B int32 " + tag("b,string") + " }", "only omitempty"},
		{"json key twice", "type A struct{\n\tB int32 " + tag("b") + "\n\tC int32 " + tag("b") + "\n}", "taken by another field"},
		{"dash on plain field", "type A struct{ B int32 " + tag("-") + " }", "custom-json"},
		{"Value without custom-json", "type A struct{ B Value " + tag("-") + " }", "needs //pgast:custom-json"},
		{"pointer to Node", "type A struct{ B *Node " + tag("b") + " }", "not through a pointer"},
		{"list of pointers to Node", "type A struct{ B []*Node " + tag("b") + " }", "not through a pointer"},
		{"node by value", "type A struct{}\ntype B struct{ C A " + tag("c") + " }", "through a pointer"},
		{"Node in the schema", "type Node struct{}", "declared by hand"},
		{"slice of structs", "type A struct{}\ntype B struct{ C []A " + tag("c") + " }", "not one a field may have"},
		{"map field", "type A struct{ B map[string]Node " + tag("b") + " }", "not one a field may have"},
		{"any field", "type A struct{ B any " + tag("b") + " }", "not one a field may have"},
		{"Node without omitempty", "type A struct{ B Node " + tag("b") + " }", "has omitempty"},
		{"list without omitempty", "type A struct{ B []Node " + tag("b") + " }", "has omitempty"},
		{"empty constant group", "const ()\ntype A struct{}", "empty constant group"},
		{"function", "func f() {}", "only types and constants"},
		{"variable", "var x int32", "only types and constants"},
		{"omitempty on enum", kind + "type A struct{ B K " + tag("b,omitempty") + " }", "no omitempty"},
		{"enum without values", "type K int32\ntype A struct{}", "has no values"},
		{"enum with a number", "type K int32\nconst KA K = 0 // K_A\ntype A struct{}", "value iota"},
		{"enum without type", "type K int32\nconst (\n\tKA = iota // K_A\n)\ntype A struct{}", "needs an enum type"},
		{"enum value after the first", "type K int32\nconst (\n\tKA K = iota // K_A\n\tKB K = 1 // K_B\n)\ntype A struct{}", "bare name"},
		{"enum value by expression", "type K int32\nconst (\n\tKA K = iota + 1 // K_A\n)\ntype A struct{}", "value iota"},
		{"enum without JSON comment", "type K int32\nconst (\n\tKA K = iota // K_A\n\tKB\n)\ntype A struct{}", "line comment"},
		{"enum comment not a name", "type K int32\nconst (\n\tKA K = iota // the A\n)\ntype A struct{}", "not a PostgreSQL name"},
		{"enum name twice", "type K int32\nconst (\n\tKA K = iota // K_A\n\tKB // K_A\n)\ntype A struct{}", "twice"},
		{"enum in two groups", kind + "const (\n\tKC K = iota // K_C\n)\ntype A struct{}", "another constant group"},
		{"constant of no enum", "const X int32 = iota // X", "not an enum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadSource(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("got error %v, want one with %q", err, tc.err)
			}
		})
	}
}
