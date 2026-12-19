#!/usr/bin/env bash
set -euo pipefail

OUTFILE="${1:?Usage: scripts/build.sh <outfile> [arm64|x64]}"
ARCH="${2:-$(uname -m)}"
case "$ARCH" in
  arm64) GOARCH=arm64 ;;
  x64 | x86_64) GOARCH=amd64 ;;
  *) echo "Error: unknown architecture '$ARCH'. Use arm64 or x64." >&2; exit 1 ;;
esac

BUILD_DIR="$(mktemp -d "$(dirname "$OUTFILE")/.latte-build.XXXXXX")"
trap 'rm -rf "$BUILD_DIR"' EXIT
CANDIDATE="$BUILD_DIR/$(basename "$OUTFILE")"

CGO_ENABLED=0 GOOS=darwin GOARCH="$GOARCH" \
  go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$CANDIDATE" .

# Build info lists each linked module as a dep line. Read it first, so a
# failure to read it stops the build instead of passing the check.
BUILD_INFO="$(go version -m "$CANDIDATE")"
if grep $'^\tdep\t' <<<"$BUILD_INFO" >&2; then
  echo "Error: $OUTFILE links the third-party modules above." >&2
  exit 1
fi

codesign --force --sign - "$CANDIDATE"
codesign --verify --strict "$CANDIDATE"
perl -e 'rename($ARGV[0], $ARGV[1]) or die "Error: cannot move $ARGV[0] to $ARGV[1]: $!\n"' "$CANDIDATE" "$OUTFILE"
