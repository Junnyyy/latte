package tui

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		in   string
		want []key
	}{
		{"o", []key{{kind: keyRune, r: 'o'}}},
		{"ab", []key{{kind: keyRune, r: 'a'}, {kind: keyRune, r: 'b'}}},
		{"é", []key{{kind: keyRune, r: 'é'}}},
		{"\r", []key{{kind: keyEnter}}},
		{"\x1b", []key{{kind: keyEscape}}},
		{"\x7f", []key{{kind: keyBackspace}}},
		{"\b", []key{{kind: keyBackspace}}},
		{"\x03", []key{{kind: keyCtrlC}}},
		{"\x1b[A", []key{{kind: keyOther}}},
		{"\x1b[1;5C", []key{{kind: keyOther}}},
		{"\x1bOP", []key{{kind: keyOther}}},
		{"\x1b\x1b[3~", []key{{kind: keyBackspace}}},
		{"\x1b[[A", []key{{kind: keyOther}}},
		{"\x1b[[A3", []key{{kind: keyOther}, {kind: keyRune, r: '3'}}},
		{"\x1b[113u", []key{{kind: keyRune, r: 'q'}}},
		{"\x1b[13u", []key{{kind: keyEnter}}},
		{"\x1b[27u", []key{{kind: keyEscape}}},
		{"\x1b[127u", []key{{kind: keyBackspace}}},
		{"\x1b[99;5u", []key{{kind: keyOther}}},
		{"\x1b[3;5u", []key{{kind: keyOther}}},
		{"\x1b[120;5u", []key{{kind: keyRune, r: 'x'}}},
		{"\x1b[97;2;65u", []key{{kind: keyRune, r: 'A'}}},
		{"\x1b[9u", []key{{kind: keyOther}}},
		{"\x1b[57399u", []key{{kind: keyOther}}},
		{"\x1b\x1b", []key{{kind: keyEscape}, {kind: keyEscape}}},
		{"\x1bo", []key{{kind: keyRune, r: 'o'}}},
		{"\x1bM", []key{{kind: keyRune, r: 'M'}}},
		{"\x1b.", []key{{kind: keyRune, r: '.'}}},
		{"\x1b ", []key{{kind: keyRune, r: ' '}}},
		{"\x1bé", []key{{kind: keyRune, r: 'é'}}},
		{"\x1b\x01", []key{{kind: keyOther}}},
		{"\x0f", []key{{kind: keyRune, r: 'o'}}},
		{"\x18", []key{{kind: keyRune, r: 'x'}}},
		{"\x01", []key{{kind: keyRune, r: 'a'}}},
		{"\x00", []key{{kind: keyRune, r: '`'}}},
		{"\x1c", []key{{kind: keyOther}}},
		{"\x1b[Ax", []key{{kind: keyOther}, {kind: keyRune, r: 'x'}}},
		{"\t", []key{{kind: keyOther}}},
		{"\n", []key{{kind: keyOther}}},
		{"\x1b[3~", []key{{kind: keyBackspace}}},
		{"\x1b[3;5~", []key{{kind: keyBackspace}}},
		{"\x1b[3$", []key{{kind: keyBackspace}}},
		{"\x1b[3^", []key{{kind: keyBackspace}}},
		{"\x1b[2~", []key{{kind: keyOther}}},
		{"\x1b[33~", []key{{kind: keyOther}}},
		{"\x1b\x7f", []key{{kind: keyBackspace}}},
		{"\x1b\b", []key{{kind: keyBackspace}}},
		{"\x1b\r", []key{{kind: keyEnter}}},
		{"\x1b[3~m", []key{{kind: keyBackspace}, {kind: keyRune, r: 'm'}}},
	}
	for _, tt := range tests {
		if got := decode([]byte(tt.in)); !slices.Equal(got, tt.want) {
			t.Errorf("decode(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestRendererRedrawsInPlaceLikeInk(t *testing.T) {
	var out bytes.Buffer
	r := &renderer{out: &out, width: func() int { return 100 }}
	first := " ☕ latte\n\n ○ Inactive — no caffeinate running\n\n [o] on"
	r.draw(first)
	if want := "\x1b[?2026h\x1b[?25l" + first + "\n\x1b[?2026l"; out.String() != want {
		t.Fatalf("first frame = %q, want %q", out.String(), want)
	}

	out.Reset()
	r.draw(first)
	if out.Len() != 0 {
		t.Errorf("an unchanged frame was written again: %q", out.String())
	}

	r.draw("next")
	want := "\x1b[?2026h" + strings.Repeat("\x1b[2K\x1b[1A", strings.Count(first, "\n")+1) + "\x1b[2K\x1b[G" + "next\n\x1b[?2026l"
	if out.String() != want {
		t.Errorf("redraw = %q, want %q", out.String(), want)
	}

	out.Reset()
	r.finish()
	if out.String() != "\x1b[?25h\x1b[?25h" {
		t.Errorf("finish = %q", out.String())
	}
}

func TestRowsOfCountsWrappedLines(t *testing.T) {
	tests := []struct {
		frame string
		width int
		want  int
	}{
		{"a\nb", 10, 2},
		{strings.Repeat("x", 10), 10, 1},
		{strings.Repeat("x", 11), 10, 2},
		{"\x1b[1m" + strings.Repeat("x", 10) + "\x1b[22m", 10, 1},
		{" ☕ latte", 9, 1},
		{" ☕ latte", 8, 2},
		{strings.Repeat("x", 500), 0, 1},
	}
	for _, tt := range tests {
		if got := rowsOf(tt.frame, tt.width); got != tt.want {
			t.Errorf("rowsOf(%q, %d) = %d, want %d", tt.frame, tt.width, got, tt.want)
		}
	}
}

func TestColorEnabled(t *testing.T) {
	tests := []struct {
		env       map[string]string
		stdoutTTY bool
		want      bool
	}{
		{map[string]string{}, true, false},
		{map[string]string{"TERM": "xterm-256color"}, true, true},
		{map[string]string{"TERM": "xterm"}, true, true},
		{map[string]string{"TERM": "wezterm"}, true, true},
		{map[string]string{"TERM": "dumb"}, true, false},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, true, true},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, true, true},
		{map[string]string{"COLORTERM": "truecolor"}, true, true},
		{map[string]string{"TERM": "xterm-256color", "FORCE_COLOR": "0"}, true, false},
		{map[string]string{"FORCE_COLOR": "1"}, true, true},
		{map[string]string{"FORCE_COLOR": " 2x"}, true, true},
		{map[string]string{"FORCE_COLOR": "-1"}, true, false},
		{map[string]string{"TERM": "dumb", "FORCE_COLOR": ""}, true, true},
		{map[string]string{"CI": "true"}, true, false},
		{map[string]string{"CI": "true", "GITHUB_ACTIONS": "true"}, true, true},
		{map[string]string{"TERM": "xterm", "TEAMCITY_VERSION": "8.1"}, true, false},
		{map[string]string{"TERM": "xterm", "TEAMCITY_VERSION": "2024.1"}, true, true},

		{map[string]string{"TERM": "xterm-256color"}, false, false},
		{map[string]string{"TERM": "xterm-256color", "FORCE_COLOR": "1"}, false, true},
		{map[string]string{"TERM": "xterm-256color", "FORCE_COLOR": "abc"}, false, true},
		{map[string]string{"FORCE_COLOR": "abc"}, false, false},
		{map[string]string{"TF_BUILD": "True", "AGENT_NAME": "a"}, false, true},
	}
	for _, tt := range tests {
		lookup := func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok }
		if got := colorEnabled(lookup, tt.stdoutTTY); got != tt.want {
			t.Errorf("colorEnabled(%v, stdoutTTY=%v) = %v, want %v", tt.env, tt.stdoutTTY, got, tt.want)
		}
	}
}

