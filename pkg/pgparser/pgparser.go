// Package pgparser parses PostgreSQL SQL in pure Go into the parse trees of
// libpg_query (package pgast) and prints expressions back as libpg_query's
// deparser does.
//
// The grammar is a recursive-descent rendering of PostgreSQL 17's gram.y
// for the statements that describe a schema:
//
//   - CREATE TABLE (with partitions, LIKE, typed and foreign tables),
//     CREATE TABLE AS, CREATE [MATERIALIZED] VIEW, CREATE INDEX,
//     CREATE TYPE (enum and composite);
//   - ALTER TABLE, COMMENT ON, SET and RESET;
//   - SELECT, VALUES and TABLE, with every expression of the grammar,
//     SQL/JSON and XML included.
//
// Other statements are recognised by their first words and skipped: Parse
// returns no RawStmt for them and does not check their syntax.
//
// Where it parses, the trees match libpg_query's node for node, locations
// included, and a SyntaxError carries the message and position PostgreSQL
// reports. The tests compare both with libpg_query itself.
package pgparser

import (
	"fmt"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
)

// PostgresVersion is PG_VERSION_NUM of the grammar the parser follows, as
// libpg_query 17-6.2 reports it in ParseResult.Version.
const PostgresVersion = parserVersion

// MaxInputBytes is the longest text Parse accepts: PostgreSQL's limit for a
// query string, which also keeps every location within an int32.
const MaxInputBytes = 1<<30 - 1

// Parse parses SQL text of one or more statements into a parse tree, as
// libpg_query's pg_query_parse does. Statements outside the grammar above
// are skipped. A syntax error is returned as a *SyntaxError.
func Parse(sql string) (*pgast.ParseResult, error) {
	if len(sql) > MaxInputBytes {
		return nil, fmt.Errorf("pgparser: input of %d bytes is longer than %d", len(sql), MaxInputBytes)
	}
	return parseSQL(sql)
}

// Split cuts SQL text into statements as libpg_query's
// pg_query_split_with_scanner does: at semicolons outside literals,
// comments and parentheses. The parts keep their surrounding blanks and
// exclude the semicolons; parts without a keyword, empty ones among them,
// are dropped. An unterminated literal or comment is returned as a
// *SyntaxError.
func Split(sql string) ([]string, error) {
	return splitStatements(sql)
}

// Deparse prints an expression as libpg_query's deparser prints it in a
// select list ("SELECT <expr>"). It fails for nodes the deparser does not
// print.
func Deparse(expr pgast.Node) (string, error) {
	return printExpr(expr)
}

// DeparseSelect prints a SELECT statement as libpg_query's deparser does.
func DeparseSelect(sel *pgast.SelectStmt) (string, error) {
	return printSelect(sel)
}

// QuoteIdent quotes an identifier as PostgreSQL's quote_identifier does:
// only when it is not all lower-case letters, digits and underscores, or is
// a keyword other than an unreserved one.
func QuoteIdent(s string) string {
	return quoteIdent(s)
}
