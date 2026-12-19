package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestSpeed compares wall time of whole latte invocations across binaries.
// LATTE_BENCH_BINS lists name=path pairs, e.g. "bun=/a/latte,go=/b/latte".
// Runs alternate between binaries so drift on the machine hits each equally.
func TestSpeed(t *testing.T) {
	spec := os.Getenv("LATTE_BENCH_BINS")
	if spec == "" {
		t.Skip("set LATTE_BENCH_BINS to name=path pairs to compare binaries")
	}
	type binary struct{ name, path string }
	var bins []binary
	for pair := range strings.SplitSeq(spec, ",") {
		name, path, ok := strings.Cut(pair, "=")
		if !ok {
			t.Fatalf("LATTE_BENCH_BINS entry %q is not name=path", pair)
		}
		bins = append(bins, binary{name, path})
	}
	runs := 30
	shims := fixtureBin(t)

	// Read-only commands run against the real system tools, as users run them.
	host := func(path string, args ...string) func() {
		return func() {
			out, err := exec.Command(path, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%s %v: %v\n%s", path, args, err, out)
			}
		}
	}
	// Commands that start or stop sessions run only inside the sandbox.
	sandboxed := func(path string, s *sandbox, args ...string) func() {
		return func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			out, err := s.command(ctx, path, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%s %v: %v\n%s", path, args, err, out)
			}
			// off reports a stopped session only if on really started one.
			if args[0] == "off" && !strings.Contains(string(out), "Caffeinate stopped") {
				t.Fatalf("%s off found no session to stop:\n%s", path, out)
			}
		}
	}

	type scenario struct {
		name string
		step func(path string, s *sandbox) func()
	}
	scenarios := []scenario{
		{"--version (startup only)", func(p string, _ *sandbox) func() { return host(p, "--version") }},
		{"status (host)", func(p string, _ *sandbox) func() { return host(p, "status") }},
		{"on, then off (sandbox)", func(p string, s *sandbox) func() {
			on, off := sandboxed(p, s, "on"), sandboxed(p, s, "off")
			return func() { on(); off() }
		}},
	}

	fmt.Printf("%-26s %-6s %9s %9s %9s  (ms, %d runs each)\n", "scenario", "binary", "p10", "median", "p90", runs)
	for _, sc := range scenarios {
		steps := make([]func(), len(bins))
		samples := make([][]time.Duration, len(bins))
		for i, b := range bins {
			steps[i] = sc.step(b.path, newSandbox(t, shims, nil))
			steps[i]() // Warm the page cache and signature checks.
		}
		for range runs {
			for i := range bins {
				start := time.Now()
				steps[i]()
				samples[i] = append(samples[i], time.Since(start))
			}
		}
		for i, b := range bins {
			slices.Sort(samples[i])
			ms := func(q float64) float64 {
				return float64(samples[i][int(q*float64(len(samples[i])-1))].Microseconds()) / 1000
			}
			fmt.Printf("%-26s %-6s %9.1f %9.1f %9.1f\n", sc.name, b.name, ms(0.1), ms(0.5), ms(0.9))
		}
	}
}
