# latte

Keep your Mac awake while an agent works, without learning `caffeinate` flags. Say whether the screen stays on and for how long, and latte picks the flags.

```
$ latte
 ☕ latte

 ● Active — preventing sleep
   Mac stays awake, screen can sleep
   Running for 1h 23m 12s
   Remaining: 36m 48s

 [o] on  [x] off  [t] timed  [w] while  [s] screen ○  [f] advanced  [q] quit
```

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/Junnyyy/latte/main/install.sh | bash
```

The installer puts latte at `~/.local/bin/latte`. Run the same command to update. Before it replaces your install, it checks the download against the release's `SHA256SUMS` and runs `latte --version`. If either check fails, your current install stays.

Make sure `~/.local/bin` is in your `PATH`:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

To uninstall, run `rm ~/.local/bin/latte`.

### Build from source

You need [Go](https://go.dev/dl/) 1.27 or later.

```sh
git clone https://github.com/Junnyyy/latte.git
cd latte
scripts/install.sh
```

`scripts/install.sh` builds and signs `./latte` and links `~/.local/bin/latte` to it. Run it again after you pull. `scripts/uninstall.sh` removes the link.

### Verify a release

Check that this repository's Release workflow built a binary with the [GitHub CLI](https://cli.github.com):

```sh
gh attestation verify latte-darwin-arm64 --repo Junnyyy/latte \
	--signer-workflow Junnyyy/latte/.github/workflows/release.yml
