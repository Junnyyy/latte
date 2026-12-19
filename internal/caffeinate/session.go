// Package caffeinate finds, starts, and stops macOS caffeinate sessions.
package caffeinate

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Junnyyy/latte/internal/flags"
)

// OwnerKind says who started a session.
type OwnerKind uint8

const (
	OwnerLatte   OwnerKind = iota // latte started it
	OwnerApp                      // another process started it and is still its parent
	OwnerUnknown                  // another process started it and is gone
)

// Owner is who started a session. PID and Name are set only for OwnerApp.
type Owner struct {
	Kind OwnerKind
	PID  int
	Name string
}

// DisplayName names the owner for people. It reports false for latte itself.
func (o Owner) DisplayName() (string, bool) {
	switch o.Kind {
	case OwnerApp:
		return o.Name, true
	case OwnerUnknown:
		return "another app", true
	default:
		return "", false
	}
}

// Session is a running caffeinate process.
type Session struct {
	PID      int
	Flags    string        // as caffeinate got it, e.g. "-is"; "" when it got none
	Started  time.Time     // from ps lstart, to the second
	Timeout  time.Duration // 0 when caffeinate has no -t
	Watching *Target       // nil when caffeinate has no -w
	Owner    Owner
}

// Elapsed is the whole seconds the session has run at now, never negative.
func (s Session) Elapsed(now time.Time) time.Duration {
	return max(0, now.Sub(s.Started)).Truncate(time.Second)
}

// Remaining is the time left on a timed session at now, never negative.
// It reports false for a session without a timeout.
func (s Session) Remaining(now time.Time) (time.Duration, bool) {
	if s.Timeout == 0 {
		return 0, false
	}
	return max(0, s.Timeout-s.Elapsed(now)), true
}

// Spec is the session Start spawns.
type Spec struct {
	Flags   flags.Set
	Timeout time.Duration // 0 = no -t
	Watch   *Target       // nil = no -w
}

// Args are caffeinate's arguments for the spec, without argv0.
func (s Spec) Args() []string {
	var args []string
	if f := s.Flags.String(); f != "" {
		args = append(args, f)
	}
	if s.Watch != nil {
		args = append(args, "-w", strconv.Itoa(s.Watch.PID))
	}
	if s.Timeout > 0 {
		args = append(args, "-t", strconv.FormatInt(int64(s.Timeout/time.Second), 10))
	}
	return args
}

// psSession is one parsed row of `ps -o pid=,ppid=,lstart=,args=`.
type psSession struct {
	Session
	ppid     int
	ours     bool
	watchPID int // 0 = no -w
}

var (
	// e.g. "  42     1 Mon Apr  6 10:00:00 2026 latte/caffeinate -is -t 1800"
	psLine      = regexp.MustCompile(`^\s*(\d+)\s+(\d+)\s+(\S+\s+\S+\s+\d+\s+\d+:\d+:\d+\s+\d+)\s+(\S+)(.*)$`)
	psFlags     = regexp.MustCompile(`^\s+(-[dimsu]+)`)
	psTimeout   = regexp.MustCompile(`-t\s+(\d+)`)
	psWatch     = regexp.MustCompile(`-w\s+(\d+)`)
	lstartShape = "Mon Jan 2 15:04:05 2006"
)

func parsePsLine(line string) (psSession, bool) {
	m := psLine.FindStringSubmatch(line)
	if m == nil {
		return psSession{}, false
	}
	pid, _ := strconv.Atoi(m[1])
	ppid, _ := strconv.Atoi(m[2])
	started, err := time.ParseInLocation(lstartShape, strings.Join(strings.Fields(m[3]), " "), time.Local)
	if err != nil {
		return psSession{}, false
	}
	rest := m[5]
	s := psSession{
		Session: Session{PID: pid, Started: started},
		ppid:    ppid,
		ours:    m[4] == Argv0,
	}
	if f := psFlags.FindStringSubmatch(rest); f != nil {
		s.Flags = f[1]
	}
	if t := psTimeout.FindStringSubmatch(rest); t != nil {
		if secs, err := strconv.ParseInt(t[1], 10, 64); err == nil {
			s.Timeout = time.Duration(secs) * time.Second
		}
	}
	if w := psWatch.FindStringSubmatch(rest); w != nil {
		s.watchPID, _ = strconv.Atoi(w[1])
	}
	return s, true
}
