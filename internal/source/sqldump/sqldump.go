// Package sqldump reads a PostgreSQL schema from SQL: the output of
// pg_dump --schema-only or hand-written DDL. Statements are parsed by a parser
// written in Go after PostgreSQL's grammar (gram.y) into the parse trees of
// libpg_query (package pgast); only the statements that shape the diagram are
// interpreted, everything else is ignored.
package sqldump

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/coffee-realist/pg-diagram/pkg/pgast"
	"github.com/coffee-realist/pg-diagram/pkg/pgparser"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// Parser names the SQL parser of this build, for `pgdiagram version`.
const Parser = "pure Go (after PostgreSQL 17 gram.y)"

// Options tune Parse.
type Options struct {
	// Warn receives one message per statement that was skipped because it
	// does not parse. Nil discards the messages.
	Warn func(msg string)
}

// maxStatementBytes bounds a single statement handed to the parser. The
// parse tree costs a few kilobytes per token, so a 15 MiB statement of tiny
// tokens took gigabytes; real DDL statements stay far below 1 MiB (a table of
// 1600 columns is about 100 KiB), and the long ones are mostly function
// bodies, which do not shape the diagram.
const maxStatementBytes = 1 << 20

// maxStatementTokens bounds the tokens of a statement for the same reason:
// 1 MiB of "1," is half a million tokens and some 300 MB of parse tree. The
// largest real statements (wide tables, long view queries) have a few
// thousand tokens to a few tens of thousands.
const maxStatementTokens = 100_000

// maxColumns is PostgreSQL's limit of columns per table; more columns in one
// definition are ignored, which also keeps column lookups cheap.
const maxColumns = 1600

// maxTotalColumns bounds the columns of the whole schema, a hundred times
// more than large real schemas have.
const maxTotalColumns = 2_000_000

// ErrNoStatements is returned when the input has no statement that parses.
var ErrNoStatements = errors.New("sqldump: no statement could be parsed")

// Parse reads the schema from SQL text. A statement that does not parse is
// skipped with a warning; Parse fails only when nothing parses or ctx ends.
func Parse(ctx context.Context, src []byte, opts Options) (*schema.Schema, error) {
	s := NewSession(opts)
	parsed, err := s.Apply(ctx, src)
	if err != nil {
		return nil, err
	}
	if parsed == 0 {
		return nil, ErrNoStatements
	}
	return s.Schema(), nil
}

type statement struct {
	text string
	line int // 1-based line of the first non-blank character
}

// split cuts the text into statements with the PostgreSQL scanner, so that
// semicolons inside strings, dollar quotes and comments are respected. When
// the scanner fails (an unterminated literal, say), it falls back to cutting
// at lines that end with a semicolon.
func split(text string) ([]statement, error) {
	parts, err := pgparser.Split(text)
	if err != nil {
		parts = splitLines(text)
	}
	out := make([]statement, 0, len(parts))
	offset, line := 0, 1
	for _, part := range parts {
		at := strings.Index(text[offset:], part)
		if at < 0 {
			return nil, fmt.Errorf("sqldump: cannot locate statement after line %d", line)
		}
		line += strings.Count(text[offset:offset+at], "\n")
		offset += at
		lead := len(part) - len(strings.TrimLeft(part, " \t\r\n"))
		trimmed := strings.TrimSpace(part)
		if trimmed != "" && !onlyComments(trimmed) {
			out = append(out, statement{
				text: trimmed,
				line: line + strings.Count(part[:lead], "\n"),
			})
		}
		line += strings.Count(part, "\n")
		offset += len(part)
	}
	return out, nil
}

// splitLines is the fallback splitter: a statement ends at a line whose last
// non-blank character is a semicolon.
func splitLines(text string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '\n')
		end := len(text)
		if j >= 0 {
			end = i + j + 1
		}
		if strings.HasSuffix(strings.TrimRight(text[i:end], " \t\r\n"), ";") {
			parts = append(parts, text[start:end])
			start = end
		}
		i = end
	}
	if start < len(text) {
		parts = append(parts, text[start:])
	}
	return parts
}

