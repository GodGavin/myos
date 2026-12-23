#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT/research/proto/build"
sha256sum -c "$ROOT/research/verify/portable-image-hashes.txt"
