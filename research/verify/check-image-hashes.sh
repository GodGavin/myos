#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT/research/proto/build"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum -c "$ROOT/research/verify/portable-image-hashes.txt"
else
  shasum -a 256 -c "$ROOT/research/verify/portable-image-hashes.txt"
fi
