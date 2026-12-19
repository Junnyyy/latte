// Package tui is latte's live dashboard.
package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
	"github.com/Junnyyy/latte/internal/term"
)

// Options configure Run.
type Options struct {
	In       io.Reader // keys; put in raw mode when it is a terminal
	Out      io.Writer // frames
	Sessions caffeinate.Sessions
	Self     int                 // latte's PID, which --while never picks
	Initial  *caffeinate.Session // the session running at launch, or nil
	Defaults flags.Set           // the awake preset plus LATTE_FLAGS
	// StdoutTTY turns color on, as it did for Ink, though frames go to Out.
	StdoutTTY bool
}

// Run shows the dashboard until the user quits and returns the exit code.
// It draws inline: it hides the cursor, redraws the frame in place, and leaves
// the last frame on screen.
func Run(ctx context.Context, o Options) int {
	m := newModel(o.Initial, o.Defaults, time.Now)
	color := colorEnabled(os.LookupEnv, o.StdoutTTY)

	restore := func() {}
	if f, ok := o.In.(*os.File); ok {
		if r, err := term.MakeRaw(f.Fd()); err == nil {
			restore = r
		}
	}
	width := func() int { return 0 }
	if f, ok := o.Out.(*os.File); ok {
		width = func() int { return term.Width(f.Fd()) }
	}
	r := &renderer{out: o.Out, width: width}
	cleanup := func() {
		r.finish()
		restore()
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGWINCH,
		syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGALRM)
	defer signal.Stop(signals)

	events := make(chan any)
	done := make(chan struct{})
	send := func(msg any) {
		select {
		case events <- msg:
		case <-done:
		}
	}
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := o.In.Read(buf)
			for _, k := range decode(buf[:n]) {
				send(k)
			}
			if err != nil {
				send(inputEndedMsg{})
				return
			}
		}
	}()

	var mutating sync.WaitGroup
	dispatch := func(effects []any) {
		for _, e := range effects {
			switch e.(type) {
			case restartEffect, stopEffect:
				mutating.Add(1)
				go func() {
					msg := execute(ctx, o, e)
					mutating.Done()
					send(msg)
				}()
			default:
				go func() { send(execute(ctx, o, e)) }()
			}
		}
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	code := 0
	r.draw(render(view(m), color))
	for !m.quit && code == 0 {
		select {
		case msg := <-events:
			dispatch(m.update(msg))
		case <-ticker.C:
			dispatch(m.update(tickMsg{}))
		case sig := <-signals:
			if sig != syscall.SIGWINCH {
				code = 128 + int(sig.(syscall.Signal))
				continue
			}
			r.resize()
		}
		// Ink unmounted on quit before it drew again, so the frame on screen,
		// error line included, is the one before the quitting key.
		if !m.quit {
			r.draw(render(view(m), color))
		}
	}
	// A start or stop in flight finishes first, so latte never exits with a
	// session stopped and not yet restarted. A signal during that wait exits
	// at once, so a stuck ps or pkill can't hold latte open.
	close(done)
	finished := make(chan struct{})
	go func() {
		mutating.Wait()
		close(finished)
	}()
	for waiting := true; waiting; {
		select {
		case <-finished:
			waiting = false
		case sig := <-signals:
			if sig != syscall.SIGWINCH {
				code, waiting = 128+int(sig.(syscall.Signal)), false
			}
		}
	}
	cleanup()
	return code
}

func execute(ctx context.Context, o Options, e any) any {
	s := o.Sessions
	switch e := e.(type) {
	case restartEffect:
		_ = s.Kill(ctx)
		session, err := s.Start(ctx, e.spec)
		return startedMsg{session, err}
	case stopEffect:
		_ = s.Kill(ctx)
		return stoppedMsg{}
	case detectEffect:
		return detectedMsg{e.version, s.Detect(ctx)}
	case recoverEffect:
		return recoveredMsg{s.Detect(ctx)}
	case resolveEffect:
		procs, err := s.Processes(ctx)
		if err != nil {
			return resolvedMsg{slot: e.slot, err: fmt.Errorf("Couldn't list running processes to find %s.", e.query)}
		}
		target, err := caffeinate.ResolveTarget(e.query, procs, o.Self)
		return resolvedMsg{e.slot, target, err}
	}
	panic(fmt.Sprintf("tui: unknown effect %T", e))
}

// renderer redraws a frame in place the way Ink's log-update does: it erases
// the rows the last frame covered, writes the new one with a trailing newline,
// and wraps each write in a synchronized-output block.
type renderer struct {
	out     io.Writer
	width   func() int
	last    string
	rows    int
	started bool
	stale   bool
}

