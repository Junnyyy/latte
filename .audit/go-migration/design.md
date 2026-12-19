# latte in Go: design sketch

Goal: rebuild latte in Go with the same user-visible behavior, faster, with the
lowest supply-chain risk we can reach, using current Go practice. The old TS
code is a behavior reference only. Its structure (Effect services, layers,
React components) is not carried over.

"0.4.1" in this document means the Bun build of `main` at 728bcff, the commit
this branch starts from. It reports version 0.4.1 but has 17 commits after the
v0.4.1 tag, such as showing which app started a session. The goldens and the
benchmark use that build.

## Dependency stance

- The module requires nothing. `go.mod` has no `require` line, and
  `go list -m all` prints only `github.com/Junnyyy/latte`.
- Terminal raw mode uses `syscall.Syscall(SYS_IOCTL, fd, TIOCGETA|TIOCSETA, &termios)`.
  A prototype proved it on macOS 27 with Go 1.27.5: Ctrl-C arrives as `0x03`
  and arrow keys as `ESC [ A`. This replaces `golang.org/x/term`.
- No CLI framework. Hand parsing reproduces @effect/cli's observable grammar,
  recorded in the parity goldens.
- Dev tools (govulncheck) live in a separate `tools/go.mod`, so they never
  enter the shipped module graph.
- latte still runs `ps`, `pgrep`, and `pkill` by bare name with `LC_ALL=C`.
  This keeps parsing identical to 0.4.1 and keeps the verify skill's PATH
  shims working. Go's startup removes most of Bun's cost on its own.

## Layout

```
main.go                     package main: //go:embed VERSION, os.Exit(cli.Run(...))
VERSION                     "0.4.1\n", bumped by scripts/release.sh
go.mod                      module github.com/Junnyyy/latte, go 1.27, no requires
internal/flags/             caffeinate flag letters, presets, descriptions
internal/caffeinate/        session model, ps parsing, detect/start/kill, watch targets, durations
internal/term/              isatty, raw mode, (tests: pty)
internal/cli/               argv grammar, on/off/status/duration commands, y/n prompt, help, completions
internal/tui/               dashboard: state machine, queue, view, input decoder, inline renderer
e2e/                        parity harness: fake caffeinate, pgrep/pkill shims, pty driver, goldens
tools/go.mod                govulncheck, pinned by go.sum
```

## Data shapes

```go
// internal/flags
type Flag uint8                  // one bit per letter, in letter order d,i,m,s,u
const (Display Flag = 1 << iota; Idle; Disk; System; User)
type Set uint8                   // bitmask; iteration in bit order gives sorted letters
func Parse(s string) (Set, bool) // strips one leading '-', false on any unknown letter
func (s Set) String() string     // "-dis", "" when empty
func (s Set) Has(Flag) bool
func (s Set) Toggle(Flag) Set
func FromEnv(v string) (Set, []rune) // LATTE_FLAGS: drop '-' and whitespace, return ignored runes
func Describe(flagString string) string
var Awake, Screen = Preset{...}   // {Flags Set, Summary string}
const LidNote = "Closing the lid can still sleep your Mac."

// internal/caffeinate
type Target struct{ PID int; Name string }       // a process a session waits for
type OwnerKind uint8                             // OwnerLatte, OwnerApp, OwnerUnknown
type Owner struct{ Kind OwnerKind; PID int; Name string } // PID/Name only for OwnerApp
func (o Owner) DisplayName() (string, bool)      // "", false for latte; "another app" for unknown
type Session struct {
    PID     int
    Flags   string        // as caffeinate got it, e.g. "-is"; may hold letters latte doesn't know
    Started time.Time     // from ps lstart, second precision
    Timeout time.Duration // 0 = no -t
    Watching *Target      // nil = no -w
    Owner   Owner
}
func (s Session) Elapsed(now time.Time) time.Duration   // floor to seconds, >= 0
func (s Session) Remaining(now time.Time) (time.Duration, bool)
type Spec struct{ Flags flags.Set; Timeout time.Duration; Watch *Target }
type Process struct{ PID, PPID int; Exe string }

func Detect(ctx) (*Session, error)               // nil, nil when none; prefers argv0 latte/caffeinate
func Start(ctx, Spec) (*Session, error)          // spawn argv0 "latte/caffeinate", Setsid, reap with Wait in a goroutine
func Kill(ctx) error                             // ErrNotRunning when pkill finds none
func Processes(ctx) ([]Process, error)
func ResolveTarget(query string, procs []Process, self int) (Target, error) // pure; *TargetError
func NameOf(exe string) string
func ParseDuration(s string) (time.Duration, error) // *DurationError
func FormatDuration(time.Duration) string
func DescribeEnd(timeout time.Duration, watching *Target) (string, bool)
```

Parsing (`ps` line, `ps` table, durations, targets) is pure and unit tested.
The shell that runs commands is thin.

## CLI

`cli.Run(args []string, env Env) int` where Env holds stdin/stdout/stderr, the
TTY answers, `LATTE_FLAGS`, and the version. Each command returns an exit code.
Error kinds that print without the `Error: ` prefix (duration, target,
selection, usage) are one error type; everything else gets the prefix, as in
0.4.1.

Grammar (matches 0.4.1, see goldens):

- `latte` → TUI when stderr is a TTY, else `status`.
- `latte <n>(s|m|h) [opts]` → timed start; raw option loop from `parseStartArgs`.
- `latte on [-d|--screen] [--flags X] [--while X]`, `latte off`, `latte status`.
- `--version`, `-h`/`--help`, `--completions bash|zsh|fish|sh`.
- Unknown subcommand, unknown option, missing value: same messages as 0.4.1, exit 1.

