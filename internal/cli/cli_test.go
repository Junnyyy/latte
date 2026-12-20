package cli_test

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/cli"
)

type fakeSessions struct {
	running  *caffeinate.Session
	procs    []caffeinate.Process
	procsErr error
	startErr error
	started  []caffeinate.Spec
	killed   bool
}

func (f *fakeSessions) Detect(context.Context) *caffeinate.Session { return f.running }

func (f *fakeSessions) Start(_ context.Context, spec caffeinate.Spec) (*caffeinate.Session, error) {
	f.started = append(f.started, spec)
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.running = &caffeinate.Session{PID: 12345, Flags: spec.Flags.String(), Started: time.Now(), Timeout: spec.Timeout, Watching: spec.Watch}
	return f.running, nil
}

func (f *fakeSessions) Kill(context.Context) error {
	if f.running == nil {
		return caffeinate.ErrNotRunning
	}
	f.killed, f.running = true, nil
	return nil
}

func (f *fakeSessions) Processes(context.Context) ([]caffeinate.Process, error) {
	return f.procs, f.procsErr
}

type result struct {
	stdout, stderr string
	code           int
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func (r result) lines() []string {
	return strings.Split(strings.TrimSuffix(ansi.ReplaceAllString(r.stdout, ""), "\n"), "\n")
}

func run(f *fakeSessions, env cli.Env, args ...string) result {
	var stdout, stderr bytes.Buffer
	env.Stdout, env.Stderr, env.Sessions, env.Version = &stdout, &stderr, f, "0.4.1"
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	code := cli.Run(context.Background(), args, env)
	return result{stdout.String(), stderr.String(), code}
}

const t3 = 24976

var (
	t3Owner = caffeinate.Owner{Kind: caffeinate.OwnerApp, PID: t3, Name: "T3 Code"}
	cursor  = &caffeinate.Target{PID: 4242, Name: "Cursor"}
	table   = []caffeinate.Process{
		{PID: 1, PPID: 0, Exe: "/sbin/launchd"},
		{PID: 60100, PPID: 1, Exe: "/Applications/Cursor.app/Contents/MacOS/Cursor"},
		{PID: 60101, PPID: 60100, Exe: "/Applications/Cursor.app/Contents/Frameworks/Cursor Helper (Renderer).app/Contents/MacOS/Cursor Helper (Renderer)"},
	}
)

func session(flags string, opts ...func(*caffeinate.Session)) *caffeinate.Session {
	s := &caffeinate.Session{PID: 42, Flags: flags, Started: time.Now().Add(-5 * time.Minute)}
	for _, o := range opts {
		o(s)
	}
	return s
}

func ownedBy(o caffeinate.Owner) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Owner = o }
}
func timed(d time.Duration) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Timeout = d }
}
func watching(t *caffeinate.Target) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Watching = t }
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name    string
		running *caffeinate.Session
		want    []string
	}{
		{"none", nil, []string{"☕ No caffeinate running"}},
		{"a preset session by its summary", session("-dis"), []string{
			"☕ Active — Mac and screen stay awake", "   Running for: 5m", "   Duration: indefinite"}},
		{"the modes of a custom session", session("-dm", timed(30*time.Minute)), []string{
			"☕ Active — custom flags -dm (display, disk)", "   Running for: 5m", "   Remaining: 25m"}},
		{"what a watched session waits for", session("-is", watching(cursor)), []string{
			"☕ Active — Mac stays awake, screen can sleep", "   Running for: 5m", "   Until: Cursor exits (PID 4242)"}},
		{"both the watch and the time left", session("-is", watching(cursor), timed(2*time.Hour)), []string{
			"☕ Active — Mac stays awake, screen can sleep", "   Running for: 5m", "   Until: Cursor exits (PID 4242)", "   Remaining: 1h 55m"}},
		{"the app that started it", session("-i", ownedBy(t3Owner), watching(&caffeinate.Target{PID: t3, Name: "T3 Code"})), []string{
			"☕ Active — custom flags -i (idle)", "   Started by: T3 Code (PID 24976)", "   Running for: 5m", "   Until: T3 Code exits (PID 24976)"}},
		{"another app for an orphan", session("-dis", ownedBy(caffeinate.Owner{Kind: caffeinate.OwnerUnknown})), []string{
			"☕ Active — Mac and screen stay awake", "   Started by: another app", "   Running for: 5m", "   Duration: indefinite"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := run(&fakeSessions{running: tt.running}, cli.Env{}, "status")
			if r.code != 0 || !slices.Equal(r.lines(), tt.want) {
				t.Errorf("status = %d %q, want %q", r.code, r.lines(), tt.want)
			}
		})
	}
}

