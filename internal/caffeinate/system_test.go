package caffeinate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/flags"
)

type fakeCaffeinate struct {
	pid, ppid int
	lstart    string
	args      string
}

// machine fakes the commands System runs. Its caffeinates answer pgrep and ps,
// comm answers `ps -o comm=`, and a spawn adds PID 12345 unless exitsAtOnce.
type machine struct {
	live        []fakeCaffeinate
	comm        map[int]string
	exitsAtOnce bool
	killed      bool
	spawned     []string // argv0 first
	commands    []string
}

func (m *machine) system() System {
	return System{
		run: func(_ context.Context, name string, args ...string) (string, error) {
			command := strings.Join(append([]string{name}, args...), " ")
			m.commands = append(m.commands, command)
			switch {
			case command == "pgrep -x caffeinate":
				var b strings.Builder
				for _, c := range m.live {
					fmt.Fprintf(&b, "%d\n", c.pid)
				}
				if b.Len() == 0 {
					return "", errors.New("exit status 1")
				}
				return b.String(), nil
			case command == "pkill -x caffeinate":
				if len(m.live) == 0 {
					return "", errors.New("exit status 1")
				}
				m.killed, m.live = true, nil
				return "", nil
			case strings.HasPrefix(command, "ps -o pid=,ppid=,lstart=,args= -p "):
				var b strings.Builder
				for p := range strings.SplitSeq(args[len(args)-1], ",") {
					for _, c := range m.live {
						if strconv.Itoa(c.pid) == p {
							fmt.Fprintf(&b, "%d %d %s %s\n", c.pid, c.ppid, c.lstart, c.args)
						}
					}
				}
				return b.String(), nil
			case strings.HasPrefix(command, "ps -o comm= -p "):
				pid, _ := strconv.Atoi(args[len(args)-1])
				if exe, ok := m.comm[pid]; ok {
					return exe + "\n", nil
				}
				return "", errors.New("exit status 1")
			case command == "ps -axo pid=,ppid=,comm=":
				return "  1     0 /sbin/launchd\n60100     1 /Applications/Cursor.app/Contents/MacOS/Cursor\n", nil
			}
			return "", fmt.Errorf("unexpected command %q", command)
		},
		spawn: func(argv0 string, args []string) (int, error) {
			m.spawned = append([]string{argv0}, args...)
			if !m.exitsAtOnce {
				m.live = append(m.live, fakeCaffeinate{12345, 1, "Mon Apr  6 10:00:00 2026", strings.Join(m.spawned, " ")})
			}
			return 12345, nil
		},
	}
}

const t3Code = "/Applications/T3 Code.app/Contents/MacOS/T3 Code"

