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
	// latte. Unlike signal.Ignore, this leaves SIGPIPE alone in the caffeinate
	// latte spawns.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	// A signal ignored when latte started, as under nohup, stays ignored after
	// signal.Reset, so latte can't die by it.
	deadly := map[syscall.Signal]bool{}
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM} {
		deadly[sig] = !signal.Ignored(sig)
	}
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
	// Once latte stops catching it, the Go runtime dies by SIGHUP, SIGINT, or
	// SIGTERM, and by no other signal. The signal arrives on another thread,
	// so main waits.
	if sig := syscall.Signal(code - 128); code > 128 && deadly[sig] {
		signal.Reset(sig)
		_ = syscall.Kill(os.Getpid(), sig)
		time.Sleep(time.Second)
	}
	os.Exit(code)
}
