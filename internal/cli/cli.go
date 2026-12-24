// Package cli is the command-line interface of pgdiagram: the commands,
// flag parsing, help and the wiring of source, diagram and renderers.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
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

// Run executes the command line args (without the program name) and returns
// the process exit code. Errors are printed to streams.Err.
func Run(ctx context.Context, args []string, streams IO) int {
	err := newRootCmd(streams).execute(ctx, args, streams.Out)
	if err == nil {
		return ExitOK
	}
	fmt.Fprintf(streams.Err, "pgdiagram: %v\n", err)
	if errors.As(err, new(usageError)) {
		fmt.Fprintln(streams.Err, "Run 'pgdiagram --help' for usage.")
		return ExitUsage
	}
	return ExitError
}

// command is pgdiagram itself or one of its subcommands.
type command struct {
	use     string // name and positional arguments, as in the usage line
	short   string // the line in the list of commands
	long    string // the help text; short when empty
	example string
	nargs   int // exact number of positional arguments; -1 for any
	flags   *flagSet
	help    bool                                           // -h, --help
	run     func(ctx context.Context, args []string) error // nil for the root
	parent  *command
	sub     []*command // in the order of the help: by name
}

func newCommand(use, short string, nargs int) *command {
	c := &command{use: use, short: short, nargs: nargs}
	c.flags = newFlagSet(c.name())
	return c
}

func (c *command) name() string {
	name, _, _ := strings.Cut(c.use, " ")
	return name
}

func (c *command) path() string {
	if c.parent == nil {
		return c.name()
	}
	return c.parent.path() + " " + c.name()
}

func (c *command) lookup(name string) *command {
	i := slices.IndexFunc(c.sub, func(s *command) bool { return s.name() == name })
	if i < 0 {
		return nil
	}
	return c.sub[i]
}

// execute runs the subcommand named by the first argument that is not a
// flag with the other arguments, so flags may come before the name too.
// Without a name it prints the help.
func (c *command) execute(ctx context.Context, args []string, out io.Writer) error {
	afterFlag := false // the previous argument is a flag that may take this one as its value
	for i, a := range args {
		if a == "--" {
			break
		}
		if a != "-" && strings.HasPrefix(a, "-") {
			afterFlag = !strings.Contains(a, "=")
			continue
		}
		sub := c.lookup(a)
		if sub == nil && afterFlag {
			afterFlag = false
			continue
		}
		if sub == nil {
			return c.unknownCommand(a)
		}
		c, args = sub, slices.Delete(slices.Clone(args), i, i+1)
		break
	}
	pos, err := c.flags.parse(args)
	if err != nil {
		return err
	}
	if c.help || c.run == nil {
		return c.printHelp(out)
	}
	switch {
	case c.nargs == 0 && len(pos) > 0:
		return usagef("unknown command %q for %q", pos[0], c.path())
	case c.nargs > 0 && len(pos) != c.nargs:
		return usagef("accepts %d arg(s), received %d", c.nargs, len(pos))
	}
	return c.run(ctx, pos)
}

// unknownCommand returns the error for a name that is not a subcommand of
// c, suggesting the subcommands it may be a typo or a prefix of.
func (c *command) unknownCommand(name string) error {
	msg := fmt.Sprintf("unknown command %q for %q", name, c.path())
	var like []string
	for _, s := range c.sub {
		n := s.name()
		if n != "help" && (editDistance(strings.ToLower(name), n) <= 2 || strings.HasPrefix(n, strings.ToLower(name))) {
			like = append(like, n)
		}
	}
	if len(like) > 0 {
		msg += "\n\nDid you mean this?\n\t" + strings.Join(like, "\n\t") + "\n"
	}
	return usageError{errors.New(msg)}
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := range len(a) {
		cur[0] = i + 1
		for j := range len(b) {
			cost := 1
			if a[i] == b[j] {
				cost = 0
			}
			cur[j+1] = min(prev[j+1]+1, cur[j]+1, prev[j]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func (c *command) printHelp(out io.Writer) error {
	text := c.long
	if text == "" {
		text = c.short
	}
	_, err := fmt.Fprintf(out, "%s\n\n%s", strings.TrimRight(text, " \n"), c.usage())
	return err
}

// usage returns the usage part of the help: the usage line, examples,
// subcommands and flags.
func (c *command) usage() string {
	var b strings.Builder
	b.WriteString("Usage:")
	if c.run != nil {
		fmt.Fprintf(&b, "\n  %s [flags]", strings.TrimSuffix(c.path(), c.name())+c.use)
	}
	if len(c.sub) > 0 {
		fmt.Fprintf(&b, "\n  %s [command]", c.path())
	}
	if c.example != "" {
		fmt.Fprintf(&b, "\n\nExamples:\n%s", c.example)
	}
	if len(c.sub) > 0 {
		width := 11
		for _, s := range c.sub {
			width = max(width, len(s.name()))
		}
		b.WriteString("\n\nAvailable Commands:")
		for _, s := range c.sub {
			fmt.Fprintf(&b, "\n  %-*s %s", width, s.name(), s.short)
		}
	}
	fmt.Fprintf(&b, "\n\nFlags:\n%s", strings.TrimRight(c.flags.usages(), " \n"))
	if len(c.sub) > 0 {
		fmt.Fprintf(&b, "\n\nUse \"%s [command] --help\" for more information about a command.", c.path())
	}
	b.WriteByte('\n')
	return b.String()
}

func newRootCmd(streams IO) *command {
	root := newCommand("pgdiagram", "Draw ER diagrams of PostgreSQL schemas", 0)
	root.long = `pgdiagram draws an ER diagram of a PostgreSQL schema given as one file:
a pg_dump --schema-only dump, plain DDL, or the JSON printed by
'pgdiagram query' run against a live database.

Tables and views are laid out in layers with orthogonal, labelled
foreign-key edges routed to cross as little as possible. Output is SVG,
PNG, or a self-contained interactive HTML page.`
	root.example = `  pg_dump --schema-only mydb > schema.sql
  pgdiagram render schema.sql -o er.svg
  pgdiagram render schema.sql -o er.html -o er.png --theme classic --indexes section
  pgdiagram render schema.sql -o orders.svg --focus orders --depth 2
  psql -XAtq -f <(pgdiagram query) mydb > schema.json && pgdiagram render schema.json -o er.html`

	help := newCommand("help [command]", "Help about any command", -1)
	help.long = `Help provides help for any command in the application.
Simply type pgdiagram help [path to command] for full details.`
	help.run = func(_ context.Context, args []string) error {
		if len(args) == 0 {
			return root.printHelp(streams.Out)
		}
		if c := root.lookup(args[0]); c != nil {
			return c.printHelp(streams.Out)
		}
		_, err := fmt.Fprintf(streams.Out, "Unknown help topic %#q\n%s", args, root.usage())
		return err
	}

	root.sub = []*command{
		help,
		newInspectCmd(streams),
		newQueryCmd(streams),
		newRenderCmd(streams),
		newVersionCmd(streams),
	}
	for _, c := range append([]*command{root}, root.sub...) {
		if c != root {
			c.parent = root
		}
		c.flags.BoolVar(&c.help, "help", "h", false, "help for "+c.name())
	}
	return root
}