func TestStatusColors(t *testing.T) {
	r := run(&fakeSessions{running: session("-is", ownedBy(t3Owner))}, cli.Env{}, "status")
	want := "\x1b[1m☕\x1b[0m \x1b[32mActive\x1b[0m — Mac stays awake, screen can sleep\n" +
		"   Started by: T3 Code \x1b[2m(PID 24976)\x1b[0m\n" +
		"   Running for: 5m\n" +
		"   Duration: \x1b[2mindefinite\x1b[0m\n"
	if r.stdout != want {
		t.Errorf("status bytes = %q, want %q", r.stdout, want)
	}
}

func TestBareLatteOutsideATerminalShowsStatus(t *testing.T) {
	r := run(&fakeSessions{}, cli.Env{}, []string{}...)
	if r.code != 0 || r.stdout != "\x1b[1m☕\x1b[0m No caffeinate running\n" {
		t.Errorf("latte = %d %q", r.code, r.stdout)
	}
}

func TestDashboardIgnoresKeysFromAPipe(t *testing.T) {
	f := &fakeSessions{running: session("-is")}
	r := run(f, cli.Env{StderrTTY: true, Stdin: strings.NewReader("x")})
	if r.code != 0 || f.killed || len(f.started) != 0 {
		t.Errorf("printf x | latte = %d, killed=%v, started=%d; want 0 with the session untouched", r.code, f.killed, len(f.started))
	}
}

func TestOff(t *testing.T) {
	tests := []struct {
		name    string
		running *caffeinate.Session
		want    string
	}{
		{"names the app that started the session", session("-i", ownedBy(t3Owner)), "☕ Caffeinate stopped (started by T3 Code)"},
		{"says another app started an orphan", session("-is", ownedBy(caffeinate.Owner{Kind: caffeinate.OwnerUnknown})), "☕ Caffeinate stopped (started by another app)"},
		{"names no owner for latte's own session", session("-is"), "☕ Caffeinate stopped"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSessions{running: tt.running}
			r := run(f, cli.Env{}, "off")
			if !f.killed || r.code != 0 || !slices.Equal(r.lines(), []string{tt.want}) {
				t.Errorf("off = %d %q killed=%v, want %q", r.code, r.lines(), f.killed, tt.want)
			}
		})
	}
	r := run(&fakeSessions{}, cli.Env{}, "off")
	if r.stdout != "\x1b[1m☕\x1b[0m \x1b[2mNo caffeinate running\x1b[0m\n" {
		t.Errorf("off with none running = %q", r.stdout)
	}
}

