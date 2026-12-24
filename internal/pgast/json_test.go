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
	tables, err := filepath.Glob("../source/sqldump/testdata/ast/*.json")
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

func TestJSONRefusesUnknownKeys(t *testing.T) {
	for _, src := range []string{
		`{"SelectStmt": {"targetLst": []}}`,
		`{"NoSuchNode": {}}`,
		`{"A_Const": {"ival": {"ival": 1}, "sval": {"sval": "x"}}}`,
		`{"SelectStmt": {"op": "SETOP_NOPE"}}`,
	} {
		var n Node
		if err := json.Unmarshal([]byte(src), &n); err == nil {
			t.Errorf("%s: decoded, want an error", src)
		}
	}
}

func TestWalk(t *testing.T) {
	var res ParseResult
	src := `{"stmts": [{"stmt": {"SelectStmt": {"targetList": [{"ResTarget": {"val": {"ColumnRef": {"fields": [{"String": {"sval": "a"}}]}}}}],
		"fromClause": [{"RangeVar": {"relname": "t", "inh": true}}], "op": "SETOP_NONE"}}}]}`
	if err := json.Unmarshal([]byte(src), &res); err != nil {
		t.Fatal(err)
	}
	var seen []string
	Inspect(&res, func(n any) bool {
		if n != nil {
			seen = append(seen, strings.TrimPrefix(reflect.TypeOf(n).String(), "*pgast."))
		}
		_, isTarget := n.(*ResTarget)
		return !isTarget
	})
	want := "ParseResult RawStmt SelectStmt ResTarget RangeVar"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("visited %s, want %s", got, want)
	}
}
