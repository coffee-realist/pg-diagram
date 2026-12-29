package sqldump

import (
	"context"
	"fmt"

	"github.com/coffee-realist/pg-diagram/pkg/pgparser"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// Session applies SQL texts one after another to one schema, as migrations
// are applied to a database.
type Session struct {
	p *parser
}

// NewSession returns a session with an empty schema.
func NewSession(opts Options) *Session {
	return &Session{p: newParser(opts.Warn)}
}

// Rename is one rename of a relation or a column.
type Rename struct {
	Relation    schema.Name // the relation, under its name after the statement
	OldRelation schema.Name // the old name of a renamed or moved relation; zero for a column rename
	// Column and OldColumn name a renamed column; empty for a relation rename.
	Column, OldColumn string
}

// Apply applies the statements of one text and returns how many statements
// parsed. Each Apply starts a new database session: search_path is reset to
// the default first. Warnings name lines of this text. A statement that
// does not parse is skipped with a warning; Apply fails only when the text
// cannot be split into statements or ctx ends.
func (s *Session) Apply(ctx context.Context, src []byte) (int, error) {
	p := s.p
	p.searchPath = defaultSearchPath()
	stmts, err := split(preprocess(src))
	if err != nil {
		return 0, err
	}
	parsed := 0
	for _, st := range stmts {
		if err := ctx.Err(); err != nil {
			return parsed, fmt.Errorf("sqldump: %w", err)
		}
		if len(st.text) > maxStatementBytes {
			p.warnf("line %d: statement of %d bytes skipped: too long", st.line, len(st.text))
			continue
		}
		if countTokens([]byte(st.text), maxStatementTokens) > maxStatementTokens {
			p.warnf("line %d: statement of more than %d tokens skipped: too long", st.line, maxStatementTokens)
			continue
		}
		tree, err := pgparser.Parse(st.text)
		if err != nil {
			p.warnf("line %d: statement skipped: %s", errorLine(st, err), errorText(err))
			continue
		}
		parsed++
		for _, raw := range tree.GetStmts() {
			p.line = st.line
			p.statement(raw.GetStmt())
		}
	}
	return parsed, nil
}

// Schema returns the schema as it stands: a deep copy that later Apply
// calls do not change; deferred "REFERENCES t" keys are resolved in the
// copy as Parse resolves them, without consuming them, so that a primary
// key added later still resolves them. A key that does not resolve is
// reported once per session.
func (s *Session) Schema() *schema.Schema {
	return s.p.snapshot()
}

// TakeRenames returns the renames applied since the last call, in order,
// and forgets them.
func (s *Session) TakeRenames() []Rename {
	out := s.p.renames
	s.p.renames = nil
	return out
}
