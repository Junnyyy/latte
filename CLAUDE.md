latte is a Go program with no third-party modules. Read `AGENTS.md` before you change it.

- Build with `scripts/build.sh latte`. It signs the binary and fails if the binary links any third-party module.
- Run `go vet ./...`, `gofmt -l .`, and `go test -race ./...` before each commit.
- Run the parity suite on a built binary: `LATTE_E2E_BIN="$PWD/latte" go test -count=1 ./e2e`.
- Use the standard library. Don't add a `require` to `go.mod`. Dev tools go in `tools/go.mod`, run with `go tool -modfile=tools/go.mod <tool>`.
- Use the `verify` skill in `.claude/skills/verify/` to drive the built binary.