func TestStart(t *testing.T) {
	const lid = "Closing the lid can still sleep your Mac."
	tests := []struct {
		name        string
		args        []string
		latteFlags  string
		running     *caffeinate.Session
		wantFlags   string
		wantTimeout time.Duration
		wantWatch   *caffeinate.Target
		want        []string
	}{
		{"on starts the awake preset and warns about the lid", []string{"on"}, "", nil, "-is", 0, nil,
			[]string{"☕ On — Mac stays awake, screen can sleep", lid}},
		{"--screen keeps the screen on", []string{"on", "--screen"}, "", nil, "-dis", 0, nil,
			[]string{"☕ On — Mac and screen stay awake", lid}},
		{"-d keeps the screen on", []string{"on", "-d"}, "", nil, "-dis", 0, nil,
			[]string{"☕ On — Mac and screen stay awake", lid}},
		{"custom flags name their modes and skip the lid note", []string{"on", "--flags", "md"}, "", nil, "-dm", 0, nil,
			[]string{"☕ On — custom flags -dm (display, disk)"}},
		{"--flags= takes its value after the sign", []string{"on", "--flags=-dm"}, "", nil, "-dm", 0, nil,
			[]string{"☕ On — custom flags -dm (display, disk)"}},
		{"a duration starts a timed preset session", []string{"30m"}, "", nil, "-is", 30 * time.Minute, nil,
			[]string{"☕ On for 30m — Mac stays awake, screen can sleep", lid}},
		{"a duration ignores case", []string{"30M"}, "", nil, "-is", 30 * time.Minute, nil,
			[]string{"☕ On for 30m — Mac stays awake, screen can sleep", lid}},
		{"--while stays awake until the app exits", []string{"on", "--while", "cursor"}, "", nil, "-is", 0, &caffeinate.Target{PID: 60100, Name: "Cursor"},
			[]string{"☕ On until Cursor exits — Mac stays awake, screen can sleep", lid}},
		{"a duration with --while ends at whichever comes first", []string{"2h", "--while", "60100"}, "", nil, "-is", 2 * time.Hour, &caffeinate.Target{PID: 60100, Name: "Cursor"},
			[]string{"☕ On for 2h or until Cursor exits — Mac stays awake, screen can sleep", lid}},
		{"LATTE_FLAGS adds to a preset", []string{"on"}, "-d", nil, "-dis", 0, nil,
			[]string{"☕ On — Mac and screen stay awake", lid}},
		{"LATTE_FLAGS adds to the screen preset", []string{"30m", "--screen"}, "-u", nil, "-disu", 30 * time.Minute, nil,
			[]string{"☕ On for 30m — custom flags -disu (display, idle, system (AC), user active)", lid}},
		{"--flags ignores LATTE_FLAGS", []string{"30m", "--flags", "dm"}, "-u", nil, "-dm", 30 * time.Minute, nil,
			[]string{"☕ On for 30m — custom flags -dm (display, disk)"}},
		{"names the app that started the session it replaces", []string{"on"}, "", session("-i", ownedBy(t3Owner), watching(&caffeinate.Target{PID: t3, Name: "T3 Code"})), "-is", 0, nil,
			[]string{"⚠ Caffeinate is already running (5m, until T3 Code exits), started by T3 Code", "☕ On — Mac stays awake, screen can sleep", lid}},
		{"says another app started an orphan it replaces", []string{"on"}, "", session("-is", ownedBy(caffeinate.Owner{Kind: caffeinate.OwnerUnknown})), "-is", 0, nil,
			[]string{"⚠ Caffeinate is already running (5m, indefinite), started by another app", "☕ On — Mac stays awake, screen can sleep", lid}},
		{"replacing its own session names no owner", []string{"on"}, "", session("-is"), "-is", 0, nil,
			[]string{"⚠ Caffeinate is already running (5m, indefinite)", "☕ On — Mac stays awake, screen can sleep", lid}},
		{"replacing a watched session names what it waited for", []string{"30m"}, "", session("-is", watching(&caffeinate.Target{PID: 60100, Name: "Cursor"}), timed(2*time.Hour)), "-is", 30 * time.Minute, nil,
			[]string{"⚠ Caffeinate is already running (5m, 2h or until Cursor exits)", "☕ On for 30m — Mac stays awake, screen can sleep", lid}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSessions{running: tt.running, procs: table}
			r := run(f, cli.Env{LatteFlags: tt.latteFlags, PID: 99999}, tt.args...)
			if r.code != 0 || r.stderr != "" || !slices.Equal(r.lines(), tt.want) {
				t.Fatalf("latte %q = %d %q %q, want %q", tt.args, r.code, r.lines(), r.stderr, tt.want)
			}
			if f.killed != (tt.running != nil) {
				t.Errorf("killed = %v with a session running = %v", f.killed, tt.running != nil)
			}
			if len(f.started) != 1 {
				t.Fatalf("started %d sessions", len(f.started))
			}
			spec := f.started[0]
			if spec.Flags.String() != tt.wantFlags || spec.Timeout != tt.wantTimeout ||
				(spec.Watch == nil) != (tt.wantWatch == nil) || (spec.Watch != nil && *spec.Watch != *tt.wantWatch) {
				t.Errorf("started %+v, want flags %s timeout %v watch %+v", spec, tt.wantFlags, tt.wantTimeout, tt.wantWatch)
			}
		})
	}
}

