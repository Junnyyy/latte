package caffeinate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Argv0 marks latte's own sessions. `pgrep -x caffeinate` still matches it,
// and `ps` shows it in both comm and args.
const Argv0 = "latte/caffeinate"

const launchdPID = 1

// ErrNotRunning is Kill's error when no caffeinate runs.
var ErrNotRunning = errors.New("no caffeinate running")

// Sessions is everything latte asks of the system.
type Sessions interface {
	// Detect finds the running session, preferring latte's own. It returns nil when none runs.
	Detect(ctx context.Context) *Session
	// Start spawns caffeinate for spec and returns the session it spawned.
	Start(ctx context.Context, spec Spec) (*Session, error)
	// Kill stops every caffeinate the user owns.
	Kill(ctx context.Context) error
	// Processes lists every running process.
	Processes(ctx context.Context) ([]Process, error)
}

// System runs ps, pgrep, pkill, and caffeinate by bare name through PATH,
// with LC_ALL=C so ps prints dates in the shape latte parses.
// The zero value is ready to use.
type System struct {
	// run and spawn replace the real commands in tests.
	run   func(ctx context.Context, name string, args ...string) (string, error)
	spawn func(argv0 string, args []string) (int, error)
}

var _ Sessions = System{}

func (s System) output(ctx context.Context, name string, args ...string) (string, error) {
	if s.run != nil {
		return s.run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return string(out), err
}

// spawnDetached starts caffeinate in its own session, so a terminal hangup
// can't kill it, and reaps it when it exits.
func (s System) spawnDetached(argv0 string, args []string) (int, error) {
	if s.spawn != nil {
		return s.spawn(argv0, args)
	}
	cmd := exec.Command("caffeinate", args...)
	cmd.Args[0] = argv0
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

func (s System) comm(ctx context.Context, pid int) string {
	out, err := s.output(ctx, "ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (s System) ownerOf(ctx context.Context, ppid int) Owner {
	if ppid == launchdPID {
		return Owner{Kind: OwnerUnknown}
	}
	if exe := s.comm(ctx, ppid); exe != "" {
		return Owner{Kind: OwnerApp, PID: ppid, Name: NameOf(exe)}
	}
	return Owner{Kind: OwnerUnknown}
}

var pidLine = regexp.MustCompile(`^\d+$`)

// find lists the running caffeinates and completes the one pick chooses.
func (s System) find(ctx context.Context, pick func([]psSession) (psSession, bool)) *Session {
	out, _ := s.output(ctx, "pgrep", "-x", "caffeinate")
	var pids []string
	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); pidLine.MatchString(line) {
			pids = append(pids, line)
		}
	}
	if len(pids) == 0 {
		return nil
	}

	out, _ = s.output(ctx, "ps", "-o", "pid=,ppid=,lstart=,args=", "-p", strings.Join(pids, ","))
	var sessions []psSession
	for line := range strings.SplitSeq(out, "\n") {
		if ps, ok := parsePsLine(line); ok {
			sessions = append(sessions, ps)
		}
	}
	ps, ok := pick(sessions)
	if !ok {
		return nil
	}

	session := ps.Session
	if !ps.ours {
		session.Owner = s.ownerOf(ctx, ps.ppid)
	}
	if ps.watchPID != 0 {
		name := "PID " + strconv.Itoa(ps.watchPID)
		if exe := s.comm(ctx, ps.watchPID); exe != "" {
			name = NameOf(exe)
		}
		session.Watching = &Target{PID: ps.watchPID, Name: name}
	}
	return &session
}

// Detect finds the running session. It prefers latte's own over the first PID
// pgrep lists, because PIDs wrap and a newer foreign session can sort first.
func (s System) Detect(ctx context.Context) *Session {
	return s.find(ctx, func(sessions []psSession) (psSession, bool) {
		for _, ps := range sessions {
			if ps.ours {
				return ps, true
			}
		}
		if len(sessions) == 0 {
			return psSession{}, false
		}
		return sessions[0], true
	})
}

// Start spawns caffeinate as Argv0 and returns the session with the PID it
// spawned. It fails when that PID is gone, as when -w names a process that has
// already exited. It never returns another session in its place.
func (s System) Start(ctx context.Context, spec Spec) (*Session, error) {
	pid, err := s.spawnDetached(Argv0, spec.Args())
	if err != nil {
		return nil, errors.New("Failed to spawn caffeinate")
	}

	// Let the process start before ps looks for it.
	time.Sleep(100 * time.Millisecond)

	session := s.find(ctx, func(sessions []psSession) (psSession, bool) {
		for _, ps := range sessions {
			if ps.PID == pid {
				return ps, true
			}
		}
		return psSession{}, false
	})
	if session == nil {
		return nil, errors.New("caffeinate exited as soon as it started")
	}
	return session, nil
}

// Kill stops every caffeinate the user owns, latte's or not.
func (s System) Kill(ctx context.Context) error {
	if _, err := s.output(ctx, "pkill", "-x", "caffeinate"); err != nil {
		return ErrNotRunning
	}
	return nil
}

// Processes lists every running process.
func (s System) Processes(ctx context.Context) ([]Process, error) {
	out, err := s.output(ctx, "ps", "-axo", "pid=,ppid=,comm=")
	if err != nil {
		return nil, err
	}
	return ParseProcesses(out), nil
}
