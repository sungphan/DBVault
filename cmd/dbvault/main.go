package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/sungphan/DBVault/internal/cli"
	"github.com/sungphan/DBVault/internal/fault"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	root := cli.New(cli.ResolveBuild(cli.Build{Version: version, Commit: commit, Date: buildDate}), os.Stdout, os.Stderr)
	command, err := root.ExecuteContextC(ctx)
	if err != nil {
		if command == nil {
			command = root
		}
		cli.WriteError(os.Stderr, command, err)
	}
	os.Exit(fault.ExitCode(err))
}
