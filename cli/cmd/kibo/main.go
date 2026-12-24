package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/felinics/kibotos-sdk/cli/internal/cli"
)

// Set by the release build.
var (
	version = ""
	commit  = ""
	date    = ""
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The first Ctrl-C lets the command clean up, the second one ends kibo.
	context.AfterFunc(ctx, stop)

	code := cli.Execute(ctx, os.Args[1:], cli.Options{
		Build: cli.BuildInfo{
			Version: version,
			Commit:  commit,
			Date:    date,
		},
	})
	os.Exit(code)
}
