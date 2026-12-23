# Latte development

latte is a Go program for macOS. `main.go` embeds `VERSION` and calls
`internal/cli`. The other packages are `internal/caffeinate` (sessions, `ps`
parsing, watch targets), `internal/flags`, `internal/term` (raw mode), and
`internal/tui` (the dashboard).

Run these before each commit:

```sh
go vet ./...
gofmt -l .
go test -race ./...
```

Build only through `scripts/build.sh <outfile> [arm64|x64]`. `scripts/install.sh`
and `scripts/release.sh` call it. The script builds with `-trimpath`, fails if
the binary links a third-party module, signs it, verifies the signature, and
moves it to `<outfile>` only after every check passes.

## Supply chain

The main module has no `require` line, tests included. `go list -m all` prints
only `github.com/Junnyyy/latte`. Keep it that way. `scripts/build.sh` reads the
binary's build info with `go version -m` and fails on any `dep` line. A planted
binary with four modules fails the check, and a stdlib-only binary passes.

Terminal raw mode uses `syscall.Syscall(SYS_IOCTL, fd, TIOCGETA or TIOCSETA, &termios)`
in `internal/term`. That replaces `golang.org/x/term`. The parity tests open a
PTY the same way. Before you add a module for a small job, write the stdlib
version first.

Dev tools live in `tools/go.mod`, so they never enter the shipped module graph.
Run them with `go tool -modfile=tools/go.mod <tool>`, for example
`go tool -modfile=tools/go.mod govulncheck ./...`. When you add or bump a tool,
check each new module version's publish time at
`https://proxy.golang.org/<module>/@v/<version>.info` and wait until it is at
least 7 days old. Dependabot applies the same 7-day cooldown.

CI installs Go from go.dev in `.github/actions/setup/action.yml` and checks the
archive's SHA-256 before it extracts it. It sets `GOTOOLCHAIN=local`, so no
other toolchain downloads. Dependabot does not update this pin. To bump Go,
set `GO_VERSION` and `GO_DARWIN_ARM64_SHA256` together. Read the checksum from
`https://go.dev/dl/?mode=json&include=all`.

Builds are reproducible. The same source built twice under the same file name
gives the same bytes, for arm64 and x64. `scripts/build.sh` passes
`-buildvcs=false`, because the release job builds with an uncommitted `VERSION`
bump: with VCS stamping, the release binary would record a dirty pre-bump
commit, and no rebuild from the tag could match it. The provenance attestation
records the commit instead. `codesign` embeds the file name as the signature
identifier, so two builds under different names differ by those bytes only.
`codesign` on different macOS versions also writes different signatures for the
same Go output. The macOS 15 runner hashes 4 KB pages and reserves more space
than macOS 27, so a v0.5.0 rebuild on macOS 27 had the same code but a
different file hash. Compare builds from different Macs by the `CDHash=` line
of `codesign -dvvv` after you re-sign both on one Mac.

Pin every GitHub Action by commit SHA with a `# vX.Y.Z` comment.

## macOS executable signing

The published v0.2.0 arm64 binary fails on macOS 27.0.1 with exit code 137.
Its SHA-256 is `b439f5bf84440cc8bb4b8c7da0c4eede3ad615de315f9a7a7b4069673328339c`.
`codesign --verify --strict` reports an invalid signature. The macOS crash report
records `SIGKILL (Code Signature Invalid)` and `CODESIGNING`, `Invalid Page`.
Replacing its signature with `codesign --force --sign -` makes the same binary
run `--version`, returning `0.2.0`, and `status` successfully.

Treat `zsh: killed` as a process termination symptom. Check the crash report and
signature before changing application code or assuming an SDK rebuild is needed.
Sign compiled macOS executables explicitly and verify the signature before use.
Test the compiled executable itself. `go run` and unit tests cannot prove that
macOS accepts its signature.

## Verifying behavior

Use the `verify` skill in `.claude/skills/verify/` to drive the built binary and
capture evidence. Its feature map lists each user path and the output that proves it.

latte's only state is the system-wide `caffeinate` process. `latte off` and the
TUI stop every `caffeinate` the user owns, including ones latte did not start.
Never drive `on`, `off`, a duration, or the TUI while another `caffeinate` runs.

