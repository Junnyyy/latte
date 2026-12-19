package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

// driver plays the dashboard's event loop in one goroutine. Each IO reply is
// automatic when its func is set; otherwise the effect waits for a finish call,
// like a promise a test resolves by hand.
type driver struct {
	t *testing.T
	m *model

	start   func(caffeinate.Spec) (*caffeinate.Session, error)
	detect  func() *caffeinate.Session
	resolve func(query string) (caffeinate.Target, error)

	starts      []string // caffeinate args of each start
	stops       int
	queries     []string
	detects     int
	heldStarts  int
	heldDetects []any // detectEffect or recoverEffect
	heldResolve []resolveEffect
	frames      []string
}

func newDriver(t *testing.T, initial *caffeinate.Session) *driver {
	d := &driver{t: t, m: newModel(initial, flags.Awake.Flags, func() time.Time { return testNow })}
	d.frames = []string{d.frame()}
	return d
}

func (d *driver) frame() string { return render(view(d.m), false) }

func (d *driver) send(msg any) {
	pending := []any{msg}
	for len(pending) > 0 {
		effects := d.m.update(pending[0])
		pending = pending[1:]
		d.frames = append(d.frames, d.frame())
		for _, e := range effects {
			switch e := e.(type) {
			case startEffect:
				d.starts = append(d.starts, strings.Join(e.spec.Args(), " "))
				if d.start != nil {
					s, err := d.start(e.spec)
					pending = append(pending, startedMsg{s, err})
				} else {
					d.heldStarts++
				}
			case stopEffect:
				d.stops++
				pending = append(pending, stoppedMsg{})
			case detectEffect:
				d.detects++
				if d.detect != nil {
					pending = append(pending, detectedMsg{e.version, d.detect()})
				} else {
					d.heldDetects = append(d.heldDetects, e)
				}
			case recoverEffect:
				if d.detect != nil {
					pending = append(pending, recoveredMsg{d.detect()})
				} else {
					d.heldDetects = append(d.heldDetects, e)
				}
			case resolveEffect:
				d.queries = append(d.queries, e.query)
				if d.resolve != nil {
					target, err := d.resolve(e.query)
					pending = append(pending, resolvedMsg{e.slot, target, err})
				} else {
					d.heldResolve = append(d.heldResolve, e)
				}
			}
		}
	}
}

// press types keys one at a time; "\r" is enter, "\x1b" esc, "\x7f" backspace.
func (d *driver) press(keys string) {
	for _, r := range keys {
		for _, k := range decode([]byte(string(r))) {
			d.send(k)
		}
	}
}

func (d *driver) finishStart(s *caffeinate.Session, err error) {
	d.t.Helper()
	if d.heldStarts == 0 {
		d.t.Fatal("no start is waiting")
	}
	d.heldStarts--
	d.send(startedMsg{s, err})
}

func (d *driver) finishDetect(s *caffeinate.Session) {
	d.t.Helper()
	if len(d.heldDetects) == 0 {
		d.t.Fatal("no detect is waiting")
	}
	e := d.heldDetects[0]
	d.heldDetects = d.heldDetects[1:]
	if e, ok := e.(detectEffect); ok {
		d.send(detectedMsg{e.version, s})
	} else {
		d.send(recoveredMsg{s})
	}
}

func (d *driver) finishResolve(i int, target caffeinate.Target, err error) {
	d.t.Helper()
	d.send(resolvedMsg{d.heldResolve[i].slot, target, err})
}

func (d *driver) wantStarts(want ...string) {
	d.t.Helper()
	if !slices.Equal(d.starts, want) && !(len(d.starts) == 0 && len(want) == 0) {
		d.t.Errorf("starts = %q, want %q", d.starts, want)
	}
}

func (d *driver) wantFrame(contains ...string) {
	d.t.Helper()
	f := d.frame()
	for _, c := range contains {
		if !strings.Contains(f, c) {
			d.t.Errorf("frame lacks %q:\n%s", c, f)
		}
	}
}