// onlyComments reports whether trimmed text holds nothing but "--" comments.
func onlyComments(s string) bool {
	for ln := range strings.Lines(s) {
		ln = strings.TrimSpace(ln)
		if ln != "" && !strings.HasPrefix(ln, "--") {
			return false
		}
	}
	return true
}

// errorLine returns the input line of a parse error: the statement's first
// line plus the lines before the error cursor.
func errorLine(st statement, err error) int {
	var se *pgparser.SyntaxError
	if !errors.As(err, &se) || se.Pos < 0 {
		return st.line
	}
	pos := min(se.Pos, len(st.text))
	return st.line + strings.Count(st.text[:pos], "\n")
}

func errorText(err error) string {
	var se *pgparser.SyntaxError
	if errors.As(err, &se) {
		return se.Msg
	}
	return err.Error()
}

// parser holds the state built up while statements are applied in order.
type parser struct {
	warn       func(string)
	line       int
	searchPath []string
	rels       map[schema.Name]*schema.Relation
	enums      map[string][]string
	// indexes holds the index names seen per schema, where PostgreSQL
	// keeps them unique together with relation names.
	indexes map[schema.Name]bool
	// pkNames holds the name of each primary key, which the model does not
	// keep, for DROP and RENAME CONSTRAINT and ALTER INDEX RENAME.
	pkNames map[*schema.Relation]string
	// otherCons holds the names of the CHECK and EXCLUDE constraints of each
	// relation, which the model does not keep either, so that dropping one
	// is not reported as dropping a missing constraint.
	otherCons map[*schema.Relation]map[string]bool
	// totalColumns counts the columns of all relations; see roomForColumn.
	totalColumns int
	overBudget   bool
	tooWide      map[*schema.Relation]bool
	// pendingRefs are foreign keys written as "REFERENCES t" without
	// columns; they point at t's primary key, which snapshot resolves.
	pendingRefs []pendingRef
	// renames are the renames applied since Session.TakeRenames.
	renames []Rename
}

type pendingRef struct {
	rel *schema.Relation
	fk  int
	// warned is set once the key was reported unresolved, so that each
	// snapshot does not report it again.
	warned bool
}

// defaultSearchPath is the search path a session starts with.
func defaultSearchPath() []string { return []string{"public"} }

func newParser(warn func(string)) *parser {
	return &parser{
		warn:       warn,
		searchPath: defaultSearchPath(),
		rels:       map[schema.Name]*schema.Relation{},
		enums:      map[string][]string{},
		indexes:    map[schema.Name]bool{},
		pkNames:    map[*schema.Relation]string{},
		otherCons:  map[*schema.Relation]map[string]bool{},
		tooWide:    map[*schema.Relation]bool{},
	}
}

func (p *parser) warnf(format string, args ...any) {
	if p.warn != nil {
		p.warn(fmt.Sprintf(format, args...))
	}
}

