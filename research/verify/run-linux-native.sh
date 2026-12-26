#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
LOADER="${LOADER:-$ROOT/research/verify/bin/myosmetalinux}"

images=(
  mod8 mod30 mod31 mod32 mod14 mod33 mod35 mod36 mod37 mod38 mod39 mod40
  mod41 mod42 mod44 mod45 mod46 mod47 mod51 mod52 mod53 mod54 mod55 mod56 mod57 mod58 mod59 mod60 mod61 mod62 mod63 mod64 mod65 mod66 mod67 mod68 mod69 mod70 mod71 mod72 mod73 mod74 mod75 mod76 mod77 mod78 mod80 mod81 mod84 mod86 mod87 mod88 mod89 mod90 mod91 mod92 mod93 mod94
)

for m in "${images[@]}"; do
  img="$ROOT/research/proto/build/${m}-meta.myx"
  if [ ! -f "$img" ]; then
    echo "missing image: $img" >&2
    exit 1
  fi
  echo "=== $m"
  set +e
  out="$(MYOS_TEST=1 MYOS_IMAGE="$img" "$LOADER" 2>&1)"
  rc=$?
  set -e
  echo "$out" | tail -40
  if [ "$rc" -ne 0 ] || ! echo "$out" | grep -q 'meta-image-linux-ok'; then
    echo "FAIL $m rc=$rc" >&2
    exit 1
  fi
  if [ "$m" = "mod46" ] && ! echo "$out" | grep -q 'module-interface-canonical-ok'; then
    echo "FAIL mod46: module interface itab did not use canonical module interface type" >&2
    exit 1
  fi
  if [ "$m" = "mod53" ] && ! echo "$out" | grep -q 'module-iface-static-itab-ok'; then
    echo "FAIL mod53: module-defined interface conversion failed" >&2
    exit 1
  fi
  if [ "$m" = "mod53" ] && ! echo "$out" | grep -q 'module-iface-getitab-ok'; then
    echo "FAIL mod53: getitab(module interface, module impl) failed" >&2
    exit 1
  fi
  if [ "$m" = "mod54" ] && ! echo "$out" | grep -q 'module-impl-host-iface-ok'; then
    echo "FAIL mod54: getitab(host interface, module impl) failed" >&2
    exit 1
  fi
  if [ "$m" = "mod55" ] && ! echo "$out" | grep -q 'module-error-iface-ok'; then
    echo "FAIL mod55: error interface conversion failed" >&2
    exit 1
  fi
  if [ "$m" = "mod56" ] && ! echo "$out" | grep -q 'module-multi-iface-ok'; then
    echo "FAIL mod56: multi-method interface failed" >&2
    exit 1
  fi
  if [ "$m" = "mod57" ] && ! echo "$out" | grep -q 'module-fmt-stringer-ok'; then
    echo "FAIL mod57: fmt.Stringer/Sprintf failed" >&2
    exit 1
  fi
  if [ "$m" = "mod58" ] && ! echo "$out" | grep -q 'module-any-iface-assert-ok'; then
    echo "FAIL mod58: any->I type assertion failed" >&2
    exit 1
  fi
  if [ "$m" = "mod59" ] && ! echo "$out" | grep -q 'module-type-switch-ok'; then
    echo "FAIL mod59: interface type switch failed" >&2
    exit 1
  fi
  if [ "$m" = "mod60" ] && ! echo "$out" | grep -q 'module-assert-panic-ok'; then
    echo "FAIL mod60: failed type assertion panic path failed" >&2
    exit 1
  fi
  if [ "$m" = "mod61" ] && ! echo "$out" | grep -q 'module-reflect-fmt-ok'; then
    echo "FAIL mod61: host fmt/reflect struct formatting failed" >&2
    exit 1
  fi
  if [ "$m" = "mod62" ] && ! echo "$out" | grep -q 'module-reflect-typename-ok'; then
    echo "FAIL mod62: reflect type name failed" >&2
    exit 1
  fi
  if [ "$m" = "mod63" ] && ! echo "$out" | grep -q 'module-reflect-import-ok'; then
    echo "FAIL mod63: direct reflect import failed" >&2
    exit 1
  fi
  if [ "$m" = "mod64" ] && ! echo "$out" | grep -q 'module-reflect-fieldnames-ok'; then
    echo "FAIL mod64: reflect %+v field names failed" >&2
    exit 1
  fi
  if [ "$m" = "mod65" ] && ! echo "$out" | grep -q 'module-reflect-ptr-slice-ok'; then
    echo "FAIL mod65: reflect pointer/slice formatting failed" >&2
    exit 1
  fi
  if [ "$m" = "mod66" ] && ! echo "$out" | grep -q 'module-multi-init-ok'; then
    echo "FAIL mod66: multiple init funcs/order failed" >&2
    exit 1
  fi
  if [ "$m" = "mod67" ] && ! echo "$out" | grep -q 'module-multi-package-init-ok'; then
    echo "FAIL mod67: multi-package init order failed" >&2
    exit 1
  fi
  if [ "$m" = "mod68" ] && ! echo "$out" | grep -q 'module-stdlib-sort-ok'; then
    echo "FAIL mod68: stdlib sort/strings/bytes/strconv failed" >&2
    exit 1
  fi
  if [ "$m" = "mod69" ] && ! echo "$out" | grep -q 'module-sort-slice-callback-ok'; then
    echo "FAIL mod69: sort.Slice callback failed" >&2
    exit 1
  fi
  if [ "$m" = "mod70" ] && ! echo "$out" | grep -q 'module-strings-builder-ok'; then
    echo "FAIL mod70: strings.Builder methods failed" >&2
    exit 1
  fi
  if [ "$m" = "mod71" ] && ! echo "$out" | grep -q 'module-time-methods-ok'; then
    echo "FAIL mod71: time.Time methods failed" >&2
    exit 1
  fi
  if [ "$m" = "mod72" ] && ! echo "$out" | grep -q 'module-heap-gc-root-ok'; then
    echo "FAIL mod72: saved *time.Time GC root failed" >&2
    exit 1
  fi
  if [ "$m" = "mod73" ] && ! echo "$out" | grep -q 'module-custom-type-gc-ok'; then
    echo "FAIL mod73: custom Node GC scan failed" >&2
    exit 1
  fi
  if [ "$m" = "mod74" ] && ! echo "$out" | grep -q 'module-complex-type-gc-ok'; then
    echo "FAIL mod74: complex Holder GC scan failed" >&2
    exit 1
  fi
  if [ "$m" = "mod75" ]; then
    if ! echo "$out" | grep -q 'module-file-io-ok'; then
      echo "FAIL mod75: os file I/O failed" >&2
      exit 1
    fi
    if ! echo "$out" | grep -Eq 'io-uring submits=[1-9]'; then
      echo "FAIL mod75: io_uring backend was not used" >&2
      echo "$out" | tail -20 >&2
      exit 1
    fi
  fi
  if [ "$m" = "mod76" ] && ! echo "$out" | grep -q 'module-reflect-value-ok'; then
    echo "FAIL mod76: reflect.Value methods failed" >&2
    exit 1
  fi
  if [ "$m" = "mod77" ] && ! echo "$out" | grep -q 'module-async-preemption-ok'; then
    # Async-preemption timing check: on a loaded runner the 10ms timer may fire
    # late so the measured window exceeds 100ms. Retry once before failing.
    echo "mod77 async preemption window missed on first run (timing sensitive); retrying once" >&2
    set +e
    out="$(MYOS_TEST=1 MYOS_IMAGE="$img" "$LOADER" 2>&1)"
    rc=$?
    set -e
    echo "$out" | tail -40
    if [ "$rc" -ne 0 ] || ! echo "$out" | grep -q 'module-async-preemption-ok'; then
      echo "FAIL mod77: async preemption failed" >&2
      exit 1
    fi
  fi
  if [ "$m" = "mod78" ] && ! echo "$out" | grep -q 'module-concurrent-file-io-ok'; then
    echo "FAIL mod78: concurrent file I/O failed" >&2
    exit 1
  fi
  if [ "$m" = "mod78" ] && ! echo "$out" | grep -Eq 'io-uring submits=[1-9]'; then
    echo "FAIL mod78: io-uring not used" >&2
    exit 1
  fi
  if [ "$m" = "mod80" ] && ! echo "$out" | grep -q 'module-stress-file-io-ok'; then
    echo "FAIL mod80: stress file I/O failed" >&2
    exit 1
  fi
  if [ "$m" = "mod80" ] && ! echo "$out" | grep -Eq 'io-uring submits=[1-9]'; then
    echo "FAIL mod80: io-uring not used" >&2
    exit 1
  fi
  if [ "$m" = "mod81" ] && ! echo "$out" | grep -q 'module-runtime-features-ok'; then
    echo "FAIL mod81: runtime features failed" >&2
    exit 1
  fi
  if [ "$m" = "mod84" ] && ! echo "$out" | grep -q 'module-close-race-ok'; then
    echo "FAIL mod84: close/error race failed" >&2
    exit 1
  fi
  if [ "$m" = "mod86" ] && ! echo "$out" | grep -q 'module-compute-bench-ok'; then
    echo "FAIL mod86: compute bench marker missing" >&2
    exit 1
  fi
  if [ "$m" = "mod87" ] && ! echo "$out" | grep -q 'module-pipe-close-ok'; then
    echo "FAIL mod87: pipe close/unblock failed" >&2
    exit 1
  fi
  if [ "$m" = "mod88" ] && ! echo "$out" | grep -q 'module-io-bench-ok'; then
    echo "FAIL mod88: file I/O benchmark failed" >&2
    exit 1
  fi
  if [ "$m" = "mod89" ] && ! echo "$out" | grep -q 'module-context-sync-ok'; then
    echo "FAIL mod89: context/sync/timer failed" >&2
    exit 1
  fi
  if [ "$m" = "mod90" ] && ! echo "$out" | grep -q 'module-json-sha-ok'; then
    echo "FAIL mod90: json/sha256 failed" >&2
    exit 1
  fi
  if [ "$m" = "mod91" ] && ! echo "$out" | grep -q 'module-netpoll-ok'; then
    echo "FAIL mod91: tcp loopback failed" >&2
    exit 1
  fi
  if [ "$m" = "mod92" ] && ! echo "$out" | grep -q 'module-sort-regexp-ok'; then
    echo "FAIL mod92: sort/regexp/atomic failed" >&2
    exit 1
  fi
  if [ "$m" = "mod93" ] && ! echo "$out" | grep -q 'module-gzip-ok'; then
    echo "FAIL mod93: gzip failed" >&2
    exit 1
  fi
  if [ "$m" = "mod94" ] && ! echo "$out" | grep -q 'module-rand-base64-ok'; then
    echo "FAIL mod94: crypto/rand/base64 failed" >&2
    exit 1
  fi
