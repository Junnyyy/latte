# latte

Friendly macOS sleep prevention for humans and AI agents.

Keep your Mac awake while an agent works, without learning `caffeinate` flags. Pick whether the screen stays on and how long, and latte picks the flags.

```
$ latte status
☕ Active — Mac stays awake, screen can sleep
   Running for: 1h 23m
   Remaining: 37m
```

## Install

### Quick install (precompiled binary, macOS only)

```sh
curl -fsSL https://raw.githubusercontent.com/Junnyyy/latte/main/install.sh | bash
```

Run the same command to update to the latest version. It will skip the download if you're already up to date.

The installer checks the downloaded binary against the release's `SHA256SUMS` file before it runs the binary. If the check fails, it leaves your current install unchanged.

### Verify a download

To verify a binary you downloaded from the [Releases page](https://github.com/Junnyyy/latte/releases) yourself, use the [GitHub CLI](https://cli.github.com):

```sh
gh attestation verify latte-darwin-arm64 --repo Junnyyy/latte
```

The command confirms that the Release workflow in this repository built the file. Releases up to v0.4.1 have no attestation.

You can also rebuild a release and compare hashes. Releases after v0.4.1 build reproducibly. Run `go version latte-darwin-arm64` to see the Go version a release used, then build the release tag with that version under the same file name:

```sh
git checkout <release tag>
scripts/build.sh latte-darwin-arm64 arm64
shasum -a 256 latte-darwin-arm64
```

The hash matches the release's `SHA256SUMS` line for that file.

### From source

Requires [Go](https://go.dev/dl/) 1.27 or later.

```sh
git clone https://github.com/Junnyyy/latte.git
cd latte
scripts/install.sh
```

`scripts/install.sh` builds and signs `./latte`, then links `~/.local/bin/latte` to it. Run it again after you pull changes. Make sure `~/.local/bin` is in your `PATH`:

```sh
# Add to ~/.zshrc or ~/.bashrc if not already present
export PATH="$HOME/.local/bin:$PATH"
```

## Uninstall

```sh
scripts/uninstall.sh
```

Or manually: `rm ~/.local/bin/latte`

## Usage

### Pick the command for your situation

| Your situation | Command | What stays awake |
|----------------|---------|------------------|
| You hand work to an agent and walk away for lunch, a meeting, or the night | `latte on` | The Mac. The screen sleeps and locks as usual. |
| You watch the agent's output, or you present from this Mac | `latte on --screen` | The Mac and the screen. |
| You start a run that should stop keeping the Mac awake by itself | `latte 2h` | The Mac, for 2 hours. Add `--screen` to keep the screen on too. |
| You want the Mac awake only while an app or agent session is open | `latte on --while cursor` | The Mac, until Cursor quits. See [Stay awake while an app runs](#stay-awake-while-an-app-runs). |
| You are an agent or a script that manages its own session | `latte on`, then `latte off` | Same as `latte on`. Output is plain text and `off` is idempotent. |
| You need specific `caffeinate` assertions | `latte on --flags dims` | Exactly the flags you pass. See [Advanced: exact flags](#advanced-exact-flags). |

Keep the lid open. macOS can still sleep the Mac when you close the lid, whatever latte holds.

### Turn on

```sh
latte on            # Mac stays awake, screen can sleep
latte on --screen   # Mac and screen stay awake
```

`latte on` starts `caffeinate` in the background and returns immediately. It keeps running after you close the terminal. `-d` is a short form of `--screen`.

### Turn on for a set time

```sh
latte 30m
latte 2h --screen
latte 90s
```

The duration accepts `s`, `m`, and `h`. When the time runs out, `caffeinate` exits by itself and the Mac can sleep again.

### Stay awake while an app runs

```sh
latte on --while claude          # until this Claude Code session ends
latte on --while cursor          # until Cursor quits
latte 2h --while code --screen   # until VS Code quits, for at most 2 hours
latte on --while 4242            # until the process with PID 4242 exits
latte on --while $$              # until this terminal closes
```

`--while` takes an app name or a PID. When that process exits, `caffeinate` exits too and the Mac can sleep again. With a duration as well, the session ends at whichever comes first.

| Name | Watches |
|------|---------|
| `claude` | A Claude Code session |
| `claude-desktop` | The Claude desktop app |
| `code` or `vscode` | Visual Studio Code |
| `cursor`, `codex`, `zed`, ... | Any app by its name, or any program by its executable name |

latte watches one process per session. When several processes match a name, such as two Claude Code sessions, latte picks the one it runs inside. Run `latte on --while claude` from the session you want to keep alive, or ask the agent to run it. Otherwise latte lists the matching PIDs and exits with code `1`. Pass one of them instead.

If the app is not running, latte exits with code `1` and leaves any running session alone.

In the dashboard, press **w** and type the name or PID. To combine a duration with `--while`, use the command line.

### Turn off

```sh
latte off
```

`latte off` stops every running `caffeinate`. If nothing is running, it exits with code `0`.

### Check status

```sh
latte status
```

`latte status` shows what latte keeps awake, how long it has run, the time left in a timed session, and the app it waits for.

### Interactive mode

```sh
latte
```

In a terminal, `latte` with no arguments opens a live dashboard. It updates every second.

- **o** turns latte on.
- **x** turns latte off.
- **t** starts a timed session. The dashboard asks for a duration.
- **w** starts a session that lasts until an app or PID exits, like `--while`. The dashboard asks for the name. If the app isn't running, the error shows under the input and the running session stays.
- **s** toggles whether the screen stays on. If a session runs, latte restarts `caffeinate` with the new setting at once. The session keeps its time left and the app it waits for, and **Running for** starts again from 0.
- **f** opens the advanced flag picker. See [Advanced: exact flags](#advanced-exact-flags).
- **q** quits the dashboard. `caffeinate` keeps running.

If a session runs, **o**, **t**, and **w** replace it without asking. **o** does nothing when the running session already has no time limit, waits for no app, and uses the same flags.

When the dashboard opens on a running session, the screen toggle and the flag picker start from that session's flags.

When the output is not a terminal, `latte` prints `latte status` instead.

### Replacing a running session

If `caffeinate` is already running, `latte on` and `latte <duration>` show the running session and ask before they replace it:

```
⚠ Caffeinate is already running (1h 23m, indefinite)
Kill existing and start 30m timer? (y/n)
```

The dashboard does not ask. The running session is already on screen, so a start from the dashboard replaces it.

## Advanced: exact flags

The two presets cover most sessions. Use exact flags only when you need a specific `caffeinate` assertion.

`--flags` replaces the preset with exactly the letters you pass. It also ignores `LATTE_FLAGS`.

```sh
latte on --flags dims
latte 2h --flags im
```

| Letter | `caffeinate` assertion |
|--------|------------------------|
| `d` | Prevents the display from sleeping. This also prevents idle system sleep. |
| `i` | Prevents idle system sleep. The display can still sleep. |
| `m` | Prevents disk idle sleep. |
| `s` | Prevents system sleep. It applies only on AC power. |
| `u` | Declares user activity. Without a timeout, `caffeinate` drops it after 5 seconds. |

You can't combine `--flags` with `--screen`. Add `d` to `--flags` instead.

To add flags to every preset session, set `LATTE_FLAGS` in your shell profile. For example, this line makes every session keep the screen on:

```sh
echo 'export LATTE_FLAGS="-d"' >> ~/.zshrc
```

In the dashboard, press **f** to toggle single letters, **r** to reset to the preset, **Enter** to apply the changes, and **Esc** to discard them. Like **s**, **Enter** restarts a running session with the new flags at once.

## How it works

latte has no config files and no PID files. Every command inspects the running processes:

1. `pgrep -x caffeinate` finds a running `caffeinate`.
2. `ps` reads its flags, start time, timeout, and the PID it waits for (`-w`).
3. `pkill -x caffeinate` stops it.

The presets map to these flags:

| Preset | Flags | Effect |
|--------|-------|--------|
| `latte on` | `-is` | Prevents idle sleep. On AC power, also prevents system sleep. The display sleeps on its normal timer. |
| `latte on --screen` | `-dis` | Adds `-d`, which keeps the display on. |

Earlier versions used `-imsu`. Without a timeout, `caffeinate` drops the `-u` and `-m` assertions after about 5 seconds. With a timeout, it holds them for the whole session. So `latte on` and `latte 30m` behaved differently. The presets leave out both flags.

## For AI agents

Every command is non-interactive when its output is not a terminal:

```sh
latte on            # before a long task
latte 2h            # or with a time limit
latte on --screen   # keep the screen on, for example to watch progress
latte on --while claude   # stay awake until this agent session ends
latte status        # check what is running
latte off           # clean up
```

- When the output is not a terminal, latte prints plain text and opens no dashboard.
- `latte off` is idempotent. Run it unconditionally in scripts.
- `latte on --while claude` run from a Claude Code session watches that session. The Mac can sleep after the session ends, even if nobody runs `latte off`.
- An unknown option fails with exit code `1`. latte does not ignore it.
- Exit codes: `0` for success, `1` for an error.

## Architecture

latte is a Go program with no third-party modules. It uses only the Go standard library.

| Package | Job |
|---------|-----|
| `internal/cli` | Parses arguments and runs `on`, `off`, `status`, and durations |
| `internal/caffeinate` | Finds, starts, and stops `caffeinate` sessions, and resolves `--while` targets |
| `internal/flags` | Names `caffeinate`'s flag letters and latte's presets |
| `internal/tui` | Runs the dashboard: one goroutine owns its state, and I/O results come back as events |
| `internal/term` | Detects terminals and sets raw mode |

## Development

```sh
go run . status                         # run without building
go test -race ./...                     # unit tests
scripts/build.sh latte                  # build and sign ./latte
LATTE_E2E_BIN="$PWD/latte" go test -count=1 ./e2e   # parity tests against 0.4.1
```

The parity tests replay recorded output of latte 0.4.1 against the binary you built. They use a fake `caffeinate`, so they never touch a running session.

CI runs `gofmt`, `go vet`, the race-enabled tests, the build, the parity tests, and [govulncheck](https://go.dev/doc/security/vuln/) on every pull request and every push to `main`. CI downloads Go from go.dev and checks its SHA-256 before it runs it. `scripts/build.sh` fails if the binary links any third-party module.

### Releasing

Releases run in the **Release** GitHub Actions workflow. Start it from the **Actions** tab, or with the [GitHub CLI](https://cli.github.com):

```sh
gh workflow run release.yml -f bump=patch    # 0.1.0 -> 0.1.1
gh workflow run release.yml -f bump=minor    # 0.1.0 -> 0.2.0
gh workflow run release.yml -f bump=major    # 0.1.0 -> 1.0.0
```

The workflow runs CI first. On `main`, it then runs two jobs:

1. The build job bumps the version in `VERSION` and cross-compiles darwin arm64 and x64 binaries on an Apple Silicon runner. It ad-hoc signs both executables, verifies their signatures, checks their versions, and scans them for private data. Then it writes `SHA256SUMS`. This job has read-only access to the repository.
2. The publish job checks the binaries against `SHA256SUMS` and records build provenance for them. Then it commits the version bump, tags, pushes, and creates a GitHub Release with both binaries and `SHA256SUMS`.

Only the publish job can write to the repository. It runs no Go toolchain and no latte binary, so no build code runs while it holds write access. `scripts/release.sh` refuses to run outside GitHub Actions.

To build and check locally without publishing, run `scripts/build.sh latte` and `./latte --version`. Ad-hoc signing prevents invalid-signature startup failures. It does not notarize the executable.

## License

MIT
