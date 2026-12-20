package e2e

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type initialState string

const (
	plain    initialState = "plain"
	timed    initialState = "timed"
	expiring initialState = "expiring"
	watched  initialState = "watched"
	custom   initialState = "custom"
	appOwned initialState = "app-owned"
	orphan   initialState = "launchd-owned"
	both     initialState = "two-sessions"
)

func (s *sandbox) setState(state initialState) {
	s.t.Helper()
	switch state {
	case "":
	case plain:
		s.seed(marker, "-is")
	case timed:
		s.seed(marker, "-is", "-t", "1800")
	case expiring:
		s.seed(marker, "-is", "-t", "2")
	case watched:
		pid, _ := s.target()
		s.seed(marker, "-is", "-w", strconv.Itoa(pid))
	case custom:
		s.seed(marker, "-dims")
	case appOwned, orphan:
		s.foreign(state == orphan)
	case both:
		first := s.foreign(false)
		second := s.seed(marker, "-d")
		ps := s.sessions()
		if len(ps) != 2 || ps[0].pid != first || ps[1].pid != second {
			s.t.Fatalf("expected foreign PID first, got %+v", ps)
		}
	}
}

type cliCase struct {
	name   string
	args   []string
	env    []string
	state  initialState
	setup  func(*sandbox) string
	allow  allowance
	tokens []string
}