func (d *driver) wantNoFrame(absent ...string) {
	d.t.Helper()
	f := d.frame()
	for _, c := range absent {
		if strings.Contains(f, c) {
			d.t.Errorf("frame has %q:\n%s", c, f)
		}
	}
}

// startedAs is the session a start of spec produces at testNow.
func startedAs(spec caffeinate.Spec) *caffeinate.Session {
	return &caffeinate.Session{PID: 42, Flags: spec.Flags.String(), Started: testNow, Timeout: spec.Timeout, Watching: spec.Watch}
}

func autoStart(spec caffeinate.Spec) (*caffeinate.Session, error) { return startedAs(spec), nil }

var (
	boom   = errors.New("boom")
	notZed = func(q string) (caffeinate.Target, error) {
		return caffeinate.Target{}, errors.New(q + " isn't running.")
	}
	toCursor  = func(string) (caffeinate.Target, error) { return cursor, nil }
	nothingOn = func() *caffeinate.Session { return nil }
)

func TestRendering(t *testing.T) {
	tests := []struct {
		name    string
		initial *caffeinate.Session
		has     []string
		hasNot  []string
	}{
		{"inactive", nil, []string{"○ Inactive — no caffeinate running", "[o] on", "[x] off", "[t] timed", "[w] while", "[s] screen ○", "[f] advanced", "[q] quit"}, nil},
		{"active", session(), []string{"● Active — preventing sleep", "Mac stays awake, screen can sleep", "Running for 1m", "Duration: indefinite"}, []string{"Started by"}},
		{"timed", session(timedFor(30 * time.Minute)), []string{"Remaining: 29m"}, []string{"indefinite"}},
		{"another app's", session(owned(t3)), []string{"● Active — preventing sleep\n   Started by T3 Code (PID 24976)\n"}, nil},
		{"an orphan's", session(owned(caffeinate.Owner{Kind: caffeinate.OwnerUnknown})), []string{"Started by another app"}, nil},
		{"watched", session(watchingT(cursor)), []string{"Until Cursor exits (PID 123)"}, []string{"indefinite"}},
		{"latte's screen session", session(withFlags("-dis")), []string{"[s] screen ●", "Mac and screen stay awake"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDriver(t, tt.initial)
			d.wantFrame(tt.has...)
			d.wantNoFrame(tt.hasNot...)
		})
	}
}

func TestFrameLayout(t *testing.T) {
	d := newDriver(t, nil)
	want := " ☕ latte\n\n ○ Inactive — no caffeinate running\n\n" +
		" [o] on  [x] off  [t] timed  [w] while  [s] screen ○  [f] advanced  [q] quit"
	if got := d.frame(); got != want {
		t.Errorf("idle frame:\n%q\nwant\n%q", got, want)
	}

	d.press("t")
	want = " ☕ latte\n\n ○ Inactive — no caffeinate running\n\n" +
		" Duration:  █\n e.g. 30m, 2h, 90s\n [enter] start  [esc] cancel\n\n" +
		" [o] on  [x] off  [t] timed  [w] while  [s] screen ○  [f] advanced  [q] quit"
	if got := d.frame(); got != want {
		t.Errorf("duration prompt:\n%q\nwant\n%q", got, want)
	}

	d.press("\x1bf")
	want = " ☕ latte\n\n ○ Inactive — no caffeinate running\n\n" +
		" Flags:  [d] display ○  [i] idle ●  [m] disk ○  [s] system (AC) ●  [u] user active ○\n\n" +
		" [enter] apply  [r] reset  [esc] cancel"
	if got := d.frame(); got != want {
		t.Errorf("picker:\n%q\nwant\n%q", got, want)
	}
}