done

echo "=== dynamic-load"
set +e
out="$(MYOS_TEST=1 MYOS_DYNAMIC_LOAD=1 MYOS_IMAGES="$ROOT/research/proto/build/mod79a-meta.myx,$ROOT/research/proto/build/mod79b-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out"
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'dynamic-gen1=1' || ! echo "$out" | grep -q 'module-hot-update-ok'; then
  echo "FAIL dynamic-load" >&2
  exit 1
fi

echo "=== unload-refuse"
set +e
out="$(MYOS_TEST=1 MYOS_UNLOAD_REFUSE_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod79a-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'module-unload-refused-ok'; then
  echo "FAIL unload-refuse" >&2
  exit 1
fi

echo "=== typed-unload"
for m in mod8 mod53 mod60 mod84 mod90; do
  typed_ok=0
  for typed_attempt in 1 2 3; do
    set +e
    out="$(MYOS_TEST=1 MYOS_UNLOAD_TYPED_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/$m-meta.myx" "$LOADER" 2>&1)"
    rc=$?
    set -e
    echo "$out" | tail -8
    if [ "$rc" -eq 0 ] && echo "$out" | grep -q 'module-typed-unload-ok'; then
      typed_ok=1
      break
    fi
    # Transient refusal: a module-created goroutine can still be exiting
    # between wg.Done() and goexit, so its stack still holds module PCs for a
    # moment. Retry a couple of times before failing.
    echo "typed-unload $m did not complete on attempt $typed_attempt (rc=$rc); retrying" >&2
    sleep 0.2
  done
  if [ "$typed_ok" -ne 1 ]; then
    echo "FAIL typed-unload $m" >&2
    exit 1
  fi
