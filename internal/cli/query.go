package cli

import (
	"io"

	"github.com/spf13/cobra"

	"pgdiagram/internal/source/catalog"
)

func newQueryCmd(streams IO) *cobra.Command {
	return &cobra.Command{
		Use:   "query",
		Short: "Print the SQL that exports a live database's schema as JSON",
		Long: `Query prints a read-only SQL query over pg_catalog. Run it with psql to
get the schema of a live database as one JSON file, which 'pgdiagram
render' reads like a dump. It needs only the right to read the catalog.`,
		Example: `  pgdiagram query > schema-query.sql
  psql -XAtq -f schema-query.sql "postgres://localhost/mydb" > schema.json
  pgdiagram render schema.json -o er.html`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			_, err := io.WriteString(streams.Out, catalog.Query)
			return err
		},
	}
}
