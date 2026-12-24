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

const nodeSchema = "type Node struct {\n\tNode isNode_Node `json:\"-\"`\n}\n"

func TestLoad(t *testing.T) {
	s, err := loadSource(nodeSchema + `
//pgast:node
type A_Star struct{}

//pgast:node String_
type String struct {
	Sval string ` + "`json:\"sval\"`" + `
}

type Kind int32

const (
	Kind_KIND_UNDEFINED Kind = 0
	Kind_ONE            Kind = 1
)
`)
	if err != nil {
		t.Fatal(err)
	}
	files, err := render(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"type Node_AStar struct {\n\tAStar *A_Star\n}",
		"type Node_String_ struct {\n\tString_ *String\n}",
		"func (x *Node) GetString_() *String {",
		"\"KIND_UNDEFINED\": 0,",
	} {
		if !strings.Contains(string(files["ast_gen.go"]), want) {
			t.Errorf("ast_gen.go lacks %q", want)
		}
	}
	if want := "String_ *String `json:\"String,omitempty\"`"; !strings.Contains(string(files["json_gen.go"]), want) {
		t.Errorf("json_gen.go lacks %q", want)
	}
}

func TestLoadRefusesBadSchema(t *testing.T) {
	tag := func(s string) string { return "`json:\"" + s + "\"`" }
	for _, tc := range []struct{ name, src, err string }{
		{"unknown directive", "//pgast:nodes\ntype A struct{}", "unknown directive"},
		{"no json tag", "type A struct{ B int32 }", "no json tag"},
		{"oneof without variants", nodeSchema, "has no variants"},
		{"variant of no oneof", "//pgast:variant A.B\ntype W struct{ X *A " + tag("x") + " }\ntype A struct{}", "no oneof A.B"},
		{"enum without zero", "type K int32\nconst K_ONE K = 1", "no zero value"},
		{"constant of no enum", "const X int32 = 1", "not an enum"},
		{"custom marshal without oneof", "//pgast:custom-marshal\ntype A struct{}", "has no oneof"},
		{"dash on plain field", "type A struct{ B int32 " + tag("-") + " }", "only a oneof"},
		{"function", "func f() {}", "only types and constants"},
		{"directive apart from its type", "//pgast:node\n\ntype A struct{}", "a directive belongs"},
		{"directive on a group", "//pgast:node\ntype (\n\tA struct{}\n\tB struct{}\n)", "a directive belongs"},
		{"directive with a space", "// pgast:node\ntype A struct{}", "a directive belongs"},
		{"directive twice", "//pgast:node\n//pgast:node\ntype A struct{}", "given twice"},
		{"variant without argument", "//pgast:variant\ntype A struct{}", "wrong argument"},
		{"variant key clash", "type Node struct {\n\tNode isNode_Node " + tag("-") + "\n\tX int32 " + tag("B") + "\n}\n//pgast:node\ntype B struct{}", "JSON key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadSource(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("got error %v, want one with %q", err, tc.err)
			}
		})
	}
}
