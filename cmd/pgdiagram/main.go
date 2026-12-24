// Command pgdiagram draws ER diagrams of PostgreSQL schemas.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/coffee-realist/pg-diagram/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal cancels the context; restoring the default handlers
	// then lets a second Ctrl-C kill a step that does not watch the context
	// (a cgo parse of a huge statement, a blocked read of stdin).
	go func() {
		<-ctx.Done()
		stop()
	}()
	code := cli.Run(ctx, os.Args[1:], cli.IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr})
	stop()
	os.Exit(code)
}
