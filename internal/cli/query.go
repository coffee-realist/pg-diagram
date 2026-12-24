package cli

import (
	"context"
	"io"

	"github.com/coffee-realist/pg-diagram/internal/source/catalog"
)

func newQueryCmd(streams IO) *command {
	c := newCommand("query", "Print the SQL that exports a live database's schema as JSON", 0)
	c.long = `Query prints a read-only SQL query over pg_catalog. Run it with psql to
get the schema of a live database as one JSON file, which 'pgdiagram
render' reads like a dump. It needs only the right to read the catalog.`
	c.example = `  pgdiagram query > schema-query.sql
  psql -XAtq -f schema-query.sql "postgres://localhost/mydb" > schema.json
  pgdiagram render schema.json -o er.html`
	c.run = func(context.Context, []string) error {
		_, err := io.WriteString(streams.Out, catalog.Query)
		return err
	}
	return c
}
