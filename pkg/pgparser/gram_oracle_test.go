package pgparser

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	pg_query "github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// updateAST re-records the expected parse trees of testdata/ast from
// libpg_query: go test -run TestGram -update-ast with PGORACLE set to the
// pgoracle tool (tools/pgoracle).
var updateAST = flag.Bool("update-ast", false, "record expected parse trees from $PGORACLE into testdata/ast")

// astCase is one SQL input whose parse tree is compared with libpg_query's.
type astCase struct {
	name string
	sql  string
}

// oracleResult is what libpg_query made of one input: a parse tree or the
// message of its error.
type oracleResult struct {
	SQL   string          `json:"sql"`
	Tree  json.RawMessage `json:"tree,omitempty"`
	Error string          `json:"error,omitempty"`
}

// oracleResults returns libpg_query's result for each case, read from
// testdata/ast/<file>.json; with -update-ast it records them first.
func oracleResults(t *testing.T, file string, cases []astCase) map[string]oracleResult {
	t.Helper()
	path := filepath.Join("testdata", "ast", file+".json")
	if *updateAST {
		recordOracle(t, path, cases)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no expected trees (go test -update-ast with PGORACLE set): %v", err)
	}
	var out map[string]oracleResult
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out
}

func recordOracle(t *testing.T, path string, cases []astCase) {
	t.Helper()
	bin := os.Getenv("PGORACLE")
	if bin == "" {
		t.Fatal("-update-ast needs PGORACLE")
	}
	out := map[string]oracleResult{}
	for _, c := range cases {
		cmd := exec.Command(bin, "json")
		cmd.Stdin = strings.NewReader(c.sql)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		r := oracleResult{SQL: c.sql}
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("%s: %v", bin, err)
			}
			r.Error = strings.TrimPrefix(strings.TrimSpace(stderr.String()), "error: ")
		} else {
			r.Tree = json.RawMessage(bytes.TrimSpace(stdout.Bytes()))
		}
		if _, dup := out[c.name]; dup {
			t.Fatalf("case %q twice", c.name)
		}
		out[c.name] = r
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// oracleTree decodes the recorded tree of a result.
func oracleTree(t *testing.T, r oracleResult) *pg_query.ParseResult {
	t.Helper()
	return decodeTree(t, r.Tree)
}

// decodeTree decodes a parse tree in libpg_query's JSON, refusing keys
// that the tree types have no field for.
func decodeTree(t *testing.T, tree json.RawMessage) *pg_query.ParseResult {
	t.Helper()
	var res pg_query.ParseResult
	d := json.NewDecoder(bytes.NewReader(tree))
	d.DisallowUnknownFields()
	if err := d.Decode(&res); err != nil {
		t.Fatalf("recorded tree: %v", err)
	}
	return &res
}

// clearLocations zeroes every Location field, in place.
func clearLocations(n any) {
	pg_query.Inspect(n, func(m any) bool {
		if m != nil {
			if f := reflect.ValueOf(m).Elem().FieldByName("Location"); f.IsValid() {
				f.SetInt(0)
			}
		}
		return true
	})
}

// compactJSON writes a tree in libpg_query's JSON on one line.
func compactJSON(n any) string {
	b, err := json.Marshal(n)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// compareTrees fails the test when got and want differ, showing the first
// differing lines of their JSON.
func compareTrees(t *testing.T, want, got any) {
	t.Helper()
	w, err := json.MarshalIndent(want, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	g, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(w, g) {
		return
	}
	t.Errorf("tree differs from libpg_query's:\n%s", treeDiff(string(w), string(g)))
}

// treeDiff shows the lines of a and b around their first difference.
func treeDiff(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	i := 0
	for i < len(al) && i < len(bl) && strings.TrimSpace(al[i]) == strings.TrimSpace(bl[i]) {
		i++
	}
	from := max(0, i-6)
	part := func(l []string) string { return strings.Join(l[min(from, len(l)):min(i+6, len(l))], "\n") }
	return fmt.Sprintf("want (line %d):\n%s\ngot:\n%s", i+1, part(al), part(bl))
}

// checkError fails the test unless err is a syntax error with message want.
func checkError(t *testing.T, want string, err error) {
	t.Helper()
	var se *SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("error %v, want %q", err, want)
	}
	if se.Msg != want {
		t.Errorf("error %q, want %q", se.Msg, want)
	}
}