// snapshot returns a deep copy of the state as a schema, relations sorted
// by name, with deferred references resolved in the copy: the state keeps
// them pending, so that a later primary key still resolves them.
func (p *parser) snapshot() *schema.Schema {
	rels := make(map[schema.Name]*schema.Relation, len(p.rels))
	clones := make(map[*schema.Relation]*schema.Relation, len(p.rels))
	for n, r := range p.rels {
		c := r.Clone()
		rels[n], clones[r] = c, c
	}
	for i := range p.pendingRefs {
		pr := &p.pendingRefs[i]
		owner := clones[pr.rel]
		if owner == nil || pr.fk >= len(owner.ForeignKeys) {
			continue
		}
		fk := &owner.ForeignKeys[pr.fk]
		if len(fk.RefColumns) > 0 {
			continue
		}
		if ref := rels[fk.RefTable]; ref != nil && len(ref.PrimaryKey) == len(fk.Columns) {
			fk.RefColumns = slices.Clone(ref.PrimaryKey)
			continue
		}
		fk.RefColumns = []string{} // unknown key; see schema.ForeignKey
		if !pr.warned {
			pr.warned = true
			p.warnf("foreign key %s of %s: referenced table %s has no matching primary key",
				fk.Name, owner.Name, fk.RefTable)
		}
	}
	for _, r := range rels {
		inheritIdentity(rels, r, 0)
	}
	s := &schema.Schema{Relations: make([]*schema.Relation, 0, len(rels))}
	for _, r := range rels {
		if r.Columns == nil {
			r.Columns = []schema.Column{}
		}
		s.Relations = append(s.Relations, r)
	}
	slices.SortFunc(s.Relations, func(a, b *schema.Relation) int {
		return compareNames(a.Name, b.Name)
	})
	if len(p.enums) > 0 {
		s.Enums = make(map[string][]string, len(p.enums))
		for k, v := range p.enums {
			s.Enums[k] = slices.Clone(v)
		}
	}
	return s
}

// inheritIdentity marks the columns of a partition that are identity
// columns of its parent: pg_dump creates partitions as plain tables and
// attaches them later, but PostgreSQL 17 shares the identity with them.
func inheritIdentity(rels map[schema.Name]*schema.Relation, r *schema.Relation, depth int) {
	if r.PartitionOf == nil || depth > 100 {
		return
	}
	parent := rels[*r.PartitionOf]
	if parent == nil {
		return
	}
	inheritIdentity(rels, parent, depth+1)
	for i := range r.Columns {
		if j := parent.Column(r.Columns[i].Name); j >= 0 && parent.Columns[j].Generated == "identity" {
			r.Columns[i].Generated = "identity"
			r.Columns[i].Default = ""
		}
	}
}

func compareNames(a, b schema.Name) int {
	if c := strings.Compare(a.Schema, b.Schema); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

// creationSchema is where an unqualified new object goes: the first schema
// of the search path, else public.
func (p *parser) creationSchema() string {
	for _, s := range p.searchPath {
		if s != "$user" && s != "pg_catalog" && s != "pg_temp" {
			return s
		}
	}
	return "public"
}

// newName qualifies the name of an object being created. Temporary tables
// and views go to pg_temp, the alias of the session's temporary schema, so
// they stay apart from permanent relations of the same name.
func (p *parser) newName(rv *pgast.RangeVar) schema.Name {
	if rv.GetRelpersistence() == "t" {
		return schema.Name{Schema: tempSchema, Name: rv.GetRelname()}
	}
	if rv.GetSchemaname() != "" {
		return schema.Name{Schema: rv.GetSchemaname(), Name: rv.GetRelname()}
	}
	return schema.Name{Schema: p.creationSchema(), Name: rv.GetRelname()}
}

// refName qualifies a reference to an existing relation: the first schema of
// the search path that has it, else the creation schema.
func (p *parser) refName(rv *pgast.RangeVar) schema.Name {
	return p.lookup(rv.GetSchemaname(), rv.GetRelname())
}

// tempSchema is where temporary relations are kept.
const tempSchema = "pg_temp"

func (p *parser) lookup(schemaName, name string) schema.Name {
	if schemaName != "" {
		return schema.Name{Schema: schemaName, Name: name}
	}
	// PostgreSQL searches the temporary schema first unless the path
	// names it elsewhere.
	if !slices.Contains(p.searchPath, tempSchema) {
		if n := (schema.Name{Schema: tempSchema, Name: name}); p.rels[n] != nil {
			return n
		}
	}
	for _, s := range p.searchPath {
		n := schema.Name{Schema: s, Name: name}
		if _, ok := p.rels[n]; ok {
			return n
		}
	}
	return schema.Name{Schema: p.creationSchema(), Name: name}
}
