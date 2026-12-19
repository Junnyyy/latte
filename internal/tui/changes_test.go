package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

var (
	testNow = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	awake   = flags.Awake.Flags
	screen  = flags.Screen.Flags
	cursor  = caffeinate.Target{PID: 123, Name: "Cursor"}
	slack   = caffeinate.Target{PID: 7, Name: "Slack"}
	t3      = caffeinate.Owner{Kind: caffeinate.OwnerApp, PID: 24976, Name: "T3 Code"}
)

// session is latte's indefinite "-is" session, started a minute before testNow.
func session(opts ...func(*caffeinate.Session)) *caffeinate.Session {
	s := &caffeinate.Session{PID: 42, Flags: "-is", Started: testNow.Add(-time.Minute)}
	for _, o := range opts {
		o(s)
	}
	return s
}

func withFlags(f string) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Flags = f }
}
func timedFor(d time.Duration) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Timeout = d }
}
func watchingT(t caffeinate.Target) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Watching = &t }
}
func owned(o caffeinate.Owner) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Owner = o }
}
func startedAt(at time.Time) func(*caffeinate.Session) {
	return func(s *caffeinate.Session) { s.Started = at }
}

// specString writes a spec as caffeinate arguments, e.g. "-is -w 123 -t 90".
func specString(p plan) string {
	switch p.kind {
	case planNothing:
		return "nothing"
	case planStop:
		return "stop"
	}
	return strings.Join(p.spec.Args(), " ")
}

func TestPlanChange(t *testing.T) {
	on, off, apply := change{kind: changeOn}, change{kind: changeOff}, change{kind: changeApply}
	timed90 := change{kind: changeTimed, timeout: 90 * time.Second}
	tests := []struct {
		name    string
		change  change
		running *caffeinate.Session
		flags   flags.Set
		want    string
	}{
		{"on with no session starts an indefinite one", on, nil, awake, "-is"},
		{"on over an indefinite session with the same flags does nothing", on, session(), awake, "nothing"},
		{"on reads the running flags in any order", on, session(withFlags("-si")), awake, "nothing"},
		{"on over an indefinite session with other flags restarts it", on, session(), screen, "-dis"},
		{"on over a timed session replaces it with an indefinite one", on, session(timedFor(30 * time.Minute)), awake, "-is"},
		{"on over a watched session replaces it with an indefinite one", on, session(watchingT(cursor)), awake, "-is"},
		{"timed with no session starts for that long", timed90, nil, awake, "-is -t 90"},
		{"timed replaces a running session", timed90, session(timedFor(90 * time.Second)), awake, "-is -t 90"},
		{"while replaces a session that watches the same process", change{kind: changeWhile, target: cursor}, session(watchingT(cursor)), awake, "-is -w 123"},
		{"off stops a running session", off, session(), awake, "stop"},
		{"off with no session does nothing", off, nil, awake, "nothing"},
		{"apply with no session does nothing", apply, nil, screen, "nothing"},
		{"apply over a session that has the flags does nothing", apply, session(), awake, "nothing"},
		{"apply restarts an indefinite session with the flags", apply, session(), screen, "-dis"},
		{"apply restarts a timed session with the seconds left", apply, session(timedFor(30 * time.Minute)), screen, "-dis -t 1740"},
		{"apply restarts a watched session on the same process", apply, session(watchingT(slack)), screen, "-dis -w 7"},
		{"apply keeps both the seconds left and the watched process", apply, session(timedFor(10*time.Minute), watchingT(slack)), screen, "-dis -w 7 -t 540"},
		{"apply does not restart a timed session with no time left", apply, session(timedFor(time.Minute)), screen, "nothing"},
		{"on over another app's session with the same flags starts latte's own", on, session(owned(t3)), awake, "-is"},
		{"off stops another app's session", off, session(owned(t3)), awake, "stop"},
		{"apply over another app's session does nothing", apply, session(owned(t3)), screen, "nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := specString(planChange(tt.change, tt.running, tt.flags, testNow)); got != tt.want {
				t.Errorf("planChange = %q, want %q", got, tt.want)
			}
		})
	}
}
