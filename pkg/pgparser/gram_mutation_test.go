package pgparser

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// readStmt matches the statements the interpreter reads; the others are
// skipped without a full syntax check by design.
var readStmt = regexp.MustCompile(`(?i)^\s*(create\s+(unique\s+|or\s+replace\s+|temp\s+|temporary\s+|unlogged\s+|foreign\s+|recursive\s+|materialized\s+)*(table|index|view|type)|` +
	`alter\s+(table|view|materialized|foreign)|alter\s+index\s+(if\s+exists\s+)?\S+\s+rename|alter\s+type\s+\S+\s+(add|rename)|` +
	`drop\s+(table|view|materialized|foreign|index|type|schema)|comment\s+on|set\s|reset\s|select|values|with)\b`)

// TestMutationsMatchOracle mutates every statement and expression of the
// oracle tables (a token deleted, doubled, or the text cut after it) and
// requires libpg_query and this parser to accept and reject the same
// mutants, with the same message. It runs only with PGORACLE set to a
// build of tools/pgoracle; MUT_OUT names a file for the differences.
func TestMutationsMatchOracle(t *testing.T) {
	bin := os.Getenv("PGORACLE")
	if bin == "" {
		t.Skip("set PGORACLE to a build of tools/pgoracle")
	}
	var srcs []string
	for _, c := range stmtCases {
		srcs = append(srcs, c.sql)
	}
	for _, r := range readOracle(t, "selects.jsonl") {
		srcs = append(srcs, r.SQL)
	}
	for _, r := range readOracle(t, "exprs.jsonl") {
		srcs = append(srcs, "SELECT "+r.Expr)
	}
	var report strings.Builder
	n, bad := 0, 0
	seen := map[string]bool{}
	for _, src := range srcs {
		toks, err := tokenize(src)
		if err != nil {
			continue
		}
		toks = toks[:len(toks)-1]
		var muts []string
		for i := range toks {
			muts = append(muts, src[:toks[i].pos]+src[toks[i].end:], src[:toks[i].end]+" "+src[toks[i].pos:], src[:toks[i].end])
		}
		for _, m := range muts {
			if seen[m] || !readStmt.MatchString(m) {
				continue
			}
			seen[m] = true
			cmd := exec.Command(bin, "json")
			cmd.Stdin = strings.NewReader(m)
			var so, se bytes.Buffer
			cmd.Stdout, cmd.Stderr = &so, &se
			oerr := cmd.Run()
			_, gerr := parseSQL(m)
			n++
			omsg := strings.TrimPrefix(strings.TrimSpace(se.String()), "error: ")
			gmsg := ""
			if gerr != nil {
				gmsg = gerr.Error()
			}
			if (oerr == nil && gerr == nil) || (oerr != nil && omsg == gmsg) {
				continue
			}
			bad++
			report.WriteString(strings.ReplaceAll(m, "\n", "~") + "\t" + omsg + "\t" + gmsg + "\n")
		}
	}
	t.Logf("%d mutations, %d differ", n, bad)
	if out := os.Getenv("MUT_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(report.String()), 0o600); err != nil {
			t.Error(err)
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d mutants differ from libpg_query", bad, n)
	}
}
