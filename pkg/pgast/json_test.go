package pgast

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// recordedTrees returns the parse trees that libpg_query wrote for the
// parser tests, by a name for messages.
func recordedTrees(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	trees := map[string]json.RawMessage{}
	lines, err := filepath.Glob("../../testdata/parser/ast/*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range lines {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 1<<24)
		for i := 1; sc.Scan(); i++ {
			var r struct{ Tree json.RawMessage }
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				t.Fatalf("%s:%d: %v", path, i, err)
			}
			if r.Tree != nil {
				trees[filepath.Base(path)+":"+strconv.Itoa(i)] = r.Tree
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	tables, err := filepath.Glob("../pgparser/testdata/ast/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range tables {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]struct{ Tree json.RawMessage }
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for name, r := range m {
			if r.Tree != nil {
				trees[filepath.Base(path)+":"+name] = r.Tree
			}
		}
	}
	if len(trees) < 1000 {
		t.Fatalf("found only %d recorded trees", len(trees))
	}
	return trees
}

// TestJSONRoundTrip decodes every recorded tree and encodes it again: the
// result must be the same JSON value, so every key libpg_query writes has a
// field, and the encoder leaves out exactly what libpg_query leaves out.
func TestJSONRoundTrip(t *testing.T) {
	for name, raw := range recordedTrees(t) {
		var res ParseResult
		if err := decodeStrict(raw, &res); err != nil {
			t.Errorf("%s: decode: %v", name, err)
			continue
		}
		out, err := json.Marshal(&res)
		if err != nil {
			t.Errorf("%s: encode: %v", name, err)
			continue
		}
		var want, got any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s: round trip differs\nwant %s\n got %s", name, raw, out)
		}
	}
}

// decodeNode decodes the JSON of one Node, as a field of a node holds it.
func decodeNode(src string) (Node, error) {
	var j jsonNode
	err := json.Unmarshal([]byte(src), &j)
	return j.n, err
}

func TestJSONNodes(t *testing.T) {
	tree := &ResTarget{
		Name:        "x",
		Indirection: []Node{nil, &List{Items: []Node{&A_Const{Val: &Integer{Ival: 1}}}}},
		Val:         &ColumnRef{Fields: []Node{&String{Sval: "t"}, &A_Star{}}, Location: 7},
	}
	want := `{"ResTarget":{"name":"x","indirection":[{},{"List":{"items":[{"A_Const":{"ival":{"ival":1},"location":0}}]}}],` +
		`"val":{"ColumnRef":{"fields":[{"String":{"sval":"t"}},{"A_Star":{}}],"location":7}}}}`
	out, err := json.Marshal(jsonNode{tree})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Errorf("encoded\n%s\nwant\n%s", out, want)
	}
	got, err := decodeNode(want)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Node(tree)) {
		t.Errorf("decoded %#v, want %#v", got, tree)
	}
}

func TestJSONNilNodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		node Node
		want string
	}{
		{"nil Node under omitempty", &RawStmt{}, `{}`},
		{"typed nil Node under omitempty", &RawStmt{Stmt: (*SelectStmt)(nil)}, `{"stmt":{}}`},
		{"nil list elements", &List{Items: []Node{nil, (*String)(nil)}}, `{"items":[{},{}]}`},
		{"empty list under omitempty", &List{Items: []Node{}}, `{}`},
		{"enum written at zero", &JoinExpr{}, `{"jointype":"JOIN_INNER"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal(tc.node)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Errorf("got %s, want %s", out, tc.want)
			}
		})
	}
	out, err := json.Marshal(jsonNode{(*ColumnRef)(nil)})
	if err != nil || string(out) != "{}" {
		t.Errorf("typed nil Node: got %s, %v, want {}", out, err)
	}
	if n, err := decodeNode(`{}`); n != nil || err != nil {
		t.Errorf("{}: got %#v, %v, want a nil Node", n, err)
	}
}

func TestA_ConstJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    *A_Const
		want string
	}{
		{"integer", &A_Const{Val: &Integer{Ival: 5}, Location: 3}, `{"ival":{"ival":5},"location":3}`},
		{"zero integer", &A_Const{Val: &Integer{}}, `{"ival":{},"location":0}`},
		{"numeric", &A_Const{Val: &Float{Fval: "1.5"}}, `{"fval":{"fval":"1.5"},"location":0}`},
		{"true", &A_Const{Val: &Boolean{Boolval: true}}, `{"boolval":{"boolval":true},"location":0}`},
		{"false", &A_Const{Val: &Boolean{}}, `{"boolval":{},"location":0}`},
		{"string", &A_Const{Val: &String{Sval: "x"}}, `{"sval":{"sval":"x"},"location":0}`},
		{"bit string", &A_Const{Val: &BitString{Bsval: "b101"}}, `{"bsval":{"bsval":"b101"},"location":0}`},
		{"null", &A_Const{Isnull: true, Location: 9}, `{"isnull":true,"location":9}`},
		{"no value", &A_Const{Location: 4}, `{"location":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal(tc.c)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Errorf("encoded %s, want %s", out, tc.want)
			}
			var got A_Const
			if err := decodeStrict(out, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(&got, tc.c) {
				t.Errorf("decoded %#v, want %#v", got, *tc.c)
			}
		})
	}
	if out, err := json.Marshal(&A_Const{Val: (*Integer)(nil)}); err != nil || string(out) != `{"location":0}` {
		t.Errorf("a nil pointer as the value: %s, %v", out, err)
	}
	c := &A_Const{Val: &String{Sval: "x"}}
	if c.GetSval().GetSval() != "x" || c.GetIval() != nil || (*A_Const)(nil).GetBoolval() != nil {
		t.Error("by-kind getters of A_Const")
	}
}

