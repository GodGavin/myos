#!/usr/bin/env bash
set -euo pipefail

# Generate a build-tagged file that blank-imports the complete non-internal
# standard library for the target OS/architecture. Used together with the
# patched Go linker's -myoskeepall flag so the MyOS host retains and exports
# the full standard library without per-API anchors.
GO="${GO:-go}"
goos="${1:?usage: gen-stdlib-imports.sh GOOS GOARCH OUT PACKAGE}"
goarch="${2:?}"
out="${3:?}"
pkg="${4:?}"

tmp="$(mktemp)"
GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 GO111MODULE=off "$GO" list std \
  | grep -vE '(^|/)(internal|vendor)(/|$)|^(unsafe|plugin|cmd)$|^runtime/(race|msan|asan)' \
  | sort > "$tmp"

{
  echo "//go:build $goos"
  echo
  echo "package $pkg"
  echo
  while IFS= read -r p; do
    printf 'import _ "%s"\n' "$p"
  done < "$tmp"
} > "$out"
rm -f "$tmp"
