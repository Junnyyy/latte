package e2e

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestDashboardRestoresTheTerminalAndEndsOnASignal(t *testing.T) {
	bin := candidate(t)
	shims := fixtureBin(t)
	cases := []struct {
		sig     syscall.Signal
		ignored bool
		dies    bool
	}{
		{sig: syscall.SIGHUP, dies: true},
		{sig: syscall.SIGINT, dies: true},
		{sig: syscall.SIGTERM, dies: true},
		{sig: syscall.SIGQUIT},
		{sig: syscall.SIGUSR1},
		{sig: syscall.SIGUSR2},
		{sig: syscall.SIGALRM},
		{sig: syscall.SIGHUP, ignored: true},
		{sig: syscall.SIGINT, ignored: true},
		{sig: syscall.SIGTERM, ignored: true, dies: true},
	}
	for _, c := range cases {
		name := c.sig.String()
		if c.ignored {
			name += " ignored at start"
		}
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t, shims, nil)
			master, slave := openPTY(t)
			defer master.Close()
			defer slave.Close()
			var tty capture
			go func() { _, _ = io.Copy(&tty, master) }()
			before := termios(t, master)

			cmd := s.command(t.Context(), bin)
			if c.ignored {
				trap := "trap '' " + strings.TrimPrefix(unix(c.sig), "SIG") + `; exec "$@"`
				cmd = exec.CommandContext(t.Context(), "/bin/bash", append([]string{"-c", trap, "e2e"}, cmd.Args...)...)
				cmd.Env = s.env
			}
			cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
			check(t, cmd.Start())
			waitFor(t, func() bool { return strings.Contains(visibleScreen(tty.String()), "[q] quit") }, "the dashboard")
			time.Sleep(100 * time.Millisecond)
			sent := time.Now()
			check(t, cmd.Process.Signal(c.sig))

			var exit *exec.ExitError
			if err := cmd.Wait(); !errors.As(err, &exit) {
				t.Fatalf("latte exited with %v after %v", err, c.sig)
			}
			status := exit.Sys().(syscall.WaitStatus)
			switch {
			case c.dies && (!status.Signaled() || status.Signal() != c.sig):
				t.Errorf("latte ended with status %#x after %v, want death by the signal", status, c.sig)
			case !c.dies && (status.Signaled() || status.ExitStatus() != 128+int(c.sig)):
				t.Errorf("latte ended with status %#x after %v, want exit status %d", status, c.sig, 128+int(c.sig))
			}
			if took := time.Since(sent); took > 500*time.Millisecond {
				t.Errorf("latte took %v to end after %v", took, c.sig)
			}
			switch after := termios(t, master); after {
			case before:
			case syscall.Termios{}:
				// macOS 15 can zero the modes once it revokes the terminal of
				// the session leader that exited, so there is nothing to compare.
				t.Logf("terminal modes after %v read as zero", c.sig)
			default:
				t.Errorf("terminal modes after %v = %+v, want %+v", c.sig, after, before)
			}
		})
	}
}

func unix(sig syscall.Signal) string {
	return map[syscall.Signal]string{syscall.SIGHUP: "SIGHUP", syscall.SIGINT: "SIGINT", syscall.SIGTERM: "SIGTERM"}[sig]
}

func termios(t *testing.T, tty *os.File) syscall.Termios {
	t.Helper()
	var modes syscall.Termios
	check(t, ioctl(tty, syscall.TIOCGETA, uintptr(unsafe.Pointer(&modes))))
	return modes
}
