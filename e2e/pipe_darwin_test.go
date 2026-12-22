package e2e

import (
	"os"
	"strings"
	"testing"
)

func TestClosedStdoutExitsZero(t *testing.T) {
	bin := candidate(t)
	shims := fixtureBin(t)
	for _, args := range [][]string{{"--version"}, {"--help"}, {"--completions", "bash"}, {"status"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			s := newSandbox(t, shims, nil)
			r, w, err := os.Pipe()
			check(t, err)
			check(t, r.Close())
			cmd := s.command(t.Context(), bin, args...)
			cmd.Env = s.env
			cmd.Stdout = w
			err = cmd.Run()
			check(t, w.Close())
			if code := exitCode(err); code != 0 {
				t.Fatalf("latte %q with a closed stdout exited %d (%v), want 0", args, code, err)
			}
		})
	}
}

func TestPipedOutputHasNoEscapeCodes(t *testing.T) {
	bin := candidate(t)
	shims := fixtureBin(t)
	for _, c := range []struct {
		args  []string
		state initialState
	}{
		{nil, ""},
		{nil, plain},
		{[]string{"status"}, ""},
		{[]string{"status"}, appOwned},
		{[]string{"status"}, watched},
		{[]string{"on"}, ""},
		{[]string{"on"}, plain},
		{[]string{"30m"}, ""},
		{[]string{"30m"}, plain},
		{[]string{"off"}, ""},
		{[]string{"off"}, plain},
	} {
		t.Run(strings.Join(append(c.args, string(c.state)), " "), func(t *testing.T) {
			s := newSandbox(t, shims, nil)
			s.setState(c.state)
			step := s.cli(bin, c.args, false)
			out := strings.Join(append(step.Stdout, step.Stderr...), "\n")
			if *step.Exit != 0 || !strings.Contains(out, "☕") || strings.Contains(out, "\x1b") {
				t.Errorf("latte %q to a pipe exited %d and printed %q, want 0 and no escape codes", c.args, *step.Exit, out)
			}
		})
	}
}