func TestColors(t *testing.T) {
	m := newModel(session(owned(caffeinate.Owner{Kind: caffeinate.OwnerApp, PID: 76221, Name: "T3 Code (Beta)"}), withFlags("-i"),
		watchingT(caffeinate.Target{PID: 76221, Name: "T3 Code (Beta)"}), startedAt(testNow.Add(-(7*time.Minute+5*time.Second)))),
		flags.Awake.Flags, func() time.Time { return testNow })
	// The frame Ink 0.4.1 drew for the same session, in .audit/go-migration/ink-frame-0.4.1.raw.
	want := " \x1b[1m☕ latte\x1b[22m\n\n" +
		" \x1b[32m● Active — preventing sleep\x1b[39m\n" +
		" \x1b[33m  Started by T3 Code (Beta) \x1b[2m(PID 76221)\x1b[22m\x1b[39m\n" +
		"   custom flags -i (idle)\n" +
		"   Running for 7m 5s\n" +
		"   Until T3 Code (Beta) exits \x1b[2m(PID 76221)\x1b[22m\n\n" +
		" \x1b[1m\x1b[36m[o]\x1b[39m\x1b[22m\x1b[2m on\x1b[22m  \x1b[1m\x1b[36m[x]\x1b[39m\x1b[22m\x1b[2m off\x1b[22m  " +
		"\x1b[1m\x1b[36m[t]\x1b[39m\x1b[22m\x1b[2m timed\x1b[22m  \x1b[1m\x1b[36m[w]\x1b[39m\x1b[22m\x1b[2m while\x1b[22m  " +
		"\x1b[1m\x1b[36m[s]\x1b[39m\x1b[22m\x1b[2m screen ○\x1b[22m  \x1b[1m\x1b[36m[f]\x1b[39m\x1b[22m\x1b[2m advanced\x1b[22m  " +
		"\x1b[1m\x1b[36m[q]\x1b[39m\x1b[22m\x1b[2m quit\x1b[22m"
	if got := render(view(m), true); got != want {
		t.Errorf("colored frame:\n%q\nwant\n%q", got, want)
	}

	m = newModel(nil, flags.Awake.Flags, func() time.Time { return testNow })
	if got := render(view(m), true); !strings.Contains(got, "\x1b[2m[x] off\x1b[22m") ||
		!strings.Contains(got, "\x1b[2m○ Inactive — no caffeinate running\x1b[22m") {
		t.Errorf("inactive frame does not dim [x] and the status: %q", got)
	}
}

func TestRemainingColor(t *testing.T) {
	tests := []struct {
		started time.Duration // before testNow
		want    string
	}{
		{time.Minute, "Remaining: 29m\n"},
		{28 * time.Minute, "Remaining: \x1b[33m2m\x1b[39m"},
		{29*time.Minute + 30*time.Second, "Remaining: \x1b[31m30s\x1b[39m"},
	}
	for _, tt := range tests {
		m := newModel(session(timedFor(30*time.Minute), startedAt(testNow.Add(-tt.started))), awake, func() time.Time { return testNow })
		if got := render(view(m), true); !strings.Contains(got, tt.want) {
			t.Errorf("started %v ago: frame lacks %q:\n%q", tt.started, tt.want, got)
		}
	}
}

func TestOnOff(t *testing.T) {
	t.Run("o on inactive starts an indefinite session", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("o")
		d.wantStarts("-is")
		d.wantFrame("● Active", "Duration: indefinite")
	})
	t.Run("o on an indefinite session with the same flags does nothing", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.press("o")
		d.wantStarts()
	})
	t.Run("o on a timed session replaces it with an indefinite one at once", func(t *testing.T) {
		d := newDriver(t, session(timedFor(30*time.Minute)))
		d.start = autoStart
		d.press("o")
		d.wantStarts("-is")
		d.wantFrame("Duration: indefinite")
	})
	t.Run("x on an active session stops it", func(t *testing.T) {
		d := newDriver(t, session())
		d.press("x")
		if d.stops != 1 {
			t.Errorf("stops = %d", d.stops)
		}
		d.wantFrame("Inactive")
	})
	t.Run("x while a session starts stops it once it has started", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("ox")
		if d.stops != 0 {
			t.Fatalf("stopped before the start finished")
		}
		d.finishStart(session(), nil)
		if d.stops != 1 {
			t.Errorf("stops = %d", d.stops)
		}
		d.wantFrame("Inactive")
	})
	t.Run("o twice while a session starts starts it once", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("oo")
		d.finishStart(session(), nil)
		d.wantStarts("-is")
	})
}