func TestStartAsksBeforeReplacingInATerminal(t *testing.T) {
	f := &fakeSessions{running: session("-is")}
	r := run(f, cli.Env{StdinTTY: true, Stdin: strings.NewReader("n")}, "on")
	want := "\x1b[33m⚠\x1b[0m Caffeinate is already running (5m, indefinite)\n" +
		"Kill existing and start a new session (indefinite)? (y/n) n\n" +
		"Cancelled.\n"
	if r.code != 0 || r.stdout != want || f.killed || len(f.started) != 0 {
		t.Errorf("declined prompt = %d %q killed=%v started=%d", r.code, r.stdout, f.killed, len(f.started))
	}

	f = &fakeSessions{running: session("-is")}
	r = run(f, cli.Env{StdinTTY: true, Stdin: strings.NewReader("Y")}, "45s")
	if !strings.Contains(r.stdout, "Kill existing and start a new session (45s)? (y/n) Y\n") || !f.killed || len(f.started) != 1 {
		t.Errorf("accepted prompt = %q killed=%v started=%d", r.stdout, f.killed, len(f.started))
	}
}

func TestStartWarnsAboutInvalidLatteFlags(t *testing.T) {
	f := &fakeSessions{}
	r := run(f, cli.Env{LatteFlags: "-dz"}, "on")
	if r.stderr != "latte: ignoring invalid characters in LATTE_FLAGS: z\n" || f.started[0].Flags.String() != "-dis" {
		t.Errorf("stderr %q, flags %s", r.stderr, f.started[0].Flags)
	}
}

func TestStartFailures(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		running    *caffeinate.Session
		procsErr   error
		startErr   error
		wantStderr string
	}{
		{"an app that isn't running", []string{"on", "--while", "zed"}, nil, nil, nil, "zed isn't running. Open it first, or pass its PID.\n"},
		{"a target that doesn't resolve leaves a session alone", []string{"on", "--while", "4242"}, session("-is"), nil, nil, "No process with PID 4242 is running.\n"},
		{"an empty --while after a duration", []string{"5s", "--while"}, nil, nil, nil, "--while needs an app name or PID, e.g. claude, cursor, 4242.\n"},
		{"a process list that fails", []string{"on", "--while", "cursor"}, nil, errors.New("ps"), nil, "Couldn't list running processes to find cursor.\n"},
		{"a zero duration", []string{"0m"}, nil, nil, nil, "Duration must be greater than zero\n"},
		{"a caffeinate that exits at once", []string{"on"}, nil, nil, errors.New("caffeinate exited as soon as it started"), "Error: caffeinate exited as soon as it started\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSessions{running: tt.running, procs: table, procsErr: tt.procsErr, startErr: tt.startErr}
			r := run(f, cli.Env{}, tt.args...)
			if r.code != 1 || r.stdout != "" || r.stderr != tt.wantStderr {
				t.Errorf("latte %q = %d %q %q, want stderr %q", tt.args, r.code, r.stdout, r.stderr, tt.wantStderr)
			}
			if f.killed || (tt.startErr == nil && len(f.started) != 0) {
				t.Errorf("killed=%v started=%d", f.killed, len(f.started))
			}
		})
	}
}

