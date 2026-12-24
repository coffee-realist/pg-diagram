package cli

import (
	"context"
	"fmt"
	"runtime/debug"

	"github.com/coffee-realist/pg-diagram/internal/source/sqldump"
)

// Version is set at build time with
// -ldflags "-X github.com/coffee-realist/pg-diagram/internal/cli.Version=v1.2.3"; otherwise it is
// taken from the module build info.
var Version = ""

func version() string {
	if Version != "" {
		return Version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	v := info.Main.Version
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 12 && (v == "" || v == "(devel)") {
			v = "devel-" + s.Value[:12]
		}
	}
	if v == "" {
		v = "(devel)"
	}
	return v
}

func newVersionCmd(streams IO) *command {
	c := newCommand("version", "Print the version and the SQL parser of this build", 0)
	c.run = func(context.Context, []string) error {
		_, err := fmt.Fprintf(streams.Out, "pgdiagram %s\nparser: %s\n", version(), sqldump.Parser)
		return err
	}
	return c
}
