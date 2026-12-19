# Latte binary parity on macOS

Set `LATTE_E2E_BIN` to an absolute path to a runnable latte binary.

```sh
PATH=/usr/local/go/bin:$PATH LATTE_E2E_BIN=/absolute/path/to/latte go test -count=1 ./e2e
```

The CLI and prompt goldens include both output streams, ANSI styling, exit status and the real process arguments of the fake caffeinate sessions. The dashboard goldens show the visible 100×40 stderr terminal after each interaction, alongside its stdout and process state. The comparison allows the help, completion, framework option and newline differences listed in [the migration design](../.audit/go-migration/design.md).

The tests need access to the macOS process table and pseudo-terminals. If the host task sandbox blocks process discovery, run the harness from a regular macOS shell. Every latte invocation still runs under the harness's executable guard, which denies execution of the system caffeinate and pkill. The PATH shims intersect real pgrep results with each scenario's private PID inventory and verify process start time and arguments before signaling a fake. The ps in PATH is a copy of the system executable without setuid permissions or system signing entitlements. It reads the actual process table.

## Refreshing the Bun baseline

Use only the known Bun 0.4.1 binary for baseline updates. It was built from `main` at 728bcff, which reports version 0.4.1 and has 17 commits after the v0.4.1 tag. Its SHA-256 is `42cb16bd4ded44fa69a517a723ac7bf2334f7b0d3cd8e98db091892937f9026a`.

```sh
PATH=/usr/local/go/bin:$PATH LATTE_E2E_BIN=/absolute/path/to/latte-0.4.1-bun \
  LATTE_E2E_UPDATE=1 go test -count=1 ./e2e
```

Re-run with the same binary and update mode unset to check stability. A failure shows a unified diff. Run one scenario with `-run '^TestParity$/^CLI$/^on-flags$'`.