func testCLI(t *testing.T, bin, shims string) {
	oneTarget := func(s *sandbox) string { s.target(); return targetName }
	twoTargets := func(s *sandbox) string { s.target(); s.target(); return targetName }
	targetPID := func(s *sandbox) string { pid, _ := s.target(); return strconv.Itoa(pid) }
	deadPID := func(s *sandbox) string {
		pid, stop := s.target()
		stop()
		return strconv.Itoa(pid)
	}

	cases := []cliCase{
		{name: "version", args: []string{"--version"}, allow: versionNewline},
		{name: "short-version", args: []string{"-v"}, allow: frameworkErrorNewline},
		{name: "help", args: []string{"--help"}, allow: helpText, tokens: []string{"on", "off", "status", "--help", "--version", "--completions"}},
		{name: "help-on", args: []string{"on", "-h"}, allow: helpText, tokens: []string{"on", "--screen", "-d", "--flags", "--while"}},
		{name: "help-command", args: []string{"help"}, allow: frameworkErrorNewline},
		{name: "bogus", args: []string{"bogus"}, allow: frameworkErrorNewline},
		{name: "subcommand-upper", args: []string{"ON"}, allow: frameworkErrorNewline},
		{name: "subcommand-mixed-case", args: []string{"Status"}, allow: frameworkErrorNewline},
		{name: "subcommand-typo", args: []string{"stauts"}, allow: frameworkErrorNewline},
		{name: "version-upper", args: []string{"--VERSION"}, allow: frameworkErrorNewline},
		{name: "status-option-typo", args: []string{"status", "--scren"}, allow: frameworkErrorNewline},
		// Capture the documented wizard switch without entering the interactive wizard.
		{name: "wizard-removed", args: []string{"--wizard", "--help"}, allow: removedFrameworkFlags},
		{name: "log-level-removed", args: []string{"status", "--log-level", "debug"}, allow: removedFrameworkFlags},
		{name: "status-default"},
		{name: "status-extra", args: []string{"status", "extra"}, allow: frameworkErrorNewline},
		{name: "on-preflight-error-keeps-session", args: []string{"on", "--while", "lattetestmissing"}, state: timed},
		{name: "duration-while-spaces", args: []string{"30m", "--while", "lattetestmissing Two Words"}},
		{name: "while-pid-bom", args: []string{"on", "--while", "\ufeff1"}},
		{name: "on-env-bom", args: []string{"on"}, env: []string{"LATTE_FLAGS=d\ufeffi"}},
		{name: "on-env-next-line", args: []string{"on"}, env: []string{"LATTE_FLAGS=d\u0085i"}},
		{name: "while-name", args: []string{"on", "--while", "$target"}, setup: oneTarget},
		{name: "while-pid", args: []string{"on", "--while", "$target"}, setup: targetPID},
		{name: "while-equals", args: []string{"on", "--while=$target"}, setup: oneTarget},
		{name: "while-dead", args: []string{"on", "--while", "$target"}, setup: deadPID},
		{name: "while-ambiguous", args: []string{"on", "--while", "$target"}, setup: twoTargets},
		{name: "while-enclosing", args: []string{"on", "--while", "$target"}, setup: oneTarget},
	}
	cases = append(cases,
		cliCase{name: "parser-root-separator", args: []string{"--"}},
		cliCase{name: "parser-separator-before-on", args: []string{"--", "on"}},
		cliCase{name: "parser-on-separator", args: []string{"on", "--"}},
		cliCase{name: "parser-on-short-screen-separator", args: []string{"on", "-d", "--"}},
		cliCase{name: "parser-on-screen-separator", args: []string{"on", "--screen", "--"}},
		cliCase{name: "parser-on-flags-separator", args: []string{"on", "--flags", "di", "--"}},
		cliCase{name: "parser-status-separator", args: []string{"status", "--"}},
		cliCase{name: "parser-off-separator", args: []string{"off", "--"}, state: plain},
		cliCase{name: "parser-on-forced-text", args: []string{"on", "--", "extra"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-forced-screen", args: []string{"on", "--", "--screen"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-forced-help", args: []string{"on", "--", "--help"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-missing-flags-before-separator", args: []string{"on", "--flags", "--"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-missing-while-before-separator", args: []string{"on", "--while", "--"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-child-and-parent-separator", args: []string{"on", "--", "--"}},
		cliCase{name: "parser-parent-already-has-separator", args: []string{"--", "on", "--", "--"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-root-forced-help", args: []string{"--", "--help"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-completions-equals-bash", args: []string{"--completions=bash"}, allow: completionText, tokens: []string{"COMP_WORDS", "on", "--screen", "--flags", "--while"}},
		cliCase{name: "parser-completions-equals-zsh", args: []string{"--completions=zsh"}, allow: completionText, tokens: []string{"#compdef latte", "on", "--screen", "--flags", "--while"}},
		cliCase{name: "parser-version-equals", args: []string{"--version=1"}, allow: versionNewline},
		cliCase{name: "parser-help-equals", args: []string{"--help=1"}, allow: helpText, tokens: []string{"USAGE", "status", "--version"}},
		cliCase{name: "parser-on-flags-short-help", args: []string{"on", "--flags", "-h"}},
		cliCase{name: "parser-on-flags-help", args: []string{"on", "--flags", "--help"}},
		cliCase{name: "parser-on-flags-version", args: []string{"on", "--flags", "--version"}},
		cliCase{name: "parser-on-while-help", args: []string{"on", "--while", "--help"}},
		cliCase{name: "parser-on-while-version", args: []string{"on", "--while", "--version"}},
		cliCase{name: "parser-on-unknown-help", args: []string{"on", "--bogus", "--help"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-unknown-version", args: []string{"on", "--bogus", "--version"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-while-completions", args: []string{"on", "--while", "--completions", "bash"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-on-flags-completions", args: []string{"on", "--flags", "--completions", "bash"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-duration-non-ascii-unit", args: []string{"1ſ"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-completions-before-help", args: []string{"--help", "--completions", "bash"}, allow: completionText, tokens: []string{"COMP_WORDS", "on", "--screen", "--flags", "--while"}},
		cliCase{name: "parser-invalid-completions-disables-help", args: []string{"--help", "--completions", "Bash"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-missing-completions-leaves-help", args: []string{"--help", "--completions"}, allow: helpText, tokens: []string{"USAGE", "status", "--version"}},
		cliCase{name: "parser-help-false-version", args: []string{"--help=false", "--version"}, allow: versionNewline},
		cliCase{name: "parser-help-false", args: []string{"--help", "false"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-unknown-dash-then-help", args: []string{"--bogus", "--help"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-help-after-operand", args: []string{"extra", "--bogus", "--help"}, allow: helpText, tokens: []string{"USAGE", "status", "--version"}},
		cliCase{name: "parser-help-before-child-help", args: []string{"--help", "on", "-h"}, allow: helpText, tokens: []string{"USAGE", "--screen", "--while"}},
		cliCase{name: "parser-version-before-child-help", args: []string{"--version", "on", "-h"}, allow: versionNewline},
		cliCase{name: "parser-upper-child-parent-leftover", args: []string{"ON", "extra"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-trimmed-inline-option", args: []string{"on", " --flags=di "}},
		cliCase{name: "parser-untrimmed-separate-value", args: []string{"on", "--flags", "di "}},
		cliCase{name: "parser-empty-equals", args: []string{"on", "--flags=", "di"}, allow: frameworkErrorNewline},
		cliCase{name: "parser-separator-after-duration", args: []string{"30m", "--"}},
	)
	for _, shell := range []string{"bash", "zsh", "fish", "sh"} {
		cases = append(cases, cliCase{
			name: "completions-" + shell, args: []string{"--completions", shell},
			allow: completionText, tokens: []string{"on", "off", "status", "--screen", "--flags", "--while"},
		})
	}

	for _, state := range []initialState{"", plain, timed, watched, custom, appOwned, orphan, both} {
		for _, action := range []string{"on", "off", "status"} {
			name := string(state)
			if name == "" {
				name = "none"
			}
			cases = append(cases, cliCase{name: action + "-" + name, args: []string{action}, state: state})
		}
	}
	for _, duration := range []string{"30m", "2h", "90s", "0m", "30x", "1H"} {
		c := cliCase{name: "duration-" + duration, args: []string{duration}}
		if duration == "30x" {
			c.allow = frameworkErrorNewline
		}
		cases = append(cases, c)
	}

	options := []struct {
		name      string
		args      []string
		framework bool
		setup     func(*sandbox) string
	}{
		{"short-screen", []string{"-d"}, false, nil},
		{"screen", []string{"--screen"}, false, nil},
		{"flags", []string{"--flags", "dims"}, false, nil},
		{"flags-leading-dash", []string{"--flags", "-dims"}, false, nil},
		{"flags-invalid", []string{"--flags", "xz"}, false, nil},
		{"flags-dash-only", []string{"--flags", "-"}, false, nil},
		{"flags-empty", []string{"--flags", ""}, false, nil},
		{"flags-and-screen", []string{"--flags", "di", "--screen"}, false, nil},
		{"flags-equals", []string{"--flags=di"}, false, nil},
		{"flags-missing", []string{"--flags"}, true, nil},
		{"while-missing", []string{"--while"}, true, nil},
		{"while-empty", []string{"--while", ""}, false, nil},
		{"while-not-running", []string{"--while", "lattetestmissing"}, false, nil},
		{"unknown", []string{"--unknown"}, true, nil},
		{"duplicate-flags", []string{"--flags", "d", "--flags", "i"}, true, nil},
		{"duplicate-while", []string{"--while", "$target", "--while", "lattetestmissing"}, true, oneTarget},
		{"duplicate-screen", []string{"--screen", "-d"}, true, nil},
		{"screen-equals-true", []string{"--screen=true"}, false, nil},
		{"screen-equals-false", []string{"--screen=false"}, false, nil},
		{"screen-space-false", []string{"--screen", "false"}, false, nil},
		{"screen-space-true", []string{"--screen", "true"}, false, nil},
		{"while-and-screen", []string{"--while", "$target", "--screen"}, false, oneTarget},
		{"flags-and-while", []string{"--flags", "di", "--while", "$target"}, false, oneTarget},
		{"screen-equals-yes", []string{"--screen=yes"}, true, nil},
		{"screen-equals-upper-true", []string{"--screen=TRUE"}, true, nil},
		{"screen-equals-maybe", []string{"--screen=maybe"}, true, nil},
		{"screen-space-no", []string{"--screen", "no"}, true, nil},
		{"screen-space-1", []string{"--screen", "1"}, true, nil},
		{"short-screen-space-off", []string{"-d", "off"}, true, nil},
		{"screen-upper", []string{"--SCREEN"}, true, nil},
		{"short-screen-upper", []string{"-D"}, true, nil},
		{"flags-upper", []string{"--FLAGS", "di"}, true, nil},
		{"while-mixed-case", []string{"--While", "$target"}, true, oneTarget},
		{"screen-typo", []string{"--scren"}, true, nil},
		{"flags-typo", []string{"--flgs", "di"}, true, nil},
		{"while-typo", []string{"--whille", "$target"}, true, oneTarget},
	}
	for _, command := range []string{"on", "30m"} {
		for _, option := range options {
			c := cliCase{name: command + "-" + option.name, args: append([]string{command}, option.args...), setup: option.setup}
			if command == "on" && option.framework {
				c.allow = frameworkErrorNewline
			}
			cases = append(cases, c)
		}
		cases = append(cases,
			cliCase{name: command + "-env-valid", args: []string{command}, env: []string{"LATTE_FLAGS=-dm u"}},
			cliCase{name: command + "-env-invalid", args: []string{command}, env: []string{"LATTE_FLAGS=-dxz"}},
			cliCase{name: command + "-env-overridden", args: []string{command, "--flags", "i"}, env: []string{"LATTE_FLAGS=-dz"}},
		)
	}
	cases = append(cases,
		cliCase{name: "30m-while-name", args: []string{"30m", "--while", "$target"}, setup: oneTarget},
		cliCase{name: "30m-while-equals", args: []string{"30m", "--while=$target"}, setup: oneTarget},
		cliCase{name: "30m-while-dead", args: []string{"30m", "--while", "$target"}, setup: deadPID},
		cliCase{name: "30m-while-ambiguous", args: []string{"30m", "--while", "$target"}, setup: twoTargets},
	)

	twins := map[string]struct {
		golden string
		argv   []string
	}{
		"on-screen-upper":       {"on-screen", []string{"on", "--screen"}},
		"on-short-screen-upper": {"on-short-screen", []string{"on", "-d"}},
		"on-flags-upper":        {"on-flags-equals", []string{"on", "--flags=di"}},
		"on-while-mixed-case":   {"while-name", []string{"on", "--while", targetName}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSandbox(t, shims, c.env)
			s.setState(c.state)
			args := slices.Clone(c.args)
			if c.setup != nil {
				target := c.setup(s)
				for i := range args {
					args[i] = strings.ReplaceAll(args[i], "$target", target)
				}
			}
			if args == nil {
				args = []string{}
			}
			r := recording{Env: c.env, Stdin: "devnull", Steps: []recordedStep{s.cli(bin, args, c.name == "while-enclosing")}}
			if twin, ok := twins[c.name]; ok {
				if os.Getenv("LATTE_E2E_UPDATE") == "1" {
					t.Skip("compared with the golden of its lowercase twin, which this run does not rewrite")
				}
				r.Steps[0].Argv = &twin.argv
				compare(t, "cli/"+twin.golden, r, exact, nil)
				return
			}
			compare(t, "cli/"+c.name, r, c.allow, c.tokens)
		})
	}
	t.Run("watch-exit", func(t *testing.T) {
		s := newSandbox(t, shims, nil)
		pid, stop := s.target()
		start := s.cli(bin, []string{"on", "--while", strconv.Itoa(pid)}, false)
		stop()
		waitFor(t, func() bool { return len(s.sessions()) == 0 }, "watched session to end")
		r := recording{Stdin: "devnull", Steps: []recordedStep{
			start, s.cli(bin, []string{"status"}, false),
		}}
		r.Steps[1].Action = "target exits"
		compare(t, "cli/watch-exit", r, exact, nil)
	})
}
