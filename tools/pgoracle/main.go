// Command pgoracle prints what libpg_query (through cgo) makes of SQL read
// from stdin; the pure-Go parser of pgdiagram is tested against it:
//
//	pgoracle json      the parse tree as JSON (pg_query.ParseToJSON)
//	pgoracle deparse   the statement parsed and deparsed back
//	pgoracle expr      for each input line E, the deparse of "SELECT E" without "SELECT "
//	pgoracle split     the statements of pg_query_split_with_scanner, one JSON string per line
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

func main() {
	in, _ := io.ReadAll(os.Stdin)
	src := string(in)
	switch os.Args[1] {
	case "json":
		out, err := pg_query.ParseToJSON(src)
		check(err)
		fmt.Println(out)
	case "deparse":
		tree, err := pg_query.Parse(src)
		check(err)
		out, err := pg_query.Deparse(tree)
		check(err)
		fmt.Println(out)
	case "expr":
		sc := bufio.NewScanner(strings.NewReader(src))
		for sc.Scan() {
			line := sc.Text()
			if strings.TrimSpace(line) == "" {
				continue
			}
			tree, err := pg_query.Parse("SELECT " + line)
			if err != nil {
				fmt.Printf("%s\t!ERROR %v\n", line, err)
				continue
			}
			out, err := pg_query.Deparse(tree)
			if err != nil {
				fmt.Printf("%s\t!DEPARSE-ERROR %v\n", line, err)
				continue
			}
			fmt.Printf("%s\t%s\n", line, strings.TrimPrefix(out, "SELECT "))
		}
	case "split":
		parts, err := pg_query.SplitWithScanner(src, false)
		check(err)
		for _, p := range parts {
			b, _ := json.Marshal(p)
			fmt.Println(string(b))
		}
	default:
		check(fmt.Errorf("unknown mode %q", os.Args[1]))
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