func TestTimedPrompt(t *testing.T) {
	t.Run("t shows the duration input", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("t")
		d.wantFrame("Duration:", "e.g. 30m, 2h, 90s", "[enter]", "[esc]")
	})
	t.Run("an invalid duration shows its error until the value changes", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("tabc\r")
		d.wantFrame(`"abc" is not a valid duration (use e.g. 30m, 2h, 90s)`)
		d.press("\x7f")
		d.wantFrame("Duration: ab")
		d.wantNoFrame("not a valid duration")
	})
	t.Run("only letters and digits go in", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("t3 0-m")
		d.wantFrame("Duration: 30m █")
	})
	t.Run("a duration entered during a session replaces it at once", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.press("t90s\r")
		d.wantStarts("-is -t 90")
		d.wantNoFrame("e.g. 30m, 2h, 90s")
	})
	t.Run("a duration entered while a session starts replaces it after that start", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("ot30m\r")
		d.wantStarts("-is")
		d.finishStart(session(), nil)
		d.wantStarts("-is", "-is -t 1800")
	})
	t.Run("cancelling a duration that waits on another start starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("ot30m\r\x1b")
		d.finishStart(session(), nil)
		d.wantStarts("-is")
		d.wantNoFrame("e.g. 30m, 2h, 90s")
	})
	t.Run("cancelling a duration that waits on a start that fails starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("ot30m\r\x1b")
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.wantFrame("Failed to start: boom")
		d.wantStarts("-is")
	})
	t.Run("a second enter while it starts does not start it twice", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("t30m\r\r")
		d.finishStart(session(timedFor(30*time.Minute)), nil)
		d.wantStarts("-is -t 1800")
		d.wantNoFrame("e.g. 30m, 2h, 90s")
	})
	t.Run("a duration queued behind a start that fails is dropped and its prompt closes", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("ot30m\r")
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.wantStarts("-is")
		d.wantFrame("Failed to start: boom")
		d.wantNoFrame("e.g. 30m, 2h, 90s")
	})
}

