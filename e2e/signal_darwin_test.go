package e2e

import (
	"errors"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 0.4.1 died by the signal it got, so a shell running latte in a script or
// loop saw a signal death, not an exit status. latte matches it for these
// three signals; design.md lists the rest as a difference.
func TestDashboardDiesByTheSignalItGets(t *testing.T) {
	bin := candidate(t)
	shims := fixtureBin(t)
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			s := newSandbox(t, shims, nil)
			master, slave := openPTY(t)
			defer master.Close()
			var tty capture
			go func() { _, _ = io.Copy(&tty, master) }()

			// latte leads its own session here, with no shell between it and
			// the signal.
			cmd := s.command(t.Context(), bin)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
			check(t, cmd.Start())
			check(t, slave.Close())
			waitFor(t, func() bool { return strings.Contains(visibleScreen(tty.String()), "[q] quit") }, "the dashboard")
			time.Sleep(100 * time.Millisecond)
			check(t, cmd.Process.Signal(sig))

			var exit *exec.ExitError
			if err := cmd.Wait(); !errors.As(err, &exit) {
				t.Fatalf("latte exited with %v after %v, want death by the signal", err, sig)
			}
			status := exit.Sys().(syscall.WaitStatus)
			if !status.Signaled() || status.Signal() != sig {
				t.Fatalf("latte ended with status %#x after %v, want death by the signal", status, sig)
			}
		})
	}
}