An agent session in T3 Code can have one such `caffeinate`. T3 Code started
`caffeinate -i -w <T3 Code PID>` to keep the Mac awake during the v0.4.1
release, and the `verify` helper then blocked every mutating drive. Run
`pgrep -lx caffeinate` before you plan a drive. Read-only checks still work:
`codesign --verify --strict`, `--version`, and `status`.

`~/.local/bin/latte` may be a real install, first on `PATH`. A bash
completion test once ran `latte -- on` through it by bare name. With stdin
not a terminal, 0.4.1 answered its own prompt yes, killed T3 Code's
`caffeinate`, and left an indefinite session. Call a binary only by its
absolute path, and run any argv that might start or stop a session inside
the e2e sandbox. That includes `--` and completion scripts.

`status` shows the owner of a foreign session, so it is a safe way to check
ownership while another `caffeinate` runs. To check a latte-owned session
beside a foreign one, start it with `caffeinate.System{}.Start` from a test in
`internal/caffeinate`, since `internal` packages import only from inside the
module. `Start` runs no `pkill`. Give the session a `-t` timeout, and stop it
by its PID afterwards.

## Parity tests

`e2e/` replays 214 scenarios recorded from the last Bun build of latte
against a built binary: 183 CLI, 10 TTY, and 21 dashboard. Count them with
`find e2e/testdata/golden -name '*.json' | wc -l`. That Bun build is `main` at
728bcff. It reports version 0.4.1 but has 17 commits after the v0.4.1 tag, so
the tests and docs call it 0.4.1. Run it on macOS:

```sh
LATTE_E2E_BIN="$PWD/latte" go test -count=1 ./e2e
```

The tests put a fake `caffeinate`, `pgrep`, and `pkill` first on `PATH`, and
run latte under `sandbox-exec` with a profile that denies running
`/usr/bin/caffeinate` and `/usr/bin/pkill`. They can run beside a real session.
The fake `pgrep` and `pkill` see only the fakes each scenario started.

The fake `caffeinate` adds itself to the scenario's inventory after it starts.
latte waits 100 ms for `caffeinate` to stay up, and on a loaded machine the
fake can register after that window. So the fake `pgrep` waits up to 3 seconds
for each live fake that latte spawned to register. Before it did, three CI
attempts in a row blocked the v0.5.1 release, each in a different scenario,
with `caffeinate exited as soon as it started`. `TestSlowFakeStart` covers it.
Treat that message in a scenario as a real failure.

Run one e2e suite at a time on a Mac, as one foreground process. `--while`
matches process names across the whole Mac, so two suites see each other's
`lattetestapp`, and `30m-while-ambiguous` fails. A shell can start a `&` job
with SIGINT ignored, and then the `interrupt` signal case exits 130.

`/bin/ps` is setuid, and `sandbox-exec` refuses it even with an `allow default`
profile. The tests copy `ps` without the setuid bit and ad-hoc sign it. That
copy still reads the arguments and parent PIDs of our own processes.

macOS 15, which CI runs, kills that copy at launch: `/bin/ps` is arm64e, and
macOS 15 runs no arm64e binary that Apple didn't sign. `installPS` in
`e2e/sandbox_darwin_test.go` then copies the x86_64 slice instead, which runs
under Rosetta. The full parity suite passes with either copy.

Goldens live in `e2e/testdata/golden/`. Only the 0.4.1 binary may rewrite them,
with `LATTE_E2E_UPDATE=1`. `e2e/README.md` has its SHA-256. The suite allows
only the differences listed in `e2e/DIFFERENCES.md`. Any other diff
is a bug in the Go build.

`normalize` replaces the `--version` output of `LATTE_E2E_BIN` with
`<version>`, so the goldens hold no version number and a `VERSION` bump can't
break them. The v0.5.0 bump broke 4 version cases before this existed. Nobody
saw it at first: the Release workflow runs CI before it bumps `VERSION`, and a
push made with `GITHUB_TOKEN`, like the bump commit, starts no workflow.

The CLI goldens hold the color codes 0.4.1 wrote to a pipe. The Go build writes
color only when stdout is a terminal, so `compare` strips the codes from both
sides of a `cli/` case. `TestPipedOutputHasNoEscapeCodes` checks that latte
prints none, and the `tty/` goldens check the colors on a terminal.