done

echo "=== uring-file-cancel-selftest"
set +e
out="$(MYOS_TEST=1 MYOS_URING_FILE_CANCEL_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'myos-uring-file-cancel-ok'; then
  echo "FAIL uring-file-cancel-selftest" >&2
  exit 1
fi

echo "=== uring-cancel-selftest"
set +e
out="$(MYOS_TEST=1 MYOS_URING_CANCEL_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'myos-uring-cancel-ok'; then
  echo "FAIL uring-cancel-selftest" >&2
  exit 1
fi

echo "=== uring-read-cancel-selftest"
set +e
out="$(MYOS_TEST=1 MYOS_URING_READ_CANCEL_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'myos-uring-read-cancel-ok'; then
  echo "FAIL uring-read-cancel-selftest" >&2
  exit 1
fi

echo "=== target-linux"
set +e
out="$(MYOS_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod14-linux-target-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -8
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'meta-image-linux-ok'; then
  echo "FAIL target-linux" >&2
  exit 1
fi
echo "=== os-specific-linux"
set +e
out="$(MYOS_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod82-linux-target-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -8
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'Run()=1' || ! echo "$out" | grep -q 'meta-image-linux-ok'; then
  echo "FAIL os-specific-linux" >&2
  exit 1
fi

echo "=== target-mismatch-windows"
set +e
out="$(MYOS_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod14-win-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'target mismatch: windows/amd64'; then
  echo "FAIL target-mismatch-windows" >&2
  exit 1