func TestWhilePrompt(t *testing.T) {
	t.Run("w asks what to stay awake for", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("w")
		d.wantFrame("Stay awake while:", "An app name or PID, e.g. claude, cursor, 4242")
	})
	t.Run("a resolved app starts a session that waits for it", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start, d.resolve = autoStart, toCursor
		d.press("wcursor\r")
		if !slices.Equal(d.queries, []string{"cursor"}) {
			t.Errorf("queries = %q", d.queries)
		}
		d.wantStarts("-is -w 123")
		d.wantFrame("Until Cursor exits (PID 123)")
		d.wantNoFrame("Stay awake while:")
	})
	t.Run("names with spaces, dots, and dashes go in", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("wVisual Studio-Code.app!")
		d.wantFrame("Stay awake while: Visual Studio-Code.app █")
	})
	t.Run("an app that is not running shows why and starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start, d.resolve = autoStart, notZed
		d.press("wzed\r")
		d.wantFrame("zed isn't running.", "Stay awake while: zed")
		d.wantStarts()
	})
	t.Run("an app that is not running shows why while another start runs", func(t *testing.T) {
		d := newDriver(t, nil)
		d.resolve = notZed
		d.press("owzed\r")
		d.wantFrame("zed isn't running.", "Stay awake while: zed")
	})
	t.Run("cancelling while an app resolves starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("wc\r\x1b")
		d.finishResolve(0, cursor, nil)
		d.wantStarts()
		d.wantFrame("Inactive")
		d.wantNoFrame("Stay awake while:")
	})
	t.Run("a second enter while a watched session starts does not start another", func(t *testing.T) {
		d := newDriver(t, nil)
		d.resolve = toCursor
		d.press("wc\r\r")
		d.finishStart(session(watchingT(cursor)), nil)
		d.wantStarts("-is -w 123")
	})
	t.Run("an enter whose resolve lands after the first start finishes starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("wc\r")
		d.finishResolve(0, cursor, nil)
		d.press("\r")
		d.finishStart(session(watchingT(cursor)), nil)
		if len(d.heldResolve) != 1 {
			t.Errorf("a second resolve was issued")
		}
		d.wantStarts("-is -w 123")
	})
	t.Run("a resolve from a cancelled submit is ignored after the same query is resubmitted", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("wc\r\x1bwc\r")
		d.finishResolve(0, caffeinate.Target{PID: 1, Name: "stale"}, nil)
		d.wantStarts()
		d.finishResolve(1, cursor, nil)
		d.wantStarts("-is -w 123")
	})
	t.Run("a while target that resolves after another start finishes replaces it", func(t *testing.T) {
		first := caffeinate.Target{PID: 1, Name: "Slack"}
		d := newDriver(t, nil)
		d.press("ws\r")
		d.finishResolve(0, first, nil)
		d.press("\x1bwc\r")
		d.finishStart(session(watchingT(first)), nil)
		d.wantStarts("-is -w 1")
		d.finishResolve(1, cursor, nil)
		d.wantStarts("-is -w 1", "-is -w 123")
	})
	t.Run("cancelling a while target that waits on another start starts nothing", func(t *testing.T) {
		first := caffeinate.Target{PID: 1, Name: "Slack"}
		d := newDriver(t, nil)
		d.resolve = func(q string) (caffeinate.Target, error) {
			if q == "s" {
				return first, nil
			}
			return cursor, nil
		}
		d.press("ws\r\x1bwc\r\x1b")
		d.finishStart(session(watchingT(first)), nil)
		d.wantStarts("-is -w 1")
	})
	t.Run("a while target that resolves after the start ahead of it fails starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("owc\r")
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.finishResolve(0, cursor, nil)
		d.wantFrame("Failed to start: boom")
		d.wantStarts("-is")
	})
	t.Run("waiting for an app during a session replaces it at once", func(t *testing.T) {
		d := newDriver(t, session())
		d.start, d.resolve = autoStart, toCursor
		d.press("wc\r")
		d.wantStarts("-is -w 123")
		d.wantFrame("Until Cursor exits (PID 123)")
	})
}

func TestQueue(t *testing.T) {
	t.Run("a pending request holds its place ahead of later changes", func(t *testing.T) {
		d := newDriver(t, nil)
		d.m.enqueue(change{}, true)
		d.m.enqueue(change{kind: changeOn}, false)
		d.send(nil)
		d.wantStarts()
		d.send(resolvedMsg{1, cursor, nil})
		d.finishStart(session(watchingT(cursor)), nil)
		d.wantStarts("-is -w 123", "-is")
	})
	t.Run("a refusal that lands after its request was cancelled leaves later changes queued", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("o")
		cancelled := d.m.enqueue(change{}, true)
		d.m.queue = slices.DeleteFunc(d.m.queue, func(s *slot) bool { return s.id == cancelled })
		d.m.enqueue(change{kind: changeTimed, timeout: 90 * time.Second}, false)
		d.send(resolvedMsg{cancelled, caffeinate.Target{}, errors.New("zed isn't running.")})
		d.finishStart(session(), nil)
		d.wantStarts("-is", "-is -t 90")
	})
	t.Run("a failed start drops changes queued behind it, including one still resolving", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("o")
		d.m.enqueue(change{kind: changeTimed, timeout: 90 * time.Second}, false)
		resolving := d.m.enqueue(change{}, true)
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.send(resolvedMsg{resolving, cursor, nil})
		d.wantStarts("-is")
		d.press("t60s\r")
		d.finishStart(session(), nil)
		d.wantStarts("-is", "-is -t 60")
	})
	t.Run("a failed start shows its error over the session that runs after it", func(t *testing.T) {
		d := newDriver(t, session(timedFor(30*time.Minute)))
		d.press("o")
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.wantFrame("Inactive", "\n\n Failed to start: boom\n")
	})
	t.Run("a start that waited on a failed start shows the failure and starts nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("oo")
		d.finishStart(nil, boom)
		d.finishDetect(nil)
		d.wantFrame("Failed to start: boom")
		d.wantStarts("-is")
	})
	t.Run("a failed start shows inline, and the next key clears it and does its action", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = func(caffeinate.Spec) (*caffeinate.Session, error) { return nil, boom }
		d.detect = nothingOn
		d.press("o")
		d.wantFrame("Failed to start: boom")
		d.press("t")
		d.wantNoFrame("Failed to start")
		d.wantFrame("Duration:")
	})
	t.Run("any key dismisses the error, even one that does nothing", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = func(caffeinate.Spec) (*caffeinate.Session, error) { return nil, boom }
		d.detect = nothingOn
		d.press("o")
		d.send(key{kind: keyOther})
		d.wantNoFrame("Failed to start")
	})
}