Dashboard goldens compare screen text, so they can't see color. The two
`dashboard-styles-*` TTY cases record which SGR codes the dashboard writes.
Add a field like their `styles` when a behavior lives in escape codes.

The command grammar comes from @effect/cli 0.75.0.

- The first exact `on`, `off`, or `status` starts the child section. The
  parent sees the preceding tokens first. The child also accepts mixed-case
  names when the parent passes them through as leftover arguments.
- The parent and child each try built-ins before command options. Completions
  takes precedence over help, then version. If parent help wins, it uses child
  help only when the child also selects help.
- Each option matches once per pass. An unrecognized dash-prefixed argument
  at the front stops the pass. A leading operand lets each remaining option
  look ahead in declaration order. The leftover tokens keep their order.
- Long options accept `--name=value` with a non-empty value. The parser trims
  the leading token before splitting it. Text options take the next token as
  their value, including a token that looks like another option.
- `--screen`, `-d`, `--help`, `-h`, and `--version` take the case-sensitive
  boolean words `true`, `1`, `y`, `yes`, `on`, `false`, `0`, `n`, `no`,
  and `off`. Without a recognized value they default to true.
- The command option pass removes the first `--` and passes the tokens after
  it through as operands. If a child leaves arguments, the parent retries
  with those appended to its original arguments. The first remaining
  argument is reported before the command handler runs.

0.4.1 accepted a mixed-case option such as `--FLAGS dims` but dropped its
value. The Go build honors it. Four parity cases check each mixed-case option
against its lowercase twin, so they fail on 0.4.1 on purpose. Built-ins still
require the canonical spelling to take effect.

A first token of ASCII digits followed by `s`, `m`, or `h` in either case
selects the duration parser. Its option loop has no separator or built-in
handling. It rejects boolean words and mixed-case options, and the last
repeated `--flags` or `--while` wins.

`e2e/bench_darwin_test.go` compares wall time of two binaries. See
`e2e/BENCHMARK.md` for the numbers and what limits them.

## Session ownership

latte spawns `caffeinate` with argv0 `latte/caffeinate` (`caffeinate.Argv0` in
`internal/caffeinate/system.go`). `Detect` prefers a session with that argv0.
For any other session, it names the parent process as the owner. A parent PID
of 1 means the owner is unknown. Measured on macOS 27:

- `pgrep -x` and `pkill -x` match the basename of argv0, so
  `pgrep -x caffeinate` still finds `latte/caffeinate`. An argv0 without a
  slash, such as `latte-caffeinate`, hides the process from `pgrep -x caffeinate`.
- `ps -o comm=` and `ps -o args=` both show argv0. `pmset -g assertions` still
  names the process `caffeinate`.
- `ps -E` and `ps eww` do not show another process's environment, so an
  environment variable cannot mark a session.
- A `caffeinate` started by `latte on` is reparented to launchd (PPID 1) as
  soon as latte exits. The parent PID cannot tell latte's sessions apart.
- `pgrep` lists PIDs in ascending order. PIDs wrap, so a newer foreign session
  can be listed before latte's own session. `Detect` must not take the first PID.

`ps -o lstart=` follows the locale. Under `fr_FR.UTF-8` it prints
`dim. 29 nov. 22:55:57 2026`, and under `ja_JP.UTF-8` it prints
`日 11/29 22:55:57 2026`. `System` sets `LC_ALL=C` for every command it runs.
`TestSystemReadsPSInAnyLocale` fails without it.

`Start` looks up the PID it spawned. It fails when that PID is gone, which
happens when `-w` names a process that has already exited. It never returns
another session in its place. The latte 0.4.1 binary predates this check and
prints `On` even when its `caffeinate` exits at once.

A session started by latte 0.4.1 or earlier has no marker. While its latte
TUI still runs, it reads as `Started by: latte`.

`Start` runs `caffeinate` in its own session with `setsid`, and a goroutine
reaps it when it exits. A terminal hangup cannot kill it. Without the reaping,
the dashboard would see the zombie of a stopped `caffeinate`. Measured on
macOS 27, a session started this way reads `Ss` in `ps -o stat=`, with its
process group equal to its PID.

## Dashboard

