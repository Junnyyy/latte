# Speed: Bun 0.4.1 against the Go build

Verdict: the Go build is faster on every measured command.

| Command | Bun median (p10 to p90) | Go median (p10 to p90) | Speedup |
|---|---|---|---|
| `latte --version` | 50.7 ms (50.1 to 51.6) | 3.6 ms (3.5 to 3.7) | 14× |
| `latte status` | 79.6 ms (76.7 to 82.4) | 29.7 ms (28.2 to 31.0) | 2.7× |
| `latte on`, then `latte off` | 334.0 ms (327.1 to 346.0) | 229.7 ms (226.2 to 239.2) | 1.5× |

Measured on 2026-12-18 on an 18-core Apple Silicon Mac, macOS 27.2.1, with
`e2e/bench_darwin_test.go`: 30 runs per binary per command, alternating
binaries, after one warm-up run each. A second run gave medians within 2 ms
of these. After the review fixes (the @effect/cli parser port, UTC ps
times, and SIGPIPE handling), a rerun at load average 15 gave Bun 52.1, 75.0,
and 325.5 ms against Go 3.6, 27.6, and 226.1 ms: the same ratios. The
benchmark checks only that each run exits 0, not what it prints. The parity
suite checks the output. Rerun it with:

```sh
LATTE_BENCH_BINS="bun=/path/to/latte-0.4.1-bun,go=$PWD/latte" go test -count=1 -run TestSpeed -v ./e2e
```

## What limits each number

- **Startup.** Spawning `/usr/bin/true` takes 1.7 ms median on this machine.
  Go's `--version` takes 3.6 ms, so the Go runtime adds about 2 ms. Bun's
  runtime adds about 49 ms.
- **`status`.** `pgrep` and three `ps` calls, the commands `status` runs for
  a session with an owner and a watched app, take 25.3 ms median (30 runs).
  That is 85% of Go's 29.7 ms. Go's `status` is bound by those processes.
  The saving over Bun, 49.9 ms, matches the startup difference, 47.1 ms.
- **`on`, then `off`.** Both run inside `sandbox-exec` with the harness's fake
  `caffeinate`, `pgrep`, and `pkill`, and `start` waits a fixed 100 ms. The
  saving, 104 ms, is about two startups. The absolute times include the
  sandbox, so only the difference applies to users.

## Checks

- Both sides are release builds from `scripts/build.sh`: Bun's compiled
  binary with React's production build, and Go's with `-trimpath -ldflags='-s -w'`.
- Errors: the test fails on any non-zero exit, and each `off` must report a
  stopped session, which proves the `on` before it started one. Zero errors.
- Load average was 5 to 9 during the runs. Alternating runs give both binaries
  the same noise. A Bun-against-Bun run showed medians within 0.5 ms for
  `--version` and `status`, and 1.3 ms for `on`/`off`.

## Room left

`status` could drop from about 30 ms to about 5 ms by reading the process
table with `sysctl` (`KERN_PROC`, `KERN_PROCARGS2`) instead of running `ps` and
`pgrep`. This PR keeps the commands: the parity harness sandboxes latte through
its `PATH` shims, and the verify skill relies on them too.
