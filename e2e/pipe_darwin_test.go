package e2e

import (
	"os"
	"strings"
	"testing"
)

// 0.4.1 exited 0 when its stdout reader had gone, as in `latte status | true`.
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
