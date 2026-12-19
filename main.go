// Command latte keeps a Mac awake by running caffeinate.
package main

import (
	"context"
	_ "embed"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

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
	code := cli.Run(context.Background(), os.Args[1:], cli.Env{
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
	})
	// The dashboard reports a signal as 128 plus its number once it has
	// restored the terminal. For SIGHUP, SIGINT, and SIGTERM, latte then dies
	// by that signal, as 0.4.1 did, so a shell running latte in a loop stops
	// with it. The Go runtime dies by only these three once latte stops
	// catching them; the signal arrives on another thread, so main waits.
	if code > 128 {
		switch sig := syscall.Signal(code - 128); sig {
		case syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM:
			signal.Reset(sig)
			_ = syscall.Kill(os.Getpid(), sig)
			time.Sleep(time.Second)
		}
	}
	os.Exit(code)
}