func TestScreenToggle(t *testing.T) {
	t.Run("s turns the screen on for the next start", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("s")
		d.wantFrame("[s] screen ●")
		d.wantStarts()
		d.press("o")
		d.wantStarts("-dis")
		d.wantFrame("Mac and screen stay awake")
	})
	t.Run("s during a session restarts it with the screen on, and s again turns it off", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.press("s")
		d.wantStarts("-dis")
		d.wantFrame("Mac and screen stay awake")
		d.press("s")
		d.wantStarts("-dis", "-is")
		d.wantFrame("Mac stays awake, screen can sleep")
	})
	t.Run("s on a timed session keeps its seconds left", func(t *testing.T) {
		d := newDriver(t, session(timedFor(30*time.Minute)))
		d.start = autoStart
		d.press("s")
		d.wantStarts("-dis -t 1740")
	})
	t.Run("s on a watched session keeps the watched process", func(t *testing.T) {
		d := newDriver(t, session(watchingT(cursor)))
		d.start = autoStart
		d.press("s")
		d.wantStarts("-dis -w 123")
	})
	t.Run("s on a timed session with no time left does not restart it", func(t *testing.T) {
		d := newDriver(t, session(timedFor(30*time.Minute), startedAt(testNow.Add(-31*time.Minute))))
		d.start = autoStart
		d.press("s")
		d.wantStarts()
		d.wantFrame("[s] screen ●")
	})
	t.Run("s on a screen session started elsewhere turns the screen off", func(t *testing.T) {
		d := newDriver(t, session(withFlags("-dis")))
		d.start = autoStart
		d.press("s")
		d.wantStarts("-is")
	})
	t.Run("s queued behind a start applies to the session that start produced", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("os")
		d.finishStart(session(), nil)
		d.finishStart(session(withFlags("-dis")), nil)
		d.wantStarts("-is", "-dis")
	})
	t.Run("toggles pressed while a restart runs converge on the last setting", func(t *testing.T) {
		d := newDriver(t, session())
		d.press("sss")
		d.finishStart(session(withFlags("-dis"), startedAt(testNow)), nil)
		d.wantStarts("-dis")
		d.wantFrame("Mac and screen stay awake")
	})
	t.Run("the first frame after a restart shows 0s and the new flags", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.press("s")
		i := slices.IndexFunc(d.frames, func(f string) bool { return strings.Contains(f, "Mac and screen stay awake") })
		if i < 0 || !strings.Contains(d.frames[i], "Running for 0s") {
			t.Errorf("first frame with the new flags does not show 0s")
		}
	})
}