func local(s string) time.Time {
	t, err := time.ParseInLocation(lstartShape, s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDetect(t *testing.T) {
	cursor := &Target{PID: 4242, Name: "Cursor"}
	tests := []struct {
		name string
		live []fakeCaffeinate
		comm map[int]string
		want *Session
	}{
		{"none running", nil, nil, nil},
		{
			"an indefinite session",
			[]fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "caffeinate -imsu"}}, nil,
			&Session{PID: 42, Flags: "-imsu", Started: local("Mon Apr 6 10:00:00 2026"), Owner: Owner{Kind: OwnerUnknown}},
		},
		{
			"a timed session",
			[]fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "caffeinate -imsu -t 1800"}}, nil,
			&Session{PID: 42, Flags: "-imsu", Started: local("Mon Apr 6 10:00:00 2026"), Timeout: 30 * time.Minute, Owner: Owner{Kind: OwnerUnknown}},
		},
		{
			"no mode flags",
			[]fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "caffeinate -t 1800"}}, nil,
			&Session{PID: 42, Started: local("Mon Apr 6 10:00:00 2026"), Timeout: 30 * time.Minute, Owner: Owner{Kind: OwnerUnknown}},
		},
		{
			"names the watched process from its executable",
			[]fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "latte/caffeinate -is -w 4242"}},
			map[int]string{4242: "/Applications/Cursor.app/Contents/MacOS/Cursor"},
			&Session{PID: 42, Flags: "-is", Started: local("Mon Apr 6 10:00:00 2026"), Watching: cursor},
		},
		{
			"falls back to the PID when the watched process can't be looked up",
			[]fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "latte/caffeinate -is -w 4242 -t 600"}}, nil,
			&Session{PID: 42, Flags: "-is", Started: local("Mon Apr 6 10:00:00 2026"), Timeout: 10 * time.Minute, Watching: &Target{PID: 4242, Name: "PID 4242"}},
		},
		{
			"prefers latte's session when another app's is listed first",
			[]fakeCaffeinate{
				{57131, 24976, "Sun Nov 29 22:18:00 2026", "caffeinate -i -w 24976"},
				{88991, 20325, "Sun Nov 29 15:00:00 2026", "latte/caffeinate -dis -w 24976"},
			},
			map[int]string{24976: t3Code},
			&Session{PID: 88991, Flags: "-dis", Started: local("Sun Nov 29 15:00:00 2026"), Watching: &Target{PID: 24976, Name: "T3 Code"}},
		},
		{
			"names the app that started a session latte did not",
			[]fakeCaffeinate{{57131, 24976, "Sun Nov 29 22:18:00 2026", "caffeinate -i -w 24976"}},
			map[int]string{24976: t3Code},
			&Session{PID: 57131, Flags: "-i", Started: local("Sun Nov 29 22:18:00 2026"),
				Watching: &Target{PID: 24976, Name: "T3 Code"}, Owner: Owner{Kind: OwnerApp, PID: 24976, Name: "T3 Code"}},
		},
		{
			"a parent that can't be looked up leaves the owner unknown",
			[]fakeCaffeinate{{42, 500, "Mon Apr  6 10:00:00 2026", "caffeinate -is"}}, nil,
			&Session{PID: 42, Flags: "-is", Started: local("Mon Apr 6 10:00:00 2026"), Owner: Owner{Kind: OwnerUnknown}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &machine{live: tt.live, comm: tt.comm}
			got := m.system().Detect(context.Background())
			if !sameSession(got, tt.want) {
				t.Errorf("Detect = %+v, want %+v", deref(got), deref(tt.want))
			}
		})
	}
}

func TestDetectReadsRightAlignedPS(t *testing.T) {
	ps, ok := parsePsLine("  42     1 Mon Apr  6 10:00:00 2026 latte/caffeinate -is -t 1800")
	want := psSession{Session: Session{PID: 42, Flags: "-is", Started: local("Mon Apr 6 10:00:00 2026"), Timeout: 30 * time.Minute}, ppid: 1, ours: true}
	if !ok || !sameSession(&ps.Session, &want.Session) || ps.ppid != 1 || !ps.ours {
		t.Errorf("parsePsLine = %+v, %v", ps, ok)
	}
}

func TestStart(t *testing.T) {
	t3 := fakeCaffeinate{57131, 24976, "Sun Nov 29 22:18:00 2026", "caffeinate -i -w 24976"}
	tests := []struct {
		name        string
		spec        Spec
		live        []fakeCaffeinate
		wantSpawned []string
		wantFlags   string
		wantTimeout time.Duration
	}{
		{"indefinite has no -t", Spec{Flags: flags.Awake.Flags}, nil, []string{Argv0, "-is"}, "-is", 0},
		{"timed adds -t", Spec{Flags: flags.Awake.Flags, Timeout: 30 * time.Minute}, nil, []string{Argv0, "-is", "-t", "1800"}, "-is", 30 * time.Minute},
		{"watched puts -w before -t", Spec{Flags: flags.Awake.Flags, Timeout: 10 * time.Minute, Watch: &Target{4242, "Cursor"}}, nil,
			[]string{Argv0, "-is", "-w", "4242", "-t", "600"}, "-is", 10 * time.Minute},
		{"custom flags", Spec{Flags: flags.Set(flags.Display | flags.Idle | flags.Disk | flags.System | flags.User)}, nil, []string{Argv0, "-dimsu"}, "-dimsu", 0},
		{"no flags", Spec{}, nil, []string{Argv0}, "", 0},
		{"returns its own session, not another app's listed first", Spec{Flags: flags.Set(flags.Display)}, []fakeCaffeinate{t3}, []string{Argv0, "-d"}, "-d", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &machine{live: tt.live, comm: map[int]string{24976: t3Code, 4242: "/Applications/Cursor.app/Contents/MacOS/Cursor"}}
			got, err := m.system().Start(context.Background(), tt.spec)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(m.spawned, tt.wantSpawned) {
				t.Errorf("spawned %q, want %q", m.spawned, tt.wantSpawned)
			}
			if got.PID != 12345 || got.Flags != tt.wantFlags || got.Timeout != tt.wantTimeout || got.Owner.Kind != OwnerLatte {
				t.Errorf("Start = %+v", *got)
			}
			if tt.spec.Watch != nil && (got.Watching == nil || got.Watching.PID != tt.spec.Watch.PID) {
				t.Errorf("Start watching = %+v, want PID %d", got.Watching, tt.spec.Watch.PID)
			}
			if m.killed {
				t.Error("Start ran pkill")
			}
		})
	}
}

