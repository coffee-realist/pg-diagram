// Package cli is the command-line interface of pgdiagram: the cobra command
// tree, flag parsing and the wiring of source, diagram and renderers.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// Exit codes returned by Run.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// IO holds the standard streams, so commands can be tested without the
// process's own.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// usageError marks errors caused by wrong arguments or flags.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

// usageArgs marks the errors of a positional-argument validator as usage
// errors.
func usageArgs(v cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := v(cmd, args); err != nil {
			return usageError{err}
		}
		return nil
	}
}

// Run executes the command line args (without the program name) and returns
// the process exit code. Errors are printed to streams.Err.
func Run(ctx context.Context, args []string, streams IO) int {
	root := newRootCmd(streams)
	root.SetArgs(args)
	root.SetIn(streams.In)
	root.SetOut(streams.Out)
	root.SetErr(streams.Err)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })

	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	fmt.Fprintf(streams.Err, "pgdiagram: %v\n", err)
	// cobra reports an unknown subcommand with a plain error, so it is
	// recognised by its text.
	if errors.As(err, new(usageError)) || strings.HasPrefix(err.Error(), "unknown command ") {
		fmt.Fprintln(streams.Err, "Run 'pgdiagram --help' for usage.")
		return ExitUsage
	}
	return ExitError
}

func newRootCmd(streams IO) *cobra.Command {
	root := &cobra.Command{
		Use:   "pgdiagram",
		Short: "Draw ER diagrams of PostgreSQL schemas",
		Long: `pgdiagram draws an ER diagram of a PostgreSQL schema given as one file:
a pg_dump --schema-only dump, plain DDL, or the JSON printed by
'pgdiagram query' run against a live database.

Tables and views are laid out in layers with orthogonal, labelled
foreign-key edges routed to cross as little as possible. Output is SVG,
PNG, or a self-contained interactive HTML page.`,
		Example: `  pg_dump --schema-only mydb > schema.sql
  pgdiagram render schema.sql -o er.svg
  pgdiagram render schema.sql -o er.html -o er.png --theme classic --indexes section
  pgdiagram render schema.sql -o orders.svg --focus orders --depth 2
  psql -XAtq -f <(pgdiagram query) mydb > schema.json && pgdiagram render schema.json -o er.html`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.AddCommand(
		newRenderCmd(streams),
		newInspectCmd(streams),
		newQueryCmd(streams),
		newVersionCmd(streams),
	)
	return root
}
