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
#   checks (test names `cmd/api:check` and `cmd/relnote:check`): the fork
#   intentionally adds exported MyOS* hooks to runtime/os/reflect/sync/atomic/
#   encoding/json, which those checks would report as added API against
#   api/go1.*.txt. The ordinary `cmd/api` / `cmd/relnote` package tests still
#   run as part of the std test pass (their -check tests skip without the flag).
#
# Flake handling: `crypto/internal/fips140test.TestEntropySamples` is an
# SP 800-90B CPU-jitter entropy health test whose own source notes the health
# tests "have a non-negligible chance of failing". Upstream retries 10 times
# per sample set; on a virtualized CI runner all 10 can fail (observed once on
# a Windows runner). When that is the ONLY failing package/test, this script
# retries that one test (up to 3 more times) and records the retry in the log.
# Any other failure fails the job as usual.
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
# Some Go tests (the GOFIPS140 module-cache variants) leave read-only files
# behind; make the cleanup best-effort so it never masks a test result.
cleanup() {
  chmod -R u+w "$work" 2>/dev/null || true
  rm -rf "$work" 2>/dev/null || true
}
trap cleanup EXIT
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
  # Test names are `<pkg>:<variant>` for the two API-freeze checks.
  set -- -run '!^(cmd/api|cmd/relnote):check$'
fi

GOBIN="$GOROOT/bin/go"
[ -x "$GOBIN" ] || GOBIN="$GOROOT/bin/go.exe"
log="$work/go-self-tests.log"

cd "$GOROOT/src"
echo "=== Go self-tests: go tool dist test $*"
echo "GOROOT=$GOROOT GOOS=$GOOS GOARCH=$GOARCH GO111MODULE=$GO111MODULE CGO_ENABLED=$CGO_ENABLED TMP=$TMP"
"$GOBIN" version

rc=0
"$GOBIN" tool dist test "$@" 2>&1 | tee "$log" || rc=${PIPESTATUS[0]}

if [ "$rc" -ne 0 ]; then
  # Narrow retry for the CPU-jitter entropy health test flake (see header).
  failpkgs="$(grep -c '^FAIL[[:space:]]' "$log" || true)"
  if [ "$failpkgs" -eq 1 ] \
     && grep -q 'FAIL[[:space:]]crypto/internal/fips140test' "$log" \
     && grep -q 'TestEntropySamples' "$log"; then
    echo "=== retrying flaky TestEntropySamples (crypto/internal/fips140test), the only failure ==="
    ok=0
    for attempt in 1 2 3; do
      echo "--- entropy retry $attempt/3"
      if "$GOBIN" test -count=1 -run '^TestEntropySamples$' crypto/internal/fips140test; then
        ok=1
        break
      fi
    done
    if [ "$ok" -eq 1 ]; then
      echo "go-self-tests-flake-retried-ok (TestEntropySamples passed on retry; all other tests passed in the main run)"
      rc=0
    fi
  fi
fi

if [ "$rc" -ne 0 ]; then
  exit "$rc"
fi
echo "go-self-tests-ok"