func TestGrammarErrors(t *testing.T) {
	const invalid = "Invalid subcommand for latte - use one of 'on', 'off', 'status'\n"
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"foo"}, invalid},
		{[]string{"--bogus"}, invalid},
		{[]string{"-d"}, invalid},
		{[]string{"30x"}, invalid},
		{[]string{""}, invalid},
		{[]string{"--completions"}, invalid},
		{[]string{"--completions", "foo"}, invalid},
		{[]string{"--wizard"}, invalid},
		{[]string{"on", "--bogus"}, "Received unknown argument: '--bogus'\n"},
		{[]string{"on", "--flags"}, "Received unknown argument: '--flags'\n"},
		{[]string{"on", "--while"}, "Received unknown argument: '--while'\n"},
		{[]string{"on", "--while="}, "Received unknown argument: '--while='\n"},
		{[]string{"on", "extra", "--bogus"}, "Received unknown argument: 'extra'\n"},
		{[]string{"on", "--bogus", "extra"}, "Received unknown argument: '--bogus'\n"},
		{[]string{"on", "--flags", "dm", "extra"}, "Received unknown argument: 'extra'\n"},
		{[]string{"on", "--flags", "dm", "--flags", "u"}, "Received unknown argument: '--flags'\n"},
		{[]string{"on", "-d", "-d"}, "Received unknown argument: '-d'\n"},
		{[]string{"on", "-dx"}, "Received unknown argument: '-dx'\n"},
		{[]string{"on", "on"}, "Received unknown argument: 'on'\n"},
		{[]string{"off", "extra"}, "Received unknown argument: 'extra'\n"},
		{[]string{"off", "-d"}, "Received unknown argument: '-d'\n"},
		{[]string{"status", "status"}, "Received unknown argument: 'status'\n"},
		{[]string{"on", "-d", "--flags", "d"}, "--screen and --flags can't be combined. Add d to --flags to keep the screen on.\n"},
		{[]string{"30m", "--flags=d", "-d"}, "--screen and --flags can't be combined. Add d to --flags to keep the screen on.\n"},
		{[]string{"on", "--flags", "iz"}, "Unknown flag letter \"z\" in --flags. Use any of d, i, m, s, u.\n"},
		{[]string{"on", "--flags", "--screen"}, "Unknown flag letter \"-\" in --flags. Use any of d, i, m, s, u.\n"},
		{[]string{"on", "--flags", ""}, "--flags needs at least one letter. Use any of d, i, m, s, u.\n"},
		{[]string{"5s", "--flags"}, "--flags needs at least one letter. Use any of d, i, m, s, u.\n"},
		{[]string{"30m", "--flags", "-"}, "--flags needs at least one letter. Use any of d, i, m, s, u.\n"},
		{[]string{"30m", "--bogus"}, "Unknown option --bogus. Use --flags for exact caffeinate flags.\n"},
		{[]string{"30m", "--screen", "-m"}, "Unknown option -m. Use --flags for exact caffeinate flags.\n"},
		{[]string{"30m", "--help"}, "Unknown option --help. Use --flags for exact caffeinate flags.\n"},
	}
	for _, tt := range tests {
		f := &fakeSessions{}
		r := run(f, cli.Env{}, tt.args...)
		if r.code != 1 || r.stdout != "" || r.stderr != tt.want || len(f.started) != 0 {
			t.Errorf("latte %q = %d %q %q, want %q", tt.args, r.code, r.stdout, r.stderr, tt.want)
		}
	}
}

func TestVersionHelpAndCompletions(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"--version", "extra"}, {"on", "--version"}, {"status", "--version"}, {"foo", "--version"}} {
		if r := run(&fakeSessions{}, cli.Env{}, args...); r.code != 0 || r.stdout != "0.4.1\n" {
			t.Errorf("latte %q = %d %q", args, r.code, r.stdout)
		}
	}

	root := run(&fakeSessions{}, cli.Env{}, "--help")
	for _, args := range [][]string{{"-h"}, {"--version", "--help"}, {"foo", "--help"}} {
		if r := run(&fakeSessions{}, cli.Env{}, args...); r.code != 0 || r.stdout != root.stdout {
			t.Errorf("latte %q did not print the root help", args)
		}
	}
	for _, want := range []string{"latte 0.4.1", "on", "off", "status", "--screen", "--flags", "--while", "--completions", "--version"} {
		if !strings.Contains(root.stdout, want) {
			t.Errorf("root help lacks %q", want)
		}
	}
	on := run(&fakeSessions{}, cli.Env{}, "on", "--help", "extra")
	if on.code != 0 || !strings.Contains(on.stdout, "latte on [options]") || !strings.Contains(on.stdout, "--while text") {
		t.Errorf("on help = %q", on.stdout)
	}

	for _, shell := range []string{"bash", "zsh", "fish", "sh"} {
		r := run(&fakeSessions{}, cli.Env{}, "--completions", shell)
		if r.code != 0 || !strings.Contains(r.stdout, "latte") || !strings.Contains(r.stdout, "while") {
			t.Errorf("--completions %s = %d %q", shell, r.code, r.stdout)
		}
	}
	if r := run(&fakeSessions{}, cli.Env{}, "status", "--completions", "bash"); !strings.Contains(r.stdout, "complete -F _latte") {
		t.Errorf("completions after a subcommand = %q", r.stdout)
	}
}

