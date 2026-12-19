package caffeinate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Target is a process a session stays awake for. Name is for people, e.g. "Claude Code".
type Target struct {
	PID  int
	Name string
}

// Process is one row of `ps -axo pid=,ppid=,comm=`. Exe is the executable path.
type Process struct {
	PID, PPID int
	Exe       string
}

var psTableRow = regexp.MustCompile(`^\s*(\d+)\s+(\d+)\s+(.+?)\s*$`)

// ParseProcesses reads `ps -axo pid=,ppid=,comm=`. An executable path may contain spaces.
func ParseProcesses(out string) []Process {
	var procs []Process
	for line := range strings.SplitSeq(out, "\n") {
		m := psTableRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pid, err1 := strconv.Atoi(m[1])
		ppid, err2 := strconv.Atoi(m[2])
		if err1 != nil || err2 != nil {
			continue
		}
		procs = append(procs, Process{PID: pid, PPID: ppid, Exe: m[3]})
	}
	return procs
}

func basename(exe string) string { return exe[strings.LastIndexByte(exe, '/')+1:] }

var bundleExecutable = regexp.MustCompile(`/([^/]+)\.app/Contents/MacOS/[^/]+$`)

type knownApp struct {
	queries []string
	name    string
	matches func(exe string) bool
}

var knownApps = []knownApp{
	// Case-sensitive, so the desktop app's `Claude` executable is not a Claude Code session.
	{[]string{"claude"}, "Claude Code", func(exe string) bool { return basename(exe) == "claude" }},
	{[]string{"claude-desktop"}, "Claude", func(exe string) bool {
		return strings.HasSuffix(exe, "/Claude.app/Contents/MacOS/Claude")
	}},
	{[]string{"code", "vscode"}, "VS Code", func(exe string) bool {
		return strings.Contains(exe, "/Visual Studio Code.app/Contents/MacOS/")
	}},
}

// genericMatcher matches an executable named query, or the main executable of
// <query>.app. Helper executables live in nested bundles under
// Contents/Frameworks, so they don't match.
func genericMatcher(query string) func(string) bool {
	name := strings.ToLower(query)
	bundlePath := "/" + name + ".app/contents/macos/"
	return func(exe string) bool {
		return strings.ToLower(basename(exe)) == name || strings.Contains(strings.ToLower(exe), bundlePath)
	}
}

// NameOf is the human name for an executable path, e.g. "Cursor" for
// /Applications/Cursor.app/Contents/MacOS/Cursor.
func NameOf(exe string) string {
	for _, app := range knownApps {
		if app.matches(exe) {
			return app.name
		}
	}
	if m := bundleExecutable.FindStringSubmatch(exe); m != nil {
		return m[1]
	}
	return basename(exe)
}

func ancestors(pid int, byPID map[int]Process) []int {
	var out []int
	seen := map[int]bool{pid: true}
	for p, ok := byPID[pid]; ok && !seen[p.PPID]; p, ok = byPID[p.PPID] {
		seen[p.PPID] = true
		out = append(out, p.PPID)
	}
	return out
}

var digits = regexp.MustCompile(`^\d+$`)

// ResolveTarget picks the process a --while query names. A PID names itself.
// An app name prefers the nearest match among self's ancestors, so running
// latte from inside a Claude Code session watches that session. Otherwise
// exactly one top-level match must remain. Its errors are messages for people.
func ResolveTarget(query string, procs []Process, self int) (Target, error) {
	byPID := make(map[int]Process, len(procs))
	for _, p := range procs {
		byPID[p.PID] = p
	}
	toTarget := func(p Process) Target { return Target{PID: p.PID, Name: NameOf(p.Exe)} }

	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return Target{}, errors.New("--while needs an app name or PID, e.g. claude, cursor, 4242.")
	}
	if digits.MatchString(trimmed) {
		pid, err := strconv.Atoi(trimmed)
		if p, ok := byPID[pid]; ok && err == nil {
			return toTarget(p), nil
		}
		return Target{}, fmt.Errorf("No process with PID %s is running.", trimmed)
	}

	matches, display := genericMatcher(trimmed), trimmed
	for _, app := range knownApps {
		if slices.Contains(app.queries, strings.ToLower(trimmed)) {
			matches, display = app.matches, app.name
			break
		}
	}

	var found []Process
	matched := map[int]bool{}
	for _, p := range procs {
		if p.PID != self && matches(p.Exe) {
			found = append(found, p)
			matched[p.PID] = true
		}
	}
	if len(found) == 0 {
		return Target{}, fmt.Errorf("%s isn't running. Open it first, or pass its PID.", display)
	}

	for _, pid := range ancestors(self, byPID) {
		if matched[pid] {
			return toTarget(byPID[pid]), nil
		}
	}

	var topLevel []Process
	for _, p := range found {
		if !slices.ContainsFunc(ancestors(p.PID, byPID), func(pid int) bool { return matched[pid] }) {
			topLevel = append(topLevel, p)
		}
	}
	if len(topLevel) == 1 {
		return toTarget(topLevel[0]), nil
	}

	lines := []string{fmt.Sprintf("Several %s processes are running:", display)}
	for _, p := range topLevel {
		lines = append(lines, fmt.Sprintf("  %d  %s", p.PID, p.Exe))
	}
	lines = append(lines, fmt.Sprintf("Run latte from inside the session you mean, or pass a PID, e.g. latte on --while %d.", topLevel[0].PID))
	return Target{}, errors.New(strings.Join(lines, "\n"))
}
