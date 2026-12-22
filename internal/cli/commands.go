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

type command struct{ env Env }

func (c command) print(s string)   { io.WriteString(c.env.Stdout, s) }
func (c command) println(s string) { io.WriteString(c.env.Stdout, s+"\n") }

func (c command) bold(s string) string   { return c.style("1", s) }
func (c command) dim(s string) string    { return c.style("2", s) }
func (c command) green(s string) string  { return c.style("32", s) }
func (c command) yellow(s string) string { return c.style("33", s) }

func (c command) style(sgr, s string) string {
	if !c.env.StdoutTTY {
		return s
	}
	return "\x1b[" + sgr + "m" + s + "\x1b[0m"
}

func (c command) fail(msg string) int {
	io.WriteString(c.env.Stderr, msg+"\n")
	return 1
}

func (c command) status(ctx context.Context) int {
	s := c.env.Sessions.Detect(ctx)
	if s == nil {
		c.println(c.bold("☕") + " No caffeinate running")
		return 0
	}
	now := time.Now()
	c.println(c.bold("☕") + " " + c.green("Active") + " — " + flags.Describe(s.Flags))
	switch s.Owner.Kind {
	case caffeinate.OwnerApp:
		c.println(fmt.Sprintf("   Started by: %s %s", s.Owner.Name, c.dim(fmt.Sprintf("(PID %d)", s.Owner.PID))))
	case caffeinate.OwnerUnknown:
		c.println("   Started by: another app")
	}
	c.println("   Running for: " + caffeinate.FormatDuration(s.Elapsed(now)))
	if s.Watching != nil {
		c.println(fmt.Sprintf("   Until: %s exits %s", s.Watching.Name, c.dim(fmt.Sprintf("(PID %d)", s.Watching.PID))))
	}
	if left, ok := s.Remaining(now); ok {
		c.println("   Remaining: " + caffeinate.FormatDuration(left))
	} else if s.Watching == nil {
		c.println("   Duration: " + c.dim("indefinite"))
	}
	return 0
}

func (c command) off(ctx context.Context) int {
	s := c.env.Sessions.Detect(ctx)
	if s == nil {
		c.println(c.bold("☕") + " " + c.dim("No caffeinate running"))
		return 0
	}
	_ = c.env.Sessions.Kill(ctx)
	line := c.bold("☕") + " " + c.green("Caffeinate stopped")
	if by, ok := s.Owner.DisplayName(); ok {
		line += " (started by " + by + ")"
	}
	c.println(line)
	return 0
}

func (c command) start(ctx context.Context, sel selection, duration, watch *string) int {
	var timeout time.Duration
	if duration != nil {
		d, err := caffeinate.ParseDuration(*duration)
		if err != nil {
			return c.fail(err.Error())
		}
		timeout = d
	}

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
		line := fmt.Sprintf("%s Caffeinate is already running (%s, %s)", c.yellow("⚠"), caffeinate.FormatDuration(existing.Elapsed(time.Now())), runningEnd)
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
	c.println(c.bold("☕") + " " + c.green("On") + headline + " — " + flags.Describe(set.String()))
	if !sel.custom {
		c.println(c.dim(flags.LidNote))
	}
	return 0
}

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

func (c command) dashboard(ctx context.Context) int {
	extra, _ := flags.FromEnv(c.env.LatteFlags)
	in := c.env.Stdin
	if !c.env.StdinTTY {
		in = strings.NewReader("")
	}
	return tui.Run(ctx, tui.Options{
		In:        in,
		Out:       c.env.Stderr,
		Sessions:  c.env.Sessions,
		Self:      c.env.PID,
		Initial:   c.env.Sessions.Detect(ctx),
		Defaults:  flags.Awake.Flags | extra,
		StdoutTTY: c.env.StdoutTTY,
	})
}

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