```

You can also rebuild a release from its tag and compare. Releases from v0.5.0 on rebuild to the same code. Only the ad-hoc signature and the space reserved for it differ, because `codesign` on different macOS versions writes them differently. So compare the code hash that `codesign` reports, not the file hash.

Run `go version latte-darwin-arm64` on the downloaded file to see the Go version the release used. Then build the tag with that version and re-sign a copy of the download on your Mac. The copy keeps its file name, because `codesign` records the name in the signature.

```sh
git checkout v0.5.0
GOTOOLCHAIN=go1.27.5 scripts/build.sh latte-darwin-arm64 arm64
mkdir -p release && cp ~/Downloads/latte-darwin-arm64 release/
codesign --force --sign - release/latte-darwin-arm64
codesign -dvvv latte-darwin-arm64 2>&1 | grep CDHash=
codesign -dvvv release/latte-darwin-arm64 2>&1 | grep CDHash=
```

The two `CDHash=` lines match.

## Usage

| Your situation | Command |
|----------------|---------|
| An agent works while you are away. The screen can sleep and lock. | `latte on` |
| You watch the output or present from this Mac. | `latte on --screen` |
| The Mac should stay awake for a set time only. | `latte 2h` |
| The Mac should stay awake until an app quits. | `latte on --while cursor` |
| You need specific `caffeinate` assertions. | `latte on --flags dims` |
| You are done. | `latte off` |

Keep the lid open. macOS sleeps a Mac when you close the lid, whatever latte holds.

### Turn on and off

```sh
latte on            # the Mac stays awake, the screen can sleep
latte on --screen   # the Mac and the screen stay awake (short form: -d)
latte 30m           # for 30 minutes; durations take s, m, or h
latte 2h --screen
latte off           # stops every running caffeinate
```

`latte on` starts `caffeinate` in the background and returns. The session keeps running after you close the terminal. A timed session ends by itself.

If a session already runs, `latte on` and `latte <duration>` show it and ask before they replace it:

```
⚠ Caffeinate is already running (1h 23m 12s, indefinite)
Kill existing and start a new session (30m)? (y/n)
```

### Stay awake while an app runs

```sh
latte on --while claude          # until this Claude Code session ends
latte on --while cursor          # until Cursor quits
latte 2h --while code --screen   # until VS Code quits, for 2 hours at most
latte on --while 4242            # until PID 4242 exits
latte on --while $$              # until this terminal closes
```

`--while` takes an app name or a PID. `claude` means a Claude Code session, `claude-desktop` the Claude app, and `code` or `vscode` means VS Code. Any other name matches an app or an executable by name. With a duration as well, the session ends at whichever comes first.

latte watches one process. When several match, such as two Claude Code sessions, latte picks the one it runs inside. Otherwise it lists the PIDs and exits with code `1`, and you pass one of them. If nothing matches, latte exits with code `1` and leaves the running session alone.

### Check status

`latte status` shows what stays awake, how long the session has run, the time left, and the app it waits for.

### Dashboard

Run `latte` with no arguments in a terminal to open a dashboard that updates every second. When the output is not a terminal, `latte` prints `latte status` instead.

| Key | Action |
|-----|--------|
| `o` | Turn on. |
| `x` | Turn off. |
| `t` | Start a timed session. latte asks for the duration. |
| `w` | Stay awake until an app or PID exits. latte asks for the name. |
| `s` | Toggle the screen. A running session restarts with the new setting and keeps its time left. |
| `f` | Pick exact flags. |
| `q` | Quit the dashboard. `caffeinate` keeps running. |

The dashboard replaces a running session without asking, because the session is already on screen.

## Exact flags

`--flags` replaces the preset with exactly the letters you pass, and ignores `LATTE_FLAGS`. You can't combine it with `--screen`. Add `d` instead.

```sh
latte on --flags dims
latte 2h --flags im
```

| Letter | `caffeinate` assertion |
|--------|------------------------|
| `d` | Keeps the display awake. This also prevents idle system sleep. |
| `i` | Prevents idle system sleep. The display can still sleep. |
| `m` | Prevents disk idle sleep. |
| `s` | Prevents system sleep, on AC power only. |
| `u` | Declares user activity. Without a timeout, `caffeinate` drops it after 5 seconds. |

To add flags to every preset session, set `LATTE_FLAGS` in your shell profile, for example `export LATTE_FLAGS="-d"`.

In the dashboard, press `f`, toggle letters, and press `Enter` to apply or `Esc` to discard. `r` resets to the preset.

## How it works

latte keeps no config or PID files. `latte on` runs `caffeinate -is`, and `latte on --screen` runs `caffeinate -dis`. Every command then reads the system's process list. `pgrep -x caffeinate` finds the session, `ps` reads its flags, start time, timeout, and the PID it waits for, and `pkill -x caffeinate` stops it.

The presets leave out `-m` and `-u`. Without a timeout, `caffeinate` drops both after about 5 seconds, so `latte on` and `latte 30m` would hold different assertions.

## For AI agents

When the output is not a terminal, every command prints plain text. When stdin is not a terminal, no command prompts.

```sh
latte on --while claude   # stay awake until this agent session ends
latte 2h                  # or for a set time
latte status
latte off                 # idempotent, safe to run unconditionally
```

latte exits with `0` on success and `1` on an error, including an unknown option.

## Development

latte is a Go program that uses only the standard library.

```sh
go run . status                                       # run without building
go test -race ./...                                   # unit tests
scripts/build.sh latte                                # build and sign ./latte
LATTE_E2E_BIN="$PWD/latte" go test -count=1 ./e2e     # parity tests
```

The parity tests replay output recorded from the last Bun build of latte against your build. They run a fake `caffeinate` in a sandbox, so they never touch a real session. [`e2e/DIFFERENCES.md`](e2e/DIFFERENCES.md) lists where the Go build differs on purpose.

| Package | Job |
|---------|-----|
| `internal/cli` | Parses arguments and runs the commands. |
| `internal/caffeinate` | Finds, starts, and stops sessions, and resolves `--while` targets. |
| `internal/flags` | Names the flag letters and the presets. |
| `internal/tui` | Runs the dashboard. |
| `internal/term` | Detects terminals and sets raw mode. |
| `internal/jstext` | Trims text by JavaScript's whitespace rules, as the Bun build did. |

CI runs `gofmt`, `go vet`, the race tests, the build, the parity tests, and [govulncheck](https://go.dev/doc/security/vuln/) on each pull request and push to `main`. It checks the SHA-256 of the Go download before it runs it. `scripts/build.sh` fails if the binary links any third-party module.

### Release

Start the Release workflow from the Actions tab or with the GitHub CLI:

```sh
gh workflow run release.yml -f bump=patch   # or minor, major
```

The workflow runs CI, then two jobs. The build job has read-only access. It bumps `VERSION`, builds and ad-hoc signs both darwin binaries, scans them for private data, and writes `SHA256SUMS`. The publish job checks the hashes, records build provenance, tags, and creates the GitHub Release. It runs no Go toolchain and no latte binary, so no build code runs while it can write to the repository.

## License

MIT