func TestPicker(t *testing.T) {
	t.Run("f opens the picker and hides the action bar", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("f")
		d.wantFrame("Flags:", "[d] display ○", "[enter] apply", "[esc]")
		d.wantNoFrame("[o]", "[q]")
	})
	t.Run("a letter toggles its flag", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("fd")
		d.wantFrame("[d] display ●")
	})
	t.Run("the screen toggle and the picker share one flag set", func(t *testing.T) {
		d := newDriver(t, nil)
		d.press("fd\r")
		d.wantFrame("[s] screen ●", "[o]")
		d.wantNoFrame("Flags:")
	})
	t.Run("enter applies its set to the running session, and esc does not", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.press("fm\x1b")
		d.wantStarts()
		d.press("fm\r")
		d.wantStarts("-ims")
	})
	t.Run("reset returns to the awake preset", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("sfmr\ro")
		d.wantStarts("-is")
	})
	t.Run("cancelling discards changes", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("fd\x1bo")
		d.wantStarts("-is")
	})
	t.Run("a start after enter uses the picked flags", func(t *testing.T) {
		d := newDriver(t, nil)
		d.start = autoStart
		d.press("fd\ro")
		d.wantStarts("-dis")
	})
}

func TestStatusTick(t *testing.T) {
	t.Run("re-detects the session every second", func(t *testing.T) {
		d := newDriver(t, session())
		d.send(tickMsg{})
		d.finishDetect(session(withFlags("-dis")))
		d.wantFrame("Mac and screen stay awake")
	})
	t.Run("discards a detect issued before a change", func(t *testing.T) {
		d := newDriver(t, session())
		d.send(tickMsg{})
		d.press("t90s\r")
		d.finishStart(startedAs(caffeinate.Spec{Flags: awake, Timeout: 90 * time.Second}), nil)
		d.finishDetect(nil)
		d.wantFrame("Remaining: 1m 30s")
	})
	t.Run("a detect that started before a key's change does not overwrite it", func(t *testing.T) {
		d := newDriver(t, session())
		d.start = autoStart
		d.send(tickMsg{})
		d.press("s")
		d.finishDetect(session())
		d.wantFrame("Mac and screen stay awake")
	})
	t.Run("issues no detect while a change runs", func(t *testing.T) {
		d := newDriver(t, session())
		d.press("t90s\r")
		d.send(tickMsg{})
		d.send(tickMsg{})
		if d.detects != 0 {
			t.Errorf("detects = %d", d.detects)
		}
	})
	t.Run("issues no detect without a session", func(t *testing.T) {
		d := newDriver(t, nil)
		d.send(tickMsg{})
		if d.detects != 0 {
			t.Errorf("detects = %d", d.detects)
		}
	})
}

func TestInitialFlags(t *testing.T) {
	tests := []struct {
		name     string
		initial  *caffeinate.Session
		defaults flags.Set
		want     string
	}{
		{"latte's running session", session(withFlags("-dis")), awake, "-dis"},
		{"another app's session", session(withFlags("-dis"), owned(caffeinate.Owner{Kind: caffeinate.OwnerUnknown})), awake, "-is"},
		{"no session", nil, awake, "-is"},
		{"no session with LATTE_FLAGS", nil, awake | flags.Set(flags.Display), "-dis"},
		{"latte's session with an unknown letter", session(withFlags("-x")), awake, "-is"},
	}
	for _, tt := range tests {
		if got := newModel(tt.initial, tt.defaults, func() time.Time { return testNow }).flags.String(); got != tt.want {
			t.Errorf("%s: flags = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestQuit(t *testing.T) {
	for _, keys := range []string{"q", "\x03", "t\x03", "f\x03", "w\x03"} {
		d := newDriver(t, nil)
		d.press(keys)
		if !d.m.quit {
			t.Errorf("%q did not quit", keys)
		}
	}
	d := newDriver(t, nil)
	d.press("tq")
	if d.m.quit {
		t.Error("q in the duration prompt quit")
	}
}
