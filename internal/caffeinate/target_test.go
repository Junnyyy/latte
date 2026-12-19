package caffeinate_test

import (
	"strings"
	"testing"

	"github.com/Junnyyy/latte/internal/caffeinate"
)

const (
	claudeSession = "/Users/johnny/Library/Application Support/Claude/claude-code/2.1.309/5af865b9901c/claude.app/Contents/MacOS/claude"
	codex         = "/Applications/Codex.app/Contents/Resources/CodexCLI.app/Contents/MacOS/codex"

	latteInSession  = 58800
	latteInTerminal = 71001
)

var procs = caffeinate.ParseProcesses(`
    1     0 /sbin/launchd
51616     1 /Applications/Claude.app/Contents/MacOS/Claude
58157 51616 /Applications/Claude.app/Contents/Helpers/disclaimer
58158 58157 ` + claudeSession + `
58700 58158 /bin/zsh
58800 58700 /Users/johnny/.local/bin/latte
51877 51616 /Applications/Claude.app/Contents/Helpers/disclaimer
51878 51877 ` + claudeSession + `
49171     1 /Applications/Ghostty.app/Contents/MacOS/ghostty
49212 49171 ` + codex + `
49439 49171 ` + codex + `
60100     1 /Applications/Cursor.app/Contents/MacOS/Cursor
60101 60100 /Applications/Cursor.app/Contents/Frameworks/Cursor Helper (Renderer).app/Contents/MacOS/Cursor Helper (Renderer)
70000     1 /Applications/Zed.app/Contents/MacOS/zed
70001 70000 /Applications/Zed.app/Contents/MacOS/zed
71000     1 /bin/zsh
71001 71000 /Users/johnny/.local/bin/latte
`)

func TestParseProcesses(t *testing.T) {
	if len(procs) != 17 {
		t.Fatalf("got %d rows, want 17", len(procs))
	}
	want := caffeinate.Process{PID: 58158, PPID: 58157, Exe: claudeSession}
	if procs[3] != want {
		t.Errorf("row with spaces = %+v, want %+v", procs[3], want)
	}
	got := caffeinate.ParseProcesses("  1     0 /sbin/launchd\n60100     1 /Applications/Cursor.app/Contents/MacOS/Cursor\n")
	if len(got) != 2 || got[0] != (caffeinate.Process{PID: 1, PPID: 0, Exe: "/sbin/launchd"}) {
		t.Errorf("ParseProcesses = %+v", got)
	}
}

func TestResolveTarget(t *testing.T) {
	tests := []struct {
		name  string
		query string
		self  int
		want  caffeinate.Target
	}{
		{"a PID names that process", "60100", latteInTerminal, caffeinate.Target{PID: 60100, Name: "Cursor"}},
		{"a PID names a Claude Code session", "58158", latteInTerminal, caffeinate.Target{PID: 58158, Name: "Claude Code"}},
		{"claude inside a session picks that session", "claude", latteInSession, caffeinate.Target{PID: 58158, Name: "Claude Code"}},
		{"claude-desktop picks the desktop app", "claude-desktop", latteInSession, caffeinate.Target{PID: 51616, Name: "Claude"}},
		{"cursor ignores its helpers", "cursor", latteInTerminal, caffeinate.Target{PID: 60100, Name: "Cursor"}},
		{"app names ignore case", "Cursor", latteInTerminal, caffeinate.Target{PID: 60100, Name: "Cursor"}},
		{"a PID trims JavaScript whitespace", "\ufeff60100\u3000", latteInTerminal, caffeinate.Target{PID: 60100, Name: "Cursor"}},
		{"a match under another match collapses to the top one", "zed", latteInTerminal, caffeinate.Target{PID: 70000, Name: "Zed"}},
		{"latte never watches itself", "latte", latteInTerminal, caffeinate.Target{PID: 58800, Name: "latte"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := caffeinate.ResolveTarget(tt.query, procs, tt.self)
			if err != nil || got != tt.want {
				t.Errorf("ResolveTarget(%q) = %+v, %v; want %+v", tt.query, got, err, tt.want)
			}
		})
	}
}

func TestResolveTargetErrors(t *testing.T) {
	tests := []struct {
		query string
		want  string
	}{
		{"4242", "No process with PID 4242 is running."},
		{"vscode", "VS Code isn't running. Open it first, or pass its PID."},
		{"Xcode", "Xcode isn't running. Open it first, or pass its PID."},
		{" ", "--while needs an app name or PID, e.g. claude, cursor, 4242."},
		{"claude", strings.Join([]string{
			"Several Claude Code processes are running:",
			"  58158  " + claudeSession,
			"  51878  " + claudeSession,
			"Run latte from inside the session you mean, or pass a PID, e.g. latte on --while 58158.",
		}, "\n")},
	}
	for _, tt := range tests {
		_, err := caffeinate.ResolveTarget(tt.query, procs, latteInTerminal)
		if err == nil || err.Error() != tt.want {
			t.Errorf("ResolveTarget(%q) error = %v, want %q", tt.query, err, tt.want)
		}
	}

	_, err := caffeinate.ResolveTarget("codex", procs, latteInTerminal)
	msg := err.Error()
	if !strings.HasPrefix(msg, "Several codex processes are running:") ||
		!strings.Contains(msg, "  49212  "+codex) || !strings.Contains(msg, "  49439  "+codex) {
		t.Errorf("sibling codex processes: %q", msg)
	}
}

func TestNameOf(t *testing.T) {
	tests := map[string]string{
		"/Applications/Visual Studio Code.app/Contents/MacOS/Electron": "VS Code",
		"/Users/johnny/.local/bin/claude":                              "Claude Code",
		"/Applications/Zed.app/Contents/MacOS/zed":                     "Zed",
		"/bin/zsh": "zsh",
	}
	for exe, want := range tests {
		if got := caffeinate.NameOf(exe); got != want {
			t.Errorf("NameOf(%q) = %q, want %q", exe, got, want)
		}
	}
}