fi

echo "=== bad-manifest"
badmanifest=$(mktemp)
printf '{"version":99,"entries":[]}' > "$badmanifest"
set +e
out="$(MYOS_TEST=1 MYOS_MANIFEST="$badmanifest" MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
rm -f "$badmanifest"
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'unsupported MyOS manifest version 99'; then
  echo "FAIL bad-manifest" >&2
  exit 1
fi

echo "=== bad-abidigest"
badabidigest=$(mktemp)
printf '{"version":1,"abi_digest":"deadbeef","entries":[]}' > "$badabidigest"
set +e
out="$(MYOS_TEST=1 MYOS_MANIFEST="$badabidigest" MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
rm -f "$badabidigest"
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'manifest ABI digest mismatch'; then
  echo "FAIL bad-abidigest" >&2
  exit 1
fi

echo "=== bad-buildid"
badbid=$(mktemp)
printf '{"version":1,"build_id":"deadbeef/cafebabe","entries":[]}' > "$badbid"
set +e
out="$(MYOS_TEST=1 MYOS_MANIFEST="$badbid" MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
rm -f "$badbid"
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'manifest build ID deadbeef/cafebabe does not match host'; then
  echo "FAIL bad-buildid" >&2
  exit 1
fi

echo "=== bad-abi-sig"
set +e
out="$(MYOS_TEST=1 MYOS_BAD_SIG=runtime.makeslice MYOS_IMAGE="$ROOT/research/proto/build/mod8-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'ABI signature mismatch for runtime.makeslice'; then
  echo "FAIL bad-abi-sig" >&2
  exit 1
fi

echo "=== abi-mismatch"
set +e
out="$(MYOS_TEST=1 MYOS_IMAGE="$ROOT/research/proto/build/mod14-abi-bad.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | tail -5
if [ $rc -eq 0 ] || ! echo "$out" | grep -q 'ABI mismatch: image go1.25.0/amd64 host go1.27.5/amd64'; then
  echo "FAIL abi-mismatch" >&2
  exit 1
fi

echo "=== hot-update"
set +e
out="$(MYOS_TEST=1 MYOS_ROUTE_TEST=1 MYOS_UNLOAD_TEST=1 MYOS_IMAGES="$ROOT/research/proto/build/mod79a-meta.myx,$ROOT/research/proto/build/mod79b-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out"
if [ $rc -ne 0 ] || ! echo "$out" | grep -q 'module-hot-update-ok' || ! echo "$out" | grep -q 'hot-busy-ok' || ! echo "$out" | grep -q 'hot-retire-ok' || ! echo "$out" | grep -q 'module-route-table-ok' || ! echo "$out" | grep -q 'module-physical-unload-ok' || ! echo "$out" | grep -q 'hot-gen2-after-unload=2'; then
  echo "FAIL hot-update" >&2
  exit 1
