#!/usr/bin/env bash
# Run Go's own test suite with the MyOS fork toolchain.
#
# This runs the upstream Go test suite (standard library, runtime, toolchain
# and special tests) driven by `go tool dist test`, in contrast to the MyOS
# module corpus run by run-{linux,windows,darwin}-native.*. It is part of the
# three-platform CI on every Go-version branch.
#
# Usage: run-go-tests.sh [args passed to `go tool dist test`]
#   e.g. run-go-tests.sh -run '^runtime$'
#   With no arguments, everything runs except the two upstream API-freeze
#   checks (cmd/api -check, cmd/relnote -check): the fork intentionally adds
#   exported MyOS* hooks to runtime/os/reflect/sync/atomic/encoding/json, which
#   those checks would report as added API against api/go1.*.txt.
#
# Environment:
#   GOROOT   fork toolchain root. If unset, tries <repo>/research/toolchain/go,
#            $RUNNER_TEMP/go (CI) and /tmp/go (CI).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
if [ -z "${GOROOT:-}" ]; then
  for cand in "$ROOT/research/toolchain/go" "${RUNNER_TEMP:-}/go" "/tmp/go"; do
    if [ -x "$cand/bin/go" ] || [ -x "$cand/bin/go.exe" ]; then
      GOROOT="$cand"
      break
    fi
  done
  GOROOT="${GOROOT:-$ROOT/research/toolchain/go}"
fi
export GOROOT
export GOTOOLCHAIN=local
# Go's own tests must run in module mode. In GOPATH mode (GO111MODULE=off) the
# go command forces GODEBUG defaults to go1.20 (defaultGODEBUGGoVersion), which
# breaks tests that check versioned GODEBUG defaults (crypto/rsa, crypto/tls,
# ...). GOROOT/src is the "std" module and its go.mod carries the matching go
# directive.
export GO111MODULE=on
export GOPROXY=off
export CGO_ENABLED=0

case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) host_os=windows ;;
  Darwin) host_os=darwin ;;
  Linux) host_os=linux ;;
  *) echo "unsupported host: $(uname -s)" >&2; exit 2 ;;
esac
export GOOS="$host_os" GOARCH=amd64

# Keep test temp trees outside the repository: some std tests create a
# temporary GOPATH and require that no go.mod exists in parent directories
# (the repository has research/verify/go.mod), and mixed separators break
# Windows path tests. Use backslash paths on Windows.
tmpbase="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
work="$tmpbase/myos-go-tests-$$"
mkdir -p "$work"
trap 'rm -rf "$work"' EXIT
if [ "$host_os" = "windows" ]; then
  if command -v cygpath >/dev/null 2>&1; then
    work="$(cygpath -w "$work")"
  else
    work="${work//\//\\}"
  fi
fi
export TMP="$work" TEMP="$work" GOTMPDIR="$work"
if [ "$host_os" != "windows" ]; then
  export TMPDIR="$work"
fi

if [ "$#" -eq 0 ]; then
  set -- -run '!API (check|release note check)'
fi

cd "$GOROOT/src"
echo "=== Go self-tests: go tool dist test $*"
echo "GOROOT=$GOROOT GOOS=$GOOS GOARCH=$GOARCH GO111MODULE=$GO111MODULE CGO_ENABLED=$CGO_ENABLED TMP=$TMP"
"$GOROOT/bin/go" version
"$GOROOT/bin/go" tool dist test "$@"
echo "go-self-tests-ok"