type recordingSessions struct {
	mu      sync.Mutex
	calls   []string
	running *caffeinate.Session
}

func (r *recordingSessions) log(call string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

func (r *recordingSessions) Detect(context.Context) *caffeinate.Session {
	r.log("detect")
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *recordingSessions) Start(_ context.Context, spec caffeinate.Spec) (*caffeinate.Session, error) {
	time.Sleep(50 * time.Millisecond)
	r.log("start " + strings.Join(spec.Args(), " "))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running = &caffeinate.Session{PID: 42, Flags: spec.Flags.String(), Started: time.Now()}
	return r.running, nil
}

func (r *recordingSessions) Kill(context.Context) error {
	r.log("kill")
	return nil
}

func (r *recordingSessions) Processes(context.Context) ([]caffeinate.Process, error) {
	r.log("processes")
	return nil, nil
}

func TestRunDrawsOnOutAndFinishesAStartBeforeQuitting(t *testing.T) {
	keys, typing := io.Pipe()
	var out bytes.Buffer
	sessions := &recordingSessions{}
	done := make(chan int)
	go func() {
		done <- Run(context.Background(), Options{In: keys, Out: &out, Sessions: sessions, Self: 1, Defaults: flags.Awake.Flags})
	}()

	typing.Write([]byte("o"))
	time.Sleep(10 * time.Millisecond)
	typing.Write([]byte("q"))
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after q")
	}
	typing.Close()

	sessions.mu.Lock()
	calls := slices.Clone(sessions.calls)
	sessions.mu.Unlock()
	if !slices.Equal(calls, []string{"kill", "start -is"}) {
		t.Errorf("calls = %q, want kill then start", calls)
	}
	o := out.String()
	if !strings.HasPrefix(o, "\x1b[?2026h\x1b[?25l ☕ latte") || !strings.HasSuffix(o, "\x1b[?25h") {
		t.Errorf("output = %q", o)
	}
	if !strings.Contains(o, "Inactive") {
		t.Errorf("no inactive frame in %q", o)
	}
}