func TestBuiltinParsing(t *testing.T) {
	rootHelp := run(&fakeSessions{}, cli.Env{}, "--help").stdout
	onHelp := run(&fakeSessions{}, cli.Env{}, "on", "--help").stdout
	bash := run(&fakeSessions{}, cli.Env{}, "--completions", "bash").stdout
	const invalid = "Invalid subcommand for latte - use one of 'on', 'off', 'status'\n"
	tests := []struct {
		args   []string
		stdout string
		stderr string
	}{
		{[]string{"--help=1"}, rootHelp, ""},
		{[]string{"--help", "on"}, rootHelp, ""},
		{[]string{"--help", "on", "-h"}, onHelp, ""},
		{[]string{"--help", "ON", "-h"}, rootHelp, ""},
		{[]string{"--help=false", "--version=1"}, "0.4.1\n", ""},
		{[]string{"--help", "--completions=bash"}, bash, ""},
		{[]string{"--help", "--completions", "Bash"}, "", invalid},
		{[]string{"--not-an-option", "--version"}, "", invalid},
		{[]string{"on", "--flags", "-h"}, "", "Unknown flag letter \"h\" in --flags. Use any of d, i, m, s, u.\n"},
		{[]string{"on", "--while", "--version"}, "", "--version isn't running. Open it first, or pass its PID.\n"},
		{[]string{"on", "--", "--help"}, "", "Received unknown argument: '--help'\n"},
		{[]string{"1ſ"}, "", invalid},
	}
	for _, tt := range tests {
		f := &fakeSessions{}
		r := run(f, cli.Env{}, tt.args...)
		code := 0
		if tt.stderr != "" {
			code = 1
		}
		if r != (result{tt.stdout, tt.stderr, code}) || len(f.started) != 0 || f.killed {
			t.Errorf("latte %q = %+v, sessions started=%d, killed=%v", tt.args, r, len(f.started), f.killed)
		}
	}
}

func TestSeparators(t *testing.T) {
	tests := []struct {
		args       []string
		flags      string
		wantStderr string
	}{
		{[]string{"--", "on"}, "-is", ""},
		{[]string{"on", "--screen", "--"}, "-dis", ""},
		{[]string{"on", "--flags", "di", "--"}, "-di", ""},
		{[]string{"on", "--", "--"}, "-is", ""},
		{[]string{"--", "on", "--", "--"}, "", "Received unknown argument: '--'\n"},
		{[]string{"on", "--flags", "--"}, "", "Received unknown argument: '--flags'\n"},
		{[]string{"ON", "extra"}, "", "Received unknown argument: 'ON'\n"},
	}
	for _, tt := range tests {
		f := &fakeSessions{}
		r := run(f, cli.Env{}, tt.args...)
		if tt.flags != "" {
			if r.code != 0 || r.stderr != "" || len(f.started) != 1 || f.started[0].Flags.String() != tt.flags {
				t.Errorf("latte %q = %+v, started %+v, want flags %q", tt.args, r, f.started, tt.flags)
			}
		} else if r.code != 1 || r.stderr != tt.wantStderr || len(f.started) != 0 {
			t.Errorf("latte %q = %+v, started %+v, want stderr %q", tt.args, r, f.started, tt.wantStderr)
		}
	}
}
