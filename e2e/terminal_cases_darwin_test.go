package e2e

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testTTY(t *testing.T, bin, shims string) {
	for _, command := range []string{"on", "30m"} {
		for _, answer := range []struct{ name, key string }{{"yes", "y"}, {"no", "n"}, {"ctrl-c", "\x03"}} {
			name := command + "-" + answer.name
			t.Run(name, func(t *testing.T) {
				s := newSandbox(t, shims, nil)
				s.seed(marker, "-d")
				args := []string{command}
				p := s.terminal(bin, args, true, false)
				p.waitText(p.tty.String, "(y/n)")
				r := recording{Stdin: "tty (stdout tty, stderr pipe)"}
				out, errOut := p.output()
				r.Steps = append(r.Steps, s.observe(recordedStep{Action: "prompt"}, args, out, errOut, "", nil))
				time.Sleep(100 * time.Millisecond)
				p.typeKeys(answer.key)
				code := p.finish()
				out, errOut = p.output()
				r.Steps = append(r.Steps, s.observe(recordedStep{Action: answer.key}, nil, out, errOut, "", &code))
				compare(t, "tty/"+name, r, exact, nil)
			})
		}
	}

	t.Run("stdout-tty", func(t *testing.T) {
		s := newSandbox(t, shims, nil)
		p := s.terminal(bin, nil, true, false)
		code := p.finish()
		out, errOut := p.output()
		r := recording{Stdin: "tty (stdout tty, stderr pipe)",
			Steps: []recordedStep{s.observe(recordedStep{}, []string{}, out, errOut, "", &code)}}
		compare(t, "tty/stdout-tty", r, exact, nil)
	})
	t.Run("stderr-tty", func(t *testing.T) {
		s := newSandbox(t, shims, nil)
		p := s.terminal(bin, nil, false, true)
		r := recording{Stdin: "tty (stdout pipe, stderr tty)"}
		p.waitText(p.screen, "[q] quit")
		time.Sleep(300 * time.Millisecond)
		r.Steps = append(r.Steps, s.observe(recordedStep{Action: "open"}, []string{}, p.stdout.String(), "", p.screen(), nil))
		p.typeKeys("q")
		code := p.finish()
		r.Steps = append(r.Steps, s.observe(recordedStep{Action: "q"}, nil, p.stdout.String(), "", p.screen(), &code))
		compare(t, "tty/stderr-tty", r, exact, nil)
	})
	for _, out := range []struct {
		name string
		tty  bool
	}{{"stdout-tty", true}, {"stdout-pipe", false}} {
		t.Run("dashboard-styles-"+out.name, func(t *testing.T) {
			s := newSandbox(t, shims, nil)
			p := s.terminal(bin, nil, out.tty, true)
			p.waitText(p.screen, "[q] quit")
			p.typeKeys("q")
			code := p.finish()
			step := s.observe(recordedStep{Action: "q"}, []string{}, "", "", "", &code)
			step.Styles = sgrCodes(p.tty.String())
			compare(t, "tty/dashboard-styles-"+out.name, recording{Stdin: "tty (stderr tty)", Steps: []recordedStep{step}}, exact, nil)
		})
	}
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func sgrCodes(raw string) []string {
	var codes []string
	for _, m := range sgr.FindAllStringSubmatch(raw, -1) {
		codes = append(codes, m[1])
	}
	slices.Sort(codes)
	return slices.Compact(codes)
}

type keyStep struct {
	keys     string
	want     []string
	gone     string
	keepTime bool
}

func key(keys string, want ...string) keyStep {
	return keyStep{keys: keys, want: want}
}

type tuiCase struct {
	name    string
	state   initialState
	env     []string
	watch   bool
	initial string
	keys    []keyStep
	exit    string
}

func testTUI(t *testing.T, bin, shims string) {
	const (
		active   = "● Active"
		inactive = "○ Inactive"
		awake    = "Mac stays awake, screen can sleep"
		screen   = "Mac and screen stay awake"
		quit     = "[q] quit"
	)
	cases := []tuiCase{
		{name: "empty-quit", initial: inactive},
		{name: "existing-quit", state: custom, initial: "custom flags -dims"},
		{name: "on-off", initial: inactive, keys: []keyStep{
			key("o", active, awake), key("o", active, awake), key("x", inactive),
		}},
		{name: "on-quit", initial: inactive, keys: []keyStep{key("o", active, awake)}},
		{name: "inactive-off", initial: inactive, keys: []keyStep{key("x", inactive)}},
		{name: "expires", state: expiring, initial: "Remaining:", keys: []keyStep{key("", inactive)}},
		{name: "screen-toggle-inactive", initial: inactive, keys: []keyStep{
			key("s", "[s] screen ●"), key("s", "[s] screen ○"), key("o", active, awake),
		}},
		{name: "timed", initial: inactive, keys: []keyStep{
			key("t", "Duration:"), key("30m", "30m █"), key("\r", active, "Remaining:"),
		}},
		{name: "timed-invalid", initial: inactive, keys: []keyStep{
			key("t", "Duration:"), key("abc", "abc █"), key("\r", "is not a valid duration"),
			{keys: "\x1b", want: []string{quit}, gone: "Duration:"},
		}},
		{name: "timed-erase-keys", initial: inactive, keys: []keyStep{
			key("t", "Duration:"), key("30x", "30x █"), key("\x1b[3~", "30 █"), key("m", "30m █"),
			key("\x1b\x7f", "30 █"), key("\x1b[3;5~", "3 █"),
			key("0x", "30x █"), key("\x1b\x1b[3~", "30 █"),
			{keys: "\x1b", want: []string{quit}, gone: "Duration:"},
		}},
		{name: "while", initial: inactive, watch: true, keys: []keyStep{
			key("w", "Stay awake while:"), key(targetName, targetName+" █"),
			key("\r", active, "Until "+targetName+" exits"),
		}},
		{name: "while-missing", initial: inactive, keys: []keyStep{
			key("w", "Stay awake while:"), key("lattetestmissing", "lattetestmissing █"),
			key("\r", "lattetestmissing isn't running"),
			{keys: "\x1b", want: []string{quit}, gone: "Stay awake while:"},
		}},
		{name: "screen-timed", state: timed, initial: "Remaining:", keys: []keyStep{
			{keys: "s", want: []string{screen, "[s] screen ●", "Remaining:"}, keepTime: true},
		}},
		{name: "flag-picker", state: plain, initial: awake, env: []string{"LATTE_FLAGS=u"}, keys: []keyStep{
			key("f", "[enter] apply"), key("d", "[d] display ●"), key("m", "[m] disk ●"),
			key("r", "[d] display ○", "[m] disk ○", "[u] user active ●"), key("m", "[m] disk ●"),
			key("\r", "custom flags -imsu", quit), key("f", "[enter] apply"),
			key("d", "[d] display ●"), key("\x1b", "custom flags -imsu", quit, "[s] screen ○"),
		}},
		{name: "dismiss-error", initial: inactive, env: []string{"LATTE_E2E_FAIL_START=1"}, keys: []keyStep{
			key("o", "Failed to start: caffeinate exited as soon as it started"),
			{keys: "z", want: []string{inactive}, gone: "Failed to start:"},
		}},
		{name: "foreign", state: appOwned, initial: "Started by " + ownerName, keys: []keyStep{
			key("s", "Started by "+ownerName, "[s] screen ●"), key("o", screen, "[s] screen ●"),
		}},
		{name: "foreign-orphan", state: orphan, initial: "Started by another app"},
		{name: "ctrl-c", state: plain, initial: awake, exit: "\x03"},
		{name: "fail-then-quit", initial: inactive, env: []string{"LATTE_E2E_FAIL_START=1"}, keys: []keyStep{
			key("o", "Failed to start: caffeinate exited as soon as it started"),
		}, exit: "q"},
		{name: "modifier-letters", initial: inactive, keys: []keyStep{
			key("\x0f", active, awake), key("\x1bx", inactive),
			key("t", "Duration:"), key("3", "3 █"), key("\x01", "3a █"), key("\x1bm", "3am █"),
			{keys: "\x1b", want: []string{quit}, gone: "Duration:"},
			key("f", "[enter] apply"), key("\x04", "[d] display ●"), key("\x1bm", "[m] disk ●"),
			{keys: "\x1b", want: []string{quit}, gone: "[enter] apply"},
		}, exit: "\x11"},
		{name: "kitty-and-linux-keys", initial: inactive, keys: []keyStep{
			key("t", "Duration:"), key("\x1b[[A", "Duration:"),
			{keys: "3", want: []string{"3 █"}, gone: "A3"},
			key("\x1b[109u", "3m █"), key("\x1b[13u", active), key("\x1b[99;5u", active),
		}, exit: "\x1b[113u"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSandbox(t, shims, c.env)
			if c.watch {
				s.target()
			}
			s.setState(c.state)
			started := time.Now()
			p := s.terminal(bin, nil, false, true)
			p.waitText(p.screen, c.initial, quit)
			time.Sleep(300 * time.Millisecond)
			r := recording{Env: c.env, Stdin: "tty (100x40 dashboard on stderr)"}
			appendFrame := func(action string, exit *int, shrinkingTimer bool) {
				var args []string
				if action == "open" {
					args = []string{}
				}
				step := s.observe(recordedStep{Action: action}, args, p.stdout.String(), "", p.screen(), exit)
				if shrinkingTimer {
					normalizeRestartTimer(t, step.Caffeinate, started)
				}
				r.Steps = append(r.Steps, step)
			}
			appendFrame("open", nil, false)
			keptTime := false
			for _, step := range c.keys {
				if step.keepTime {
					time.Sleep(time.Until(started.Add(1200 * time.Millisecond)))
				}
				p.typeKeys(step.keys)
				p.waitText(p.screen, step.want...)
				if step.gone != "" {
					waitFor(t, func() bool { return !strings.Contains(p.screen(), step.gone) }, "dismiss "+step.gone)
				}
				time.Sleep(60 * time.Millisecond)
				keptTime = keptTime || step.keepTime
				appendFrame(step.keys, nil, keptTime)
			}
			exitKey := c.exit
			if exitKey == "" {
				exitKey = "q"
			}
			p.typeKeys(exitKey)
			code := p.finish()
			appendFrame(exitKey, &code, keptTime)
			compare(t, "tui/"+c.name, r, exact, nil)
		})
	}
}

func normalizeRestartTimer(t *testing.T, processes []string, started time.Time) {
	t.Helper()
	if len(processes) != 1 {
		t.Fatalf("expected one restarted timer, got %q", processes)
	}
	before, raw, ok := strings.Cut(processes[0], " -t ")
	left, err := strconv.Atoi(raw)
	elapsed := int(time.Since(started).Seconds())
	if !ok || err != nil || left >= 1800 || left < 1800-elapsed-2 {
		t.Fatalf("timed restart lost the time left after about %ds: %q", elapsed, processes[0])
	}
	processes[0] = before + " -t <dur>"
}
