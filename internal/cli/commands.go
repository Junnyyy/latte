package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
	"github.com/Junnyyy/latte/internal/term"
	"github.com/Junnyyy/latte/internal/tui"
)

const reset = "\x1b[0m"

func bold(s string) string   { return "\x1b[1m" + s + reset }
func dim(s string) string    { return "\x1b[2m" + s + reset }
func green(s string) string  { return "\x1b[32m" + s + reset }
func yellow(s string) string { return "\x1b[33m" + s + reset }

type command struct{ env Env }

func (c command) print(s string)   { io.WriteString(c.env.Stdout, s) }
func (c command) println(s string) { io.WriteString(c.env.Stdout, s+"\n") }

// fail prints msg on stderr and returns exit code 1.
func (c command) fail(msg string) int {
	io.WriteString(c.env.Stderr, msg+"\n")
	return 1
}

func (c command) status(ctx context.Context) int {
	s := c.env.Sessions.Detect(ctx)
	if s == nil {
		c.println(bold("☕") + " No caffeinate running")
		return 0
	}
	now := time.Now()
	c.println(bold("☕") + " " + green("Active") + " — " + flags.Describe(s.Flags))
	switch s.Owner.Kind {
	case caffeinate.OwnerApp:
		c.println(fmt.Sprintf("   Started by: %s %s", s.Owner.Name, dim(fmt.Sprintf("(PID %d)", s.Owner.PID))))
	case caffeinate.OwnerUnknown:
		c.println("   Started by: another app")
	}
	c.println("   Running for: " + caffeinate.FormatDuration(s.Elapsed(now)))
	if s.Watching != nil {
		c.println(fmt.Sprintf("   Until: %s exits %s", s.Watching.Name, dim(fmt.Sprintf("(PID %d)", s.Watching.PID))))
	}
	if left, ok := s.Remaining(now); ok {
		c.println("   Remaining: " + caffeinate.FormatDuration(left))
	} else if s.Watching == nil {
		c.println("   Duration: " + dim("indefinite"))
	}
	return 0
}

func (c command) off(ctx context.Context) int {
	s := c.env.Sessions.Detect(ctx)
	if s == nil {
		c.println(bold("☕") + " " + dim("No caffeinate running"))
		return 0
	}
	_ = c.env.Sessions.Kill(ctx)
	line := bold("☕") + " " + green("Caffeinate stopped")
	if by, ok := s.Owner.DisplayName(); ok {
		line += " (started by " + by + ")"
	}
	c.println(line)
	return 0
}

// start starts a session for sel, ending after duration or when watch exits.
func (c command) start(ctx context.Context, sel selection, duration, watch *string) int {
	var timeout time.Duration
	if duration != nil {
		d, err := caffeinate.ParseDuration(*duration)
		if err != nil {
			return c.fail(err.Error())
		}
		timeout = d
	}

	// Resolve before touching a running session, so a typo leaves it alone.
	var target *caffeinate.Target
	if watch != nil {
		procs, err := c.env.Sessions.Processes(ctx)
		if err != nil {
			return c.fail("Couldn't list running processes to find " + *watch + ".")
		}
		t, err := caffeinate.ResolveTarget(*watch, procs, c.env.PID)
		if err != nil {
			return c.fail(err.Error())
		}
		target = &t
	}
	end, hasEnd := caffeinate.DescribeEnd(timeout, target)

	if existing := c.env.Sessions.Detect(ctx); existing != nil {
		runningEnd, ok := caffeinate.DescribeEnd(existing.Timeout, existing.Watching)
		if !ok {
			runningEnd = "indefinite"
		}
		line := fmt.Sprintf("%s Caffeinate is already running (%s, %s)", yellow("⚠"), caffeinate.FormatDuration(existing.Elapsed(time.Now())), runningEnd)
		if by, ok := existing.Owner.DisplayName(); ok {
			line += ", started by " + by
		}
		c.println(line)

		newEnd := end
		if !hasEnd {
			newEnd = "indefinite"
		}
		if !c.confirm("Kill existing and start a new session (" + newEnd + ")?") {
			c.println("Cancelled.")
			return 0
		}
		_ = c.env.Sessions.Kill(ctx)
	}

	set := c.resolveFlags(sel)
	if _, err := c.env.Sessions.Start(ctx, caffeinate.Spec{Flags: set, Timeout: timeout, Watch: target}); err != nil {
		return c.fail("Error: " + err.Error())
	}
	headline := ""
	if hasEnd && duration != nil {
		headline = " for " + end
	} else if hasEnd {
		headline = " " + end
	}
	c.println(bold("☕") + " " + green("On") + headline + " — " + flags.Describe(set.String()))
	if !sel.custom {
		c.println(dim(flags.LidNote))
	}
	return 0
}

// resolveFlags is the flag set for sel. A preset adds LATTE_FLAGS to its own
// flags and warns about characters it ignores. Exact flags ignore LATTE_FLAGS.
func (c command) resolveFlags(sel selection) flags.Set {
	if sel.custom {
		return sel.exact
	}
	extra, ignored := flags.FromEnv(c.env.LatteFlags)
	if len(ignored) > 0 {
		names := make([]string, len(ignored))
		for i, r := range ignored {
			names[i] = string(r)
		}
		io.WriteString(c.env.Stderr, "latte: ignoring invalid characters in LATTE_FLAGS: "+strings.Join(names, ", ")+"\n")
	}
	return sel.preset.Flags | extra
}

// dashboard runs the TUI on stderr, so stdout stays clean.
func (c command) dashboard(ctx context.Context) int {
	extra, _ := flags.FromEnv(c.env.LatteFlags)
	return tui.Run(ctx, tui.Options{
		In:        c.env.Stdin,
		Out:       c.env.Stderr,
		Sessions:  c.env.Sessions,
		Self:      c.env.PID,
		Initial:   c.env.Sessions.Detect(ctx),
		Defaults:  flags.Awake.Flags | extra,
		StdoutTTY: c.env.StdoutTTY,
	})
}

// confirm asks a y/n question on stdout and reads one keypress in raw mode.
// Without a terminal on stdin it says yes, so scripts don't hang.
func (c command) confirm(question string) bool {
	if !c.env.StdinTTY {
		return true
	}
	c.print(question + " (y/n) ")
	restore := func() {}
	if f, ok := c.env.Stdin.(*os.File); ok {
		if r, err := term.MakeRaw(f.Fd()); err == nil {
			restore = r
		}
	}
	buf := make([]byte, 64)
	n, err := c.env.Stdin.Read(buf)
	restore()
	if n == 0 && err != nil {
		c.println("")
		return false
	}
	answer := string(buf[:n])
	c.println(answer)
	return strings.ToLower(answer) == "y"
}
