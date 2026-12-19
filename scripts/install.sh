#!/usr/bin/env bash
set -euo pipefail

BIN_DIR="$HOME/.local/bin"
BIN_PATH="$BIN_DIR/latte"

# Guard: refuse to overwrite a non-symlink (likely from another tool)
if [ -e "$BIN_PATH" ] && [ ! -L "$BIN_PATH" ]; then
  echo "Error: $BIN_PATH exists and is not a symlink."
  echo "Another tool may own this path. Inspect with: ls -la $BIN_PATH"
  echo "Remove manually if safe: rm $BIN_PATH"
  exit 1
fi

mkdir -p "$BIN_DIR"
./scripts/build.sh latte
ln -sf "$(pwd)/latte" "$BIN_PATH"
echo "Installed: $BIN_PATH -> ./latte. Run scripts/install.sh again to rebuild."