type blockedKill struct {
	*recordingSessions
	killing, allow, started chan struct{}
}

func (s *blockedKill) Kill(context.Context) error {
	close(s.killing)
	<-s.allow
	return nil
}

func (s *blockedKill) Start(context.Context, caffeinate.Spec) (*caffeinate.Session, error) {
	close(s.started)
	return &caffeinate.Session{Flags: "-dis", Started: time.Now()}, nil
}

func TestRunFinishesARestartBeforeExitingOnASignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			keys, typing := io.Pipe()
			defer typing.Close()
			s := &blockedKill{&recordingSessions{}, make(chan struct{}), make(chan struct{}), make(chan struct{})}
			exit := make(chan int, 1)
			initial := &caffeinate.Session{PID: 42, Flags: "-is", Owner: caffeinate.Owner{Kind: caffeinate.OwnerLatte}, Started: time.Now()}
			go func() {
				exit <- Run(context.Background(), Options{In: keys, Out: io.Discard, Sessions: s, Initial: initial, Defaults: flags.Awake.Flags})
			}()
			typing.Write([]byte("s"))
			<-s.killing
			check := func(err error) {
				if err != nil {
					close(s.allow)
					t.Fatal(err)
				}
			}
			check(syscall.Kill(os.Getpid(), sig))
			select {
			case code := <-exit:
				close(s.allow)
				t.Fatalf("Run returned %d on %s with the session stopped and not restarted", code, sig)
			case <-time.After(150 * time.Millisecond):
			}
			close(s.allow)
			<-s.started
			if code := <-exit; code != 128+int(sig) {
				t.Errorf("exit code %d, want %d", code, 128+int(sig))
			}
		})
	}
}

type firstWrite struct {
	once sync.Once
	done chan struct{}
}

func (w *firstWrite) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.done) })
	return len(p), nil
}

func TestRunExitsAtOnceOnASignalWhileWaitingToQuit(t *testing.T) {
	keys, typing := io.Pipe()
	defer typing.Close()
	s := &blockedKill{&recordingSessions{}, make(chan struct{}), make(chan struct{}), make(chan struct{})}
	defer close(s.allow)
	exit := make(chan int, 1)
	initial := &caffeinate.Session{PID: 42, Flags: "-is", Started: time.Now()}
	go func() {
		exit <- Run(context.Background(), Options{In: keys, Out: io.Discard, Sessions: s, Initial: initial, Defaults: flags.Awake.Flags})
	}()
	typing.Write([]byte("s"))
	<-s.killing
	typing.Write([]byte("q"))
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exit:
		if code != 143 {
			t.Errorf("exit code %d, want 143", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run ignored SIGTERM while it waited for a stuck stop")
	}
}

func TestRunExitsOnOtherSignals(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGALRM} {
		t.Run(sig.String(), func(t *testing.T) {
			keys, typing := io.Pipe()
			defer typing.Close()
			drawn := &firstWrite{done: make(chan struct{})}
			exit := make(chan int, 1)
			go func() {
				exit <- Run(context.Background(), Options{In: keys, Out: drawn, Sessions: &recordingSessions{}, Defaults: flags.Awake.Flags})
			}()
			<-drawn.done
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case code := <-exit:
				if code != 128+int(sig) {
					t.Errorf("exit code %d, want %d", code, 128+int(sig))
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("Run kept running after %s", sig)
			}
		})
	}
}

func TestRunQuitsWhenInputEnds(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), Options{In: strings.NewReader(""), Out: &out, Sessions: &recordingSessions{}, Defaults: flags.Awake.Flags})
	if code != 0 || !strings.HasSuffix(out.String(), "\x1b[?25h\x1b[?25h") {
		t.Errorf("Run = %d, %q", code, out.String())
	}
}
