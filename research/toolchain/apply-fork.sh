#!/usr/bin/env bash
# Apply the MyOS Go fork files to a fresh Go source tree.
# Usage: apply-fork.sh <go-root> <linux|windows>
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "usage: $0 <go-root> <linux|windows>" >&2
  exit 2
fi

GO_ROOT=$1
MODE=$2
case "$MODE" in
  linux|windows) ;;
  *) echo "unsupported mode: $MODE" >&2; exit 2 ;;
esac

REPO_ROOT=$(cd "$(dirname "$0")/../.." && pwd)
SRC="$REPO_ROOT/research/toolchain/go/src"
DST="$GO_ROOT/src"

SRC_REAL=$(cd "$SRC" && pwd -P)
if [ -d "$DST" ]; then
  DST_REAL=$(cd "$DST" && pwd -P)
  if [ "$SRC_REAL" = "$DST_REAL" ]; then
    echo "refusing to apply into the fork source tree: $GO_ROOT" >&2
    exit 2
  fi
fi

copydir() {
  rm -rf "$DST/$1"
  mkdir -p "$DST/$1"
  cp -r "$SRC/$1/." "$DST/$1/"
}

copyfile() {
  mkdir -p "$(dirname "$DST/$1")"
  cp "$SRC/$1" "$DST/$1"
}

for d in \
  cmd/myosmeta \
  cmd/myosmetalinux \
  cmd/myosimage2 \
  cmd/myoscore \
  cmd/myosgencheck
do
  copydir "$d"
done

for f in \
  runtime/myos_register.go \
  os/file_windows.go \
  os/myos_alias.go \
  internal/poll/fd_windows.go \
  reflect/myos_alias.go \
  sync/atomic/myos_alias.go \
  cmd/link/internal/ld/deadcode.go \
  cmd/link/internal/ld/main.go \
  cmd/link/internal/ld/myosmanifest.go \
  encoding/json/myos_cache.go \
  reflect/myos_cache.go
do
  copyfile "$f"
done

if [ "$MODE" = "linux" ]; then
  for f in \
    internal/poll/fd_unix.go \
    internal/poll/uring_linux.go \
    internal/poll/uring_stub.go
  do
    copyfile "$f"
  done
  if ! grep -q 'MyOSDebugItab' "$GO_ROOT/src/runtime/iface.go"; then
    (cd "$GO_ROOT" && patch -p1 < "$REPO_ROOT/research/proto/runtime_patch/iface_debug.patch")
  fi
fi

echo "applied MyOS Go fork files to $GO_ROOT ($MODE)"