The dashboard puts the terminal in raw mode before it draws its first frame
(`internal/tui/run.go`). It draws on stderr, inline, as Ink did: it hides the
cursor, redraws the frame in place, and leaves the last frame on exit.

`render` in `internal/tui/view.go` writes styles the way Ink did. Adjacent
spans that share a style form one SGR run. Between spans it turns off,
innermost first, each style the next span lacks, then turns on what it adds.
With `TERM=xterm-256color`, a PTY drive of 0.4.1 and of the Go build through
`t`, `w`, `f`, Esc, and `q` produced byte-identical output.

`colorEnabled` in `internal/tui/run.go` ports the supports-color that chalk
5.6.2 vendors. Chalk asks about stdout, not stderr, so `latte | cat` draws the
dashboard without color though stderr is a terminal. `FORCE_COLOR` overrides
that. Without `TERM`, as in an agent shell, latte prints no color. The source
is `vendor/supports-color/index.js` in the chalk 5.6.2 package.

A PTY driver must keep reading output while it waits. The dashboard redraws
the whole frame on every key and every status tick. If nothing reads the PTY,
the output buffer fills, latte blocks writing stderr, and later keys arrive
late in one chunk. Tcl `sleep` in `expect` does not read.

A dashboard start runs `pkill`, then spawns `caffeinate`, and takes well under a
second. To drive a key sent while a start is in flight, put a `pkill` shim first
on `PATH` for the `pty` drive. The shim sleeps 3 seconds, then runs
`/usr/bin/pkill "$@"`. latte runs `ps`, `pgrep`, and `pkill` by bare name, so
the shim takes effect. Have the shim log each call, to prove the drive used it.

On a signal, the dashboard restores the terminal and returns 128 plus the
signal number. `main` then re-raises SIGHUP, SIGINT, and SIGTERM so latte dies
by them, as 0.4.1 did. `signal.Reset` does not give back the default action
for other signals: the Go runtime keeps its handler, which ignores SIGALRM,
SIGUSR1, and SIGUSR2 and dumps stacks on SIGQUIT. The re-raised signal arrives
on another thread, so `main` waits for it before it calls `os.Exit`.

`signal.Reset` also brings back an ignore that latte inherited, as under
`nohup`. `main` reads `signal.Ignored` before the dashboard catches anything,
and skips the re-raise for a signal that was ignored at start.

To test how latte ends on a signal, start it on a PTY without the `bash -c
'set -m; …'` wrapper that `sandbox.terminal` adds for a stderr TTY. With the
wrapper, the signal reaches bash, and the test passes whatever latte does.
`e2e/signal_darwin_test.go` starts latte directly as its session leader.
When latte exits, macOS revokes the slave side of its PTY, so read the
terminal modes after exit through the master. On macOS 15 that read can come
back all zero, which says nothing about latte. A terminal latte left in raw mode
reads as raw, not zero.

The fixed 100 ms pause in `Start` is most of a restart. A restart is fast enough
for the dashboard to restart `caffeinate` on a settings key with no progress
indicator.

`caffeinate-before.txt` and `caffeinate-after.txt` right-align the PID, so most
lines start with a space. Match `^ *[0-9]+`, not `^[0-9]+`, or every line is
skipped and the check fails while latte is correct.

## caffeinate assertions

Check a claim about a `caffeinate` flag with `pmset -g assertions` while the
process runs. Read the per-process `pid N(caffeinate)` lines. The global counts
include assertions from other apps.

Measured on macOS 27 on AC power:

- Without `-t`, `caffeinate -imsu` drops `UserIsActive` and `PreventDiskIdle`
  within 8 seconds. Only `PreventUserIdleSystemSleep` and `PreventSystemSleep`
  remain.
- With `-t 60`, the same flags hold all four assertions for the whole timeout.
- `caffeinate -d` holds only `PreventUserIdleDisplaySleep`.

The IOKit header `IOKit.framework/Headers/pwr_mgt/IOPMLib.h` in the SDK states
two more facts. While `PreventUserIdleDisplaySleep` holds, the system cannot
idle sleep. `PreventUserIdleSystemSleep` still allows sleep on lid close.

The presets in `internal/flags/flags.go` follow from these results. Keep `-u`
out of the presets, because its effect depends on whether the session has a
timeout.

## Watching a process

`--while` passes one PID to `caffeinate -w`. Measured on macOS 27:

- `caffeinate` honors only the last `-w`. A second `-w` replaces the first.
- With `-t` as well, `caffeinate` exits at whichever comes first.
- With a PID that does not exist, `caffeinate` exits at once.

`ps -axo pid=,ppid=,comm=` prints the full executable path as `comm`. A symlinked
binary shows the symlink path, so the native Claude Code install reads as
`claude`. Claude Code started by the desktop app runs as
`claude.app/Contents/MacOS/claude`, and the desktop app itself as
`Claude.app/Contents/MacOS/Claude`. Match `claude` case-sensitively, or the
desktop app matches too.

## Release boundaries

Releases run only in the Release workflow, `.github/workflows/release.yml`.
Start it from the Actions tab or with `gh workflow run release.yml -f bump=patch`.
Do not start the workflow as a build-only diagnostic. Compile release
candidates with `scripts/build.sh` until publishing is authorized.

The workflow runs CI, then two jobs on `main`:

- `build` runs `scripts/release.sh build` on macOS. It bumps `VERSION`, builds
  and checks both binaries, and writes `SHA256SUMS`. It uploads the binaries
  and `SHA256SUMS` as an artifact and commits nothing.
- `publish` runs `scripts/release.sh publish` on Linux as github-actions[bot].
  It runs `scripts/release.sh verify` to check the binaries against
  `SHA256SUMS`, and only then attests build provenance for both binaries. A
  failed check leaves no attestation. Then it commits the bump, tags, pushes,
  and creates the GitHub release with both binaries and `SHA256SUMS`.

Both subcommands refuse to run unless `GITHUB_ACTIONS` is `true`.

The split keeps dependency code away from the write token. Only `publish` has
`contents: write`, `id-token: write`, and `attestations: write`. It runs no Go
toolchain, no setup action, and no latte binary, so no build code runs while
it holds those permissions. Keep it that way. `build` runs the toolchain, with
`contents: read` and no persisted git credentials.

`publish` downloads the artifact to `$RUNNER_TEMP/release`, outside its
checkout, and `release.sh` reads it through `RELEASE_DIR`. The artifact holds
whatever `build` uploaded, so extracting it into the checkout would let a
tampered `build` replace `scripts/release.sh` before `publish` runs it.

`publish` takes only the binaries and `SHA256SUMS` from `build`. It derives
the version from its own checkout and the bump input, and it writes `VERSION`
itself. A tampered `VERSION` from `build` cannot reach the commit. The checksum
check proves that the artifact arrived intact and that `SHA256SUMS` describes
the published binaries. It does not protect against a compromised `build` job,
which writes both files. The provenance attestation records which workflow run
built them.

The workflow pushes the bump commit with `GITHUB_TOKEN`. GitHub does not start
workflows for pushes made with that token, so the bump commit gets no CI run.

Preserve the `latte-darwin-arm64`, `latte-darwin-x64`, and `SHA256SUMS` asset
names. The installer selects those names directly. The `build` job verifies
both signatures and runs both binaries. Running x64 binaries on Apple Silicon
requires Rosetta. The `build` job runs `arch -x86_64 /usr/bin/true` and installs
Rosetta when it fails. `release.sh build` updates `VERSION` before it tests the
binaries, so Rosetta must be ready before the script starts.

The installer checks a downloaded binary against the release's `SHA256SUMS`
before it runs the binary. A release without `SHA256SUMS` fails the install and
leaves the existing install unchanged.

The installer must also verify that a downloaded binary starts and reports the
expected version before replacing an existing install. A release tag is not a
substitute for a successful executable version check.

`release.sh build` scans each binary for private data before it writes
`SHA256SUMS`. The scan reads the whole file with `grep -a`, because macOS
`strings` can skip Mach-O sections. It aborts the release on a `/Users/<name>`
path, the value of `git config user.email`, a GitHub, Anthropic, or AWS
credential, or a private-key header. The `build` job sets no git identity, so
the scan includes an email only if the runner image configures one. `publish`
checks the binaries against `SHA256SUMS`, so the published bytes are the
scanned bytes. Go stores latte's strings as UTF-8, so the scan has no UTF-16
patterns. `-trimpath` keeps build paths out of the binary. Both Go binaries
passed the scan on 2026-12-18.
