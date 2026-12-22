# MyOS native module prototype

This repository contains the MyOS native-module prototype and its Linux CI.

## What this is

- A pure-Go business module is built once into a self-contained `.myx` image.
- The same `.myx` file is loaded on Windows/amd64 and Linux/amd64; the module code is native amd64 and runs on the host Go runtime.
- The host owns the Go runtime, scheduler, GC, heap, netpoll, standard library and OS platform; the module does not create a per-module runtime/process/thread.
- Hosts and loaders are per-OS; the module imports are symbolic names + ABI and are bound to the host export table at load time.

## Linux CI

`.github/workflows/linux-native.yml` runs on `ubuntu-latest`:

1. downloads the upstream Go 1.26.0 source;
2. copies the MyOS-specific Go files (`cmd/myosmeta`, `cmd/myosmetalinux`, `cmd/myosimage2`, `runtime/myos_register.go`, `os/file_windows.go`);
3. builds the patched Go toolchain and `myosmetalinux`;
4. runs the `.myx` images natively with `MYOS_TEST=1 MYOS_IMAGE=...`.

The verified images are:

`mod8 mod30 mod31 mod32 mod14 mod33 mod35 mod36 mod37 mod38 mod39 mod40 mod41 mod42 mod44 mod45 mod46 mod47 mod51 mod52`.

Verified run: [51038974918](https://github.com/GodGavin/myos/actions/runs/51038974918) on `ubuntu-latest` (all 20 images passed natively).

Repository scope: this repository currently contains the minimal Linux CI set (MyOS-specific Go source files, the 20 `.myx` images, docs, workflow and test script). The full module source corpus and verification tools remain in the local workspace and have not all been pushed yet.

## Current status and limits

The prototype has verified same-SHA256 `.myx` loading on Windows/Linux for the modules above, plus module init/main, type assertions, host interface/itab dispatch, goroutines, channels, maps, select, panic/recover, defer, generics and module global-data GC roots.

Still incomplete: canonical type metadata/GC roots/reflect, full module-defined interface/itab and type identity, complete standard library/ABI export table, Linux transparent io_uring `os.File`, cross-OS hot update/rollback/retire/unload, and G7 performance targets.

## Documents

- [MyOS原始要求.md](MyOS原始要求.md)
- [MyOS原生模块技术规格书.md](MyOS原生模块技术规格书.md)
- [MyOS原生模块原型验证报告.md](MyOS原生模块原型验证报告.md)
- [MyOS宿主加载与运行时复用专项技术方案.md](MyOS宿主加载与运行时复用专项技术方案.md)
- [MyOS宿主加载实现日志与跨OS移植指南.md](MyOS宿主加载实现日志与跨OS移植指南.md)
