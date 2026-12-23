package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"pgdiagram/internal/schema"
)

func newInspectCmd(streams IO) *cobra.Command {
	var asJSON, quiet bool
	cmd := &cobra.Command{
		Use:   "inspect <schema-file | ->",
		Short: "Print what was parsed from a schema file",
		Long: `Inspect parses a schema file and prints its relations with the number of
columns, foreign keys and indexes. With --json it prints the parsed model,
which 'pgdiagram render' also accepts as input.`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			warn := func(msg string) {
				if !quiet {
					fmt.Fprintf(streams.Err, "warning: %s\n", msg)
				}
			}
			s, err := loadSchema(cmd.Context(), streams, args[0], warn)
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(streams.Out)
				enc.SetIndent("", "  ")
				return enc.Encode(s)
			}
			return printSummary(streams.Out, s)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the parsed schema as JSON")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "do not print warnings")
	return cmd
}

func printSummary(w io.Writer, s *schema.Schema) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RELATION\tKIND\tCOLUMNS\tFKS\tINDEXES\tREFERENCED BY")
	refs := make(map[schema.Name]int)
	for _, r := range s.Relations {
		for _, fk := range r.ForeignKeys {
			refs[fk.RefTable]++
		}
	}
	var fks, indexes, views int
	for _, r := range s.Relations {
		fks += len(r.ForeignKeys)
		indexes += len(r.Indexes)
		if r.Kind.IsView() {
			views++
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%d\n",
			r.Name, r.Kind, len(r.Columns), len(r.ForeignKeys), len(r.Indexes), refs[r.Name])
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\n%d relations (%d views), %d foreign keys, %d indexes, %d enums\n",
		len(s.Relations), views, fks, indexes, len(s.Enums))
	return err
}