func TestStartFailsWhenItsCaffeinateExitsAtOnce(t *testing.T) {
	m := &machine{
		live:        []fakeCaffeinate{{57131, 24976, "Sun Nov 29 22:18:00 2026", "caffeinate -i -w 24976"}},
		comm:        map[int]string{24976: t3Code},
		exitsAtOnce: true,
	}
	got, err := m.system().Start(context.Background(), Spec{Flags: flags.Set(flags.Display), Watch: &Target{8171, "sleep"}})
	if err == nil || err.Error() != "caffeinate exited as soon as it started" || got != nil {
		t.Errorf("Start = %+v, %v; want the exited error", got, err)
	}
}

func TestKill(t *testing.T) {
	m := &machine{live: []fakeCaffeinate{{42, 1, "Mon Apr  6 10:00:00 2026", "caffeinate -is"}}}
	if err := m.system().Kill(context.Background()); err != nil || !m.killed {
		t.Errorf("Kill = %v, killed %v", err, m.killed)
	}
	if !slices.Contains(m.commands, "pkill -x caffeinate") {
		t.Errorf("commands %q", m.commands)
	}
	if err := (&machine{}).system().Kill(context.Background()); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Kill with none running = %v", err)
	}
}

func TestProcesses(t *testing.T) {
	got, err := (&machine{}).system().Processes(context.Background())
	want := []Process{{1, 0, "/sbin/launchd"}, {60100, 1, "/Applications/Cursor.app/Contents/MacOS/Cursor"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Processes = %+v, %v", got, err)
	}
}

func TestElapsedAndRemaining(t *testing.T) {
	now := local("Mon Apr 6 10:00:00 2026")
	s := Session{Started: now.Add(-90*time.Second - 500*time.Millisecond), Timeout: 2 * time.Minute}
	if got := s.Elapsed(now); got != 90*time.Second {
		t.Errorf("Elapsed = %v", got)
	}
	if got, ok := s.Remaining(now); !ok || got != 30*time.Second {
		t.Errorf("Remaining = %v, %v", got, ok)
	}
	if got, _ := s.Remaining(now.Add(time.Hour)); got != 0 {
		t.Errorf("Remaining past the end = %v", got)
	}
	if got := s.Elapsed(now.Add(-time.Hour)); got != 0 {
		t.Errorf("Elapsed before the start = %v", got)
	}
	if _, ok := (Session{}).Remaining(now); ok {
		t.Error("an untimed session has time left")
	}
}

func sameSession(a, b *Session) bool { return reflect.DeepEqual(a, b) }

func deref(s *Session) any {
	if s == nil {
		return nil
	}
	return *s
}

// Under a French or Japanese locale, ps prints lstart as "dim. 29 nov. 22:55:57 2026".
// System runs every command with LC_ALL=C, so the real ps output still parses.
func TestSystemReadsPSInAnyLocale(t *testing.T) {
	for _, locale := range []string{"fr_FR.UTF-8", "ja_JP.UTF-8"} {
		t.Run(locale, func(t *testing.T) {
			t.Setenv("LC_ALL", locale)
			t.Setenv("LANG", locale)
			out, err := System{}.output(t.Context(), "ps", "-o", "pid=,ppid=,lstart=,args=", "-p", strconv.Itoa(os.Getpid()))
			if err != nil {
				t.Fatal(err)
			}
			s, ok := parsePsLine(strings.TrimSpace(out))
			if !ok || s.PID != os.Getpid() || time.Since(s.Started) > time.Hour {
				t.Fatalf("ps under %s printed %q, parsed as %+v, %v", locale, out, s, ok)
			}
		})
	}
}