func TestEnumText(t *testing.T) {
	if s := SortByDesc.String(); s != "SORTBY_DESC" {
		t.Errorf("String = %s", s)
	}
	if s := SortByDir(99).String(); s != "SortByDir(99)" {
		t.Errorf("String of an unknown number = %s", s)
	}
	if _, err := SortByDir(99).MarshalText(); err == nil {
		t.Error("MarshalText of an unknown number: no error")
	}
	var d SortByDir
	if err := d.UnmarshalText([]byte("SORTBY_DESC")); err != nil || d != SortByDesc {
		t.Errorf("UnmarshalText = %v, %v", d, err)
	}
	for _, src := range []string{"SORTBY_NOPE", "2", "SortByDesc"} {
		if err := d.UnmarshalText([]byte(src)); err == nil {
			t.Errorf("UnmarshalText(%s): no error", src)
		}
	}
}

func TestJSONRefuses(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"unknown key", `{"SelectStmt": {"targetLst": []}}`},
		{"unknown node", `{"NoSuchNode": {}}`},
		{"two keys", `{"String": {"sval": "a"}, "Integer": {}}`},
		{"two values", `{"A_Const": {"ival": {"ival": 1}, "sval": {"sval": "x"}}}`},
		{"unknown key in A_Const", `{"A_Const": {"ival": {"ival": 1}, "val": 1}}`},
		{"unknown enum name", `{"SelectStmt": {"op": "SETOP_NOPE"}}`},
		{"unknown key deep inside", `{"SelectStmt": {"targetList": [{"ResTarget": {"val": {"ColumnRef":
			{"fields": [{"String": {"sval": "a", "svall": "b"}}]}}}}], "op": "SETOP_NONE"}}`},
		{"unknown key in a plain struct", `{"SelectStmt": {"fromClause": [{"RangeVar": {"alias": {"aliasnme": "a"}}}]}}`},
		{"null node", `null`},
		{"null in a node", `{"SelectStmt": null}`},
		{"null in a list", `{"List": {"items": [null]}}`},
		{"key twice", `{"String": {}, "String": {"sval": "x"}}`},
		{"null A_Const with a value", `{"A_Const": {"isnull": true, "ival": {"ival": 1}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeNode(tc.src); err == nil {
				t.Errorf("decoded %s, want an error", tc.src)
			}
		})
	}
}

func TestWalk(t *testing.T) {
	var res ParseResult
	src := `{"stmts": [{"stmt": {"SelectStmt": {"targetList": [{"ResTarget": {"val": {"ColumnRef": {"fields": [{"String": {"sval": "a"}}]}}}}],
		"fromClause": [{"RangeVar": {"relname": "t", "inh": true}}, {}], "op": "SETOP_NONE"}}}]}`
	if err := decodeStrict([]byte(src), &res); err != nil {
		t.Fatal(err)
	}
	visited := func(root Node, keep func(Node) bool) string {
		var seen []string
		Inspect(root, func(n Node) bool {
			if n == nil {
				return false
			}
			seen = append(seen, strings.TrimPrefix(reflect.TypeOf(n).String(), "*pgast."))
			return keep(n)
		})
		return strings.Join(seen, " ")
	}
	notTarget := func(n Node) bool {
		_, isTarget := n.(*ResTarget)
		return !isTarget
	}
	all := func(Node) bool { return true }
	for _, tc := range []struct {
		name, want string
		root       Node
		keep       func(Node) bool
	}{
		{"tree", "ParseResult RawStmt SelectStmt ResTarget RangeVar", &res, notTarget},
		{"A_Const", "A_Const Integer", &A_Const{Val: &Integer{Ival: 1}}, all},
		{"nil", "", nil, all},
		{"typed nil", "", (*SelectStmt)(nil), all},
		{"typed nil inside", "RawStmt", &RawStmt{Stmt: (*SelectStmt)(nil)}, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := visited(tc.root, tc.keep); got != tc.want {
				t.Errorf("visited %q, want %q", got, tc.want)
			}
		})
	}
}
