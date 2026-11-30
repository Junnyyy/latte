# Status

Status tells the user whether a `caffeinate` is running, who started it, which preset or flags it holds, how long it has run, and how long remains.

## Sub-features

- `status-idle` reports that nothing is running.
- `status-indefinite` reports the preset or flags, elapsed time, and `Duration: indefinite`.
- `status-timed` reports the preset or flags, elapsed time, and `Remaining:`.
- `status-foreign` adds `Started by: <app> (PID <parent>)` under the headline when latte did not start the session, or `Started by: another app` when the parent is launchd.
- `status-root-notty` shows the same report for bare `latte` when stderr is not a terminal.

## How to get to it (user POV)

- Run `latte status`.
- Run `latte` with output piped or redirected, so stderr is not a terminal.

## Driving it with latte-verify

Preconditions:

- Baseline preconditions from the index hold.

- **Idle.** Run `V cli status-idle -- status`. stdout reads `☕ No caffeinate running` and exit is `0`.
- **Bare latte without a TTY.** Run `V cli root-notty --`. stdout matches the idle report, and no TUI frame is drawn.
- **Indefinite.** Run `V cli start -- on`, then `V cli status-on -- status`. stdout reads `☕ Active — Mac stays awake, screen can sleep`, `Running for:`, and `Duration: indefinite`. It has no `Modes:` line.
- **Timed.** Run `V cli start -- 2m`, then `V cli status-timed -- status`. stdout shows `Remaining:` under `2m`. `caffeinate-after.txt` shows `latte/caffeinate -is -t 120`.
- **Foreign session.** This is read-only, so it runs while `doctor` reports a foreign `caffeinate`. Run `V cli status-foreign -- status`. stdout has `Started by:` naming the foreign process's parent. A latte session has no `Started by:` line.
- **Clean up.** Run `V cleanup`.

## Gotchas

- Status prefers the session whose argv0 is `latte/caffeinate`. With only foreign sessions alive, it reports the first one `ps` lists, with its owner.
- `Running for` comes from the `ps` start time, which has one-second resolution.