## TUI

One goroutine owns all state. Inputs arrive on channels: decoded keys,
a 1 s ticker, and results from I/O goroutines. After each event the loop
renders a frame. No locks.

```go
type mode uint8 // idle, timed, while, picker
type model struct {
    session  *observed   // {Session, At time.Time}; nil = inactive
    flags    flags.Set
    err      string
    mode     mode
    prompt   prompt      // value, refusal, pending ticket id
    draft    flags.Set   // picker
    queue    []slot      // FIFO of submitted changes; head runs when resolved
    running  bool
    version  int         // bumps on every session write; stale polls are dropped
}
```

The queue keeps 0.4.1's semantics: a `while` request resolves its target
asynchronously before it can run, one change runs at a time, a failure drops
every waiting change, Esc cancels a pending prompt submission that has not
started, and a flag change enqueues an `apply`. `planChange` stays a pure
function from (change, session, flags, now) to start/stop/nothing.

Rendering mimics Ink's inline mode on stderr: hide the cursor, redraw the
frame in place on each change, leave the last frame on exit, show the cursor.
The view is a pure `func view(model) string`, so tests assert frame text.

## Deliberate differences from 0.4.1

1. Help text is latte's own, not @effect/cli's. It lists the same commands and options.
2. `--wizard` and `--log-level` are gone. They were @effect/cli features latte never used.
3. `caffeinate` starts in its own session (setsid), so a terminal hangup can no longer kill a session started from the TUI.
4. `--version` prints one trailing newline, not two.
5. Framework error messages end with one newline, not a blank line.
6. Shell completion scripts are latte's own. They complete the same commands and options. The Bash and Zsh scripts also complete `on`'s options after a duration such as `30m`, which 0.4.1's scripts did not. The Fish script, like 0.4.1's, completes them only after `on`.
7. `latte on` honors an option name in any case. 0.4.1 accepted `--FLAGS dims`, `--SCREEN`, `-D`, and `--While app` but dropped their values, which broke the README's promise that latte never ignores an option. The parity suite checks each against its lowercase twin's golden. Accepted by the parent agent after the goldens showed the drop.
8. The dashboard reads keys one at a time, so pasted text such as `30m` reaches a prompt. Ink passed a paste as one input, which the prompt ignored.
9. The dashboard quits cleanly when its input ends. Without a terminal on stdin, as in `printf x | latte`, it draws one frame, reads no keys, and exits 0. 0.4.1 crashed in both cases, because Ink can't set raw mode on a closed stdin or a pipe.
10. Quitting the dashboard, by `q`, Ctrl-C, closed input, or a signal, waits for a start or stop already running, so latte never leaves a session stopped but not restarted. A second signal during that wait exits at once. Changes still queued are dropped, as in 0.4.1. After SIGHUP, SIGINT, or SIGTERM, latte restores the terminal and dies by the signal, as 0.4.1 did.

11. A duration over 2562047h (about 292 years) is invalid, because Go's `time.Duration` holds at most that much. 0.4.1 passed it to caffeinate as `-t 3599999996400` or, past 2^53 seconds, as `-t 3.6e+23`. An invalid duration fails before `--while` is resolved, as every invalid duration did in 0.4.1.

12. After SIGQUIT, SIGUSR1, SIGUSR2, or SIGALRM, the dashboard restores the terminal and exits with status 128 plus the signal number. 0.4.1 died by the signal. A shell shows the same `$?` for both. The Go runtime keeps its own handler for these four signals, so latte can't die by them without cgo.

13. The dashboard draws each line at its full width and lets the terminal wrap it. Ink wrapped text inside its boxes, so a terminal narrower than the 76-column key row showed a different layout in 0.4.1. After a resize, latte counts the old frame's rows at the new width. That count is right for a terminal that reflows wrapped lines. In a terminal that doesn't reflow, such as the e2e screen model, growing the window from 50 to 120 columns left a stale copy of the title row. Nobody has checked which behavior Terminal.app or iTerm2 shows.

14. With `CI` set in the environment, the dashboard draws as usual. Ink drew nothing until exit when it saw `CI`.

Differences 8 to 10 came from the implementer (Claude Opus) and were accepted by the parent agent on review. Differences 12 to 14 came from the interrogate panel (Claude Fable) and were accepted by the parent agent.

Any other difference the goldens show is a bug.

## Shapes considered

| | A: stdlib, domain packages (chosen) | B: cobra + Bubble Tea |
|---|---|---|
| Modules in the binary | 1 (latte) | about 20, from several maintainers (cobra, pflag, bubbletea, lipgloss, x/term, x/sys, ansi, …) |
| CLI grammar | hand parser shaped to @effect/cli's observable grammar | cobra's grammar, overridden case by case to match |
| Help and completions | written by hand, about 80 lines | free, but in cobra's format, which differs from 0.4.1 anyway |
| TUI state | one goroutine owns the model; I/O results come back as events | Bubble Tea's Elm loop, which is the same idea behind a dependency |
| Rendering | inline redraw like Ink's, about 60 lines | Bubble Tea's renderer, whose inline mode differs from Ink's |

A wins on the user's first constraint, supply-chain risk, and loses only
hand-written help, completions, and a small renderer. B's main gift, the
event loop, is a pattern, not code we need to import.

Within A, the TUI state could instead live in a mutex-guarded store that I/O
goroutines write to, as the TS store does with promises. Rejected: two writers
need the `version` counter and the queue to stay consistent under a lock. One
owning goroutine makes both plain fields.

Picked by the parent agent (Claude Opus 5.5), 2026-12-18. Not contested.
An independent reviewer checks the shipped code against this sketch.