func (r *renderer) draw(frame string) {
	if r.started && !r.stale && frame == r.last {
		return
	}
	var b strings.Builder
	b.WriteString("\x1b[?2026h")
	if r.started {
		for i := range r.rows {
			b.WriteString("\x1b[2K")
			if i < r.rows-1 {
				b.WriteString("\x1b[1A")
			}
		}
		b.WriteString("\x1b[G")
	} else {
		b.WriteString("\x1b[?25l")
	}
	b.WriteString(frame + "\n\x1b[?2026l")
	io.WriteString(r.out, b.String())
	r.last, r.rows, r.started, r.stale = frame, rowsOf(frame, r.width())+1, true, false
}

func (r *renderer) resize() {
	if r.started {
		r.rows = rowsOf(r.last, r.width()) + 1
		r.stale = true
	}
}

// finish shows the cursor. Ink showed it twice, once on unmount and once on
// exit; writing both keeps transcripts byte-identical.
func (r *renderer) finish() {
	if r.started {
		io.WriteString(r.out, "\x1b[?25h\x1b[?25h")
	}
}

var sgrCodes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func rowsOf(frame string, width int) int {
	rows := 0
	for line := range strings.SplitSeq(frame, "\n") {
		w := displayWidth(sgrCodes.ReplaceAllString(line, ""))
		if width <= 0 || w <= width {
			rows++
		} else {
			rows += (w + width - 1) / width
		}
	}
	return rows
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w++
		if wide(r) {
			w++
		}
	}
	return w
}

// wide reports East Asian wide runes, such as ☕ and CJK, which take two columns.
func wide(r rune) bool {
	return r == '☕' || r >= 0x1100 && (r <= 0x115f ||
		r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xff60 || r >= 0xffe0 && r <= 0xffe6 ||
		r >= 0x1f300 && r <= 0x1faff || r >= 0x20000 && r <= 0x3fffd)
}

var (
	term256   = regexp.MustCompile(`(?i)-256(color)?$`)
	termColor = regexp.MustCompile(`(?i)^screen|^xterm|^vt100|^vt220|^rxvt|color|ansi|cygwin|linux`)
	teamCity  = regexp.MustCompile(`^(9\.(0*[1-9]\d*)\.|\d{2,}\.)`)
	jsInt     = regexp.MustCompile(`^[ \t\n\v\f\r]*([+-]?\d+)`)
)

// colorEnabled decides color the way Ink's chalk 5.6 does on macOS: its
// vendored supports-color, asked about stdout.
func colorEnabled(lookup func(string) (string, bool), stdoutTTY bool) bool {
	has := func(k string) bool { _, ok := lookup(k); return ok }
	get := func(k string) string { v, _ := lookup(k); return v }

	// FORCE_COLOR is a level read with JavaScript's parseInt. A value with no
	// leading integer is NaN: it still counts as set, at level 0.
	forced, level := false, 0
	if v, ok := lookup("FORCE_COLOR"); ok {
		forced = true
		switch {
		case v == "true" || v == "":
			level = 1
		case v == "false":
			return false
		default:
			if m := jsInt.FindStringSubmatch(v); m != nil {
				n, err := strconv.Atoi(m[1])
				if err != nil || n > 3 {
					n = 3
				}
				if n == 0 {
					return false
				}
				level = n
			}
		}
	}
	if has("TF_BUILD") && has("AGENT_NAME") {
		return true
	}
	if !stdoutTTY && !forced {
		return false
	}
	t := get("TERM")
	switch {
	case t == "dumb":
	case has("CI"):
		for _, k := range []string{"GITHUB_ACTIONS", "GITEA_ACTIONS", "CIRCLECI", "TRAVIS", "APPVEYOR", "GITLAB_CI", "BUILDKITE", "DRONE"} {
			if has(k) {
				return true
			}
		}
		if get("CI_NAME") == "codeship" {
			return true
		}
	case has("TEAMCITY_VERSION"):
		return teamCity.MatchString(get("TEAMCITY_VERSION"))
	case get("COLORTERM") == "truecolor", t == "xterm-kitty", t == "xterm-ghostty", t == "wezterm",
		get("TERM_PROGRAM") == "iTerm.app", get("TERM_PROGRAM") == "Apple_Terminal",
		term256.MatchString(t), termColor.MatchString(t), has("COLORTERM"):
		return true
	}
	return level > 0
}
