# Differences from the Bun build

The Go build of latte behaves like the last Bun build, apart from the
differences below. "0.4.1" here means the Bun build of `main` at 728bcff. It
reports version 0.4.1 but has 17 commits after the v0.4.1 tag, such as showing
which app started a session. The parity tests in this directory compare the Go
build with goldens recorded from that build. Each allowance in
`parity_darwin_test.go` names the entry below that it covers.

1. Help text is latte's own, not @effect/cli's. It lists the same commands and options.
2. `--wizard` and `--log-level` are gone. They were @effect/cli features latte never used.
3. `caffeinate` starts in its own session (setsid), so a terminal hangup can no longer kill a session started from the TUI.
4. `--version` prints one trailing newline, not two.
5. Framework error messages end with one newline, not a blank line.
6. Shell completion scripts are latte's own. They complete the same commands and options. The Bash and Zsh scripts also complete `on`'s options after a duration such as `30m`, which 0.4.1's scripts did not. The Fish script, like 0.4.1's, completes them only after `on`.
7. `latte on` honors an option name in any case. 0.4.1 accepted `--FLAGS dims`, `--SCREEN`, `-D`, and `--While app` but dropped their values, which broke the README's promise that latte never ignores an option. The parity suite checks each against its lowercase twin's golden.
8. The dashboard reads keys one at a time, so pasted text such as `30m` reaches a prompt. Ink passed a paste as one input, which the prompt ignored.
9. The dashboard quits cleanly when its input ends. Without a terminal on stdin, as in `printf x | latte` or `true | latte`, it draws one frame, reads no keys, and exits 0. 0.4.1 printed `ERROR Raw mode is not supported on the current process.stdin` and kept running until it was killed, because Ink can't set raw mode on a pipe.
10. Quitting the dashboard, by `q`, Ctrl-C, closed input, or a signal, waits for a start or stop already running, so latte never leaves a session stopped but not restarted. A second signal during that wait exits at once. Changes still queued are dropped, as in 0.4.1. After SIGHUP, SIGINT, or SIGTERM, latte restores the terminal and dies by the signal, as 0.4.1 did.
11. A duration over 2562047h (about 292 years) is invalid, because Go's `time.Duration` holds at most that much. 0.4.1 passed it to caffeinate as `-t 3599999996400` or, past 2^53 seconds, as `-t 3.6e+23`. An invalid duration fails before `--while` is resolved, as every invalid duration did in 0.4.1.
12. After SIGQUIT, SIGUSR1, SIGUSR2, or SIGALRM, the dashboard restores the terminal and exits with status 128 plus the signal number. So does SIGHUP or SIGINT when latte started with that signal ignored, as under `nohup`. 0.4.1 died by the signal in each case. A shell shows the same `$?` for both. The Go runtime keeps its own handler for these signals, or restores the inherited ignore, so latte can't die by them without cgo.
13. The dashboard draws each line at its full width and lets the terminal wrap it. Ink wrapped text inside its boxes, so a terminal narrower than the 76-column key row showed a different layout in 0.4.1. After a resize, latte counts the old frame's rows at the new width. That count is right for a terminal that reflows wrapped lines. In a terminal that doesn't reflow, such as the e2e screen model, growing the window from 50 to 120 columns left a stale copy of the title row. Nobody has checked which behavior Terminal.app or iTerm2 shows.
14. With `CI` set in the environment, the dashboard draws as usual. Ink drew nothing until exit when it saw `CI`.
15. When stdout is not a terminal, `status`, `on`, `off`, and durations print no color codes. 0.4.1 always printed them, so the goldens in `testdata/golden/cli` hold them. The parity suite ignores color in those cases, and `TestPipedOutputHasNoEscapeCodes` checks that latte prints none.

Any other difference the goldens show is a bug.
