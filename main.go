// Command latte keeps a Mac awake by running caffeinate.
package main

import (
	"context"
	_ "embed"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/cli"
	"github.com/Junnyyy/latte/internal/term"
)

//go:embed VERSION
var version string

func main() {
	// With SIGPIPE caught, a write to a closed stdout fails instead of killing
	// latte, so `latte status | true` exits 0 as 0.4.1 did. Unlike
	// signal.Ignore, this leaves SIGPIPE alone in the caffeinate latte spawns.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	os.Exit(cli.Run(context.Background(), os.Args[1:], cli.Env{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		StdinTTY:   term.IsTerminal(os.Stdin.Fd()),
		StdoutTTY:  term.IsTerminal(os.Stdout.Fd()),
		StderrTTY:  term.IsTerminal(os.Stderr.Fd()),
		LatteFlags: os.Getenv("LATTE_FLAGS"),
		Version:    strings.TrimSpace(version),
		PID:        os.Getpid(),
		Sessions:   caffeinate.System{},
	}))
}