fi

echo "=== cross-gen-type-itab"
set +e
out="$(MYOS_TEST=1 MYOS_IMAGES="$ROOT/research/proto/build/mod85a-meta.myx,$ROOT/research/proto/build/mod85b-meta.myx" "$LOADER" 2>&1)"
rc=$?
set -e
echo "$out" | grep -E 'hot-gen1-type|hot-gen2-type|hot-gen1-itab|hot-gen2-itab|module-hot-update-ok' | tail -6
t1="$(echo "$out" | sed -n 's/^hot-gen1-type=//p' | head -1)"
t2="$(echo "$out" | sed -n 's/^hot-gen2-type=//p' | head -1)"
i1="$(echo "$out" | sed -n 's/^hot-gen1-itab=//p' | head -1)"
i2="$(echo "$out" | sed -n 's/^hot-gen2-itab=//p' | head -1)"
if [ $rc -ne 0 ] || [ -z "$t1" ] || [ "$t1" != "$t2" ] || [ -z "$i1" ] || [ "$i1" != "$i2" ]; then
  echo "FAIL cross-gen-type-itab t1=$t1 t2=$t2 i1=$i1 i2=$i2" >&2
  exit 1
fi
echo "cross-gen-type-itab-ok"

echo "=== module-ctl-demo (5 repeats)"
for rep in 1 2 3 4 5; do
  set +e
  out="$("$LOADER" ctl "$ROOT/research/verify/module-ctl-demo.txt" 2>&1)"
  rc=$?
  set -e
  if [ "$rep" = "1" ]; then
    echo "$out" | grep -E 'run gen|error:|unload gen|route |acquire|release|call gen' | tail -30
  fi
  for pat in 'run gen 2: myos/mod79.Run() = 2' 'error: generation busy' 'error: unload refused: module still has references' 'run gen 1: myos/mod79.Run() = 1' 'unload gen 2: ok (mapping released)' 'run route api -> gen 3: myos/mod79.Run() = 2' 'run route admin -> gen 4: myos/mod79.Run() = 1' 'route api rolled back -> gen 3' 'acquire route api: gen 3 refs=1' 'release route api: gen 3 refs=0'; do
    if ! echo "$out" | grep -qF "$pat"; then echo "FAIL module-ctl-demo (rep $rep) missing: $pat" >&2; exit 1; fi
  done
  t5="$(echo "$out" | sed -n 's/^call gen 5 myos\/mod85\.Type(0,0) = //p' | head -1)"
  t6="$(echo "$out" | sed -n 's/^call gen 6 myos\/mod85\.Type(0,0) = //p' | head -1)"
  i5="$(echo "$out" | sed -n 's/^call gen 5 myos\/mod85\.Itab(0,0) = //p' | head -1)"
  i6="$(echo "$out" | sed -n 's/^call gen 6 myos\/mod85\.Itab(0,0) = //p' | head -1)"
  if [ $rc -ne 0 ] || [ -z "$t5" ] || [ "$t5" != "$t6" ] || [ -z "$i5" ] || [ "$i5" != "$i6" ]; then
    echo "FAIL module-ctl-demo (rep $rep) type/itab t5=$t5 t6=$t6 i5=$i5 i6=$i6" >&2
    exit 1
  fi
done
echo "module-ctl-demo-ok"

echo "=== live-demo"
set +e
out="$("$LOADER" live 100 8 2>&1)"
rc=$?
set -e
echo "$out" | grep -E 'live-demo-started|hot-update|unload gen|retire gen|live-demo-ok' | tail -12
for pat in 'live-demo-ok ticks=8' 'hot-update: gen 3 -> route api: new=1 rollback=2 new-again=1' 'unload gen 2: ok (mapping released)' 'retire gen 1 while refs=1 -> generation busy'; do
  if ! echo "$out" | grep -qF "$pat"; then echo "FAIL live-demo missing: $pat" >&2; exit 1; fi
done
if [ $rc -ne 0 ]; then echo "FAIL live-demo rc=$rc" >&2; exit 1; fi
echo "live-demo-ok"

echo "all linux-native tests passed"
