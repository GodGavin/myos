#!/usr/bin/env bash
# Apply the MyOS Go fork files to a fresh Go source tree.
# Usage: apply-fork.sh <go-root> <linux|windows|darwin>
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "usage: $0 <go-root> <linux|windows|darwin>" >&2
  exit 2
fi

GO_ROOT=$1
MODE=$2
case "$MODE" in
  linux|windows|darwin) ;;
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
  cmd/myosmetadarwin \
  cmd/myosimage2 \
  cmd/myoscore \
  cmd/myosgencheck \
  cmd/internal/myosimg
do
  copydir "$d"
done

for f in \
  runtime/myos_register.go \
  runtime/debug/stack.go \
  runtime/debug/stack_windows.go \
  runtime/debug/stack_other.go \
  os/file_windows.go \
  os/myos_alias.go \
  internal/poll/myos_async.go \
  internal/poll/fd_windows.go \
  internal/poll/fd_mutex.go \
  reflect/myos_alias.go \
  sync/atomic/myos_alias.go \
  cmd/link/internal/ld/deadcode.go \
  cmd/link/internal/ld/myosmanifest.go \
  cmd/link/internal/ld/myosimage.go \
  encoding/json/myos_cache.go \
  encoding/json/myos_cache_v2.go \
  reflect/myos_cache.go \
  net/smtp/smtp_test.go
do
  copyfile "$f"
done

LINK_MAIN="$DST/cmd/link/internal/ld/main.go"
if ! grep -q 'flagMyOSKeepAll' "$LINK_MAIN"; then
  # Portable insertion (BSD sed on macOS does not accept `sed -i` without a
  # backup suffix and its `a\` syntax differs from GNU sed).
  awk '
    /flagPruneWeakMap  = flag\.Bool/ {
      print
      print "    flagMyOSKeepAll = flag.Bool(\"myoskeepall\", false, \"keep all defined symbols for MyOS host export\")"
      print "    flagMyOSManifest = flag.String(\"myosmanifest\", \"\", \"write MyOS host export manifest to `file`\")"
      next
    }
    /ctxt\.Out\.Close\(\)/ {
      print
      print "    myosWriteManifest(ctxt)"
      print "    myosWriteImage(ctxt)"
      next
    }
    { print }
  ' "$LINK_MAIN" > "$LINK_MAIN.tmp"
  mv "$LINK_MAIN.tmp" "$LINK_MAIN"
fi

# Record each compiled function's Go signature type in the object file so the
# linker manifest can expose a full type-signature ABI identity.
if ! grep -q 'Record the function.s Go signature type for MyOS ABI manifests' "$GO_ROOT/src/cmd/compile/internal/gc/compile.go"; then
  (cd "$GO_ROOT" && patch -p1 < "$REPO_ROOT/research/proto/runtime_patch/compile_gotype.patch")
fi

if [ "$MODE" = "linux" ] || [ "$MODE" = "darwin" ]; then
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
