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

# latte ships with no third-party modules. Build info lists each linked module as a dep line.
if go version -m "$CANDIDATE" | grep -q $'^\tdep\t'; then
  echo "Error: $OUTFILE links third-party modules:" >&2
  go version -m "$CANDIDATE" | grep $'^\tdep\t' >&2
  exit 1
fi

codesign --force --sign - "$CANDIDATE"
codesign --verify --strict "$CANDIDATE"
perl -e 'rename($ARGV[0], $ARGV[1]) or die "Error: cannot move $ARGV[0] to $ARGV[1]: $!\n"' "$CANDIDATE" "$OUTFILE"
