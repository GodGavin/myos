# MyOS native module prototype

This repository contains the MyOS native-module prototype and its Linux CI.

## What this is

- A pure-Go business module is built once into a self-contained `.myx` image.
- The same `.myx` file is loaded on Windows/amd64 and Linux/amd64; the module code is native amd64 and runs on the host Go runtime.
- The host owns the Go runtime, scheduler, GC, heap, netpoll, standard library and OS platform; the module does not create a per-module runtime/process/thread.
- Hosts and loaders are per-OS; the module imports are symbolic names + ABI and are bound to the host export table at load time.

## Linux and Windows CI

`.github/workflows/linux-native.yml` runs on `ubuntu-latest` and `.github/workflows/windows-native.yml` runs on `windows-latest`. Both:

1. download the upstream Go 1.26.0 source;
2. copy the MyOS-specific Go files (`cmd/myosmeta`, `cmd/myosmetalinux`, `cmd/myosimage2`, `runtime/myos_register.go`, `os/file_windows.go`);
3. build the patched Go toolchain and the per-OS loader (`myosmetalinux` on Linux, `myosmeta.exe` on Windows);
4. run the `.myx` images natively.

Both test scripts require `module-interface-canonical-ok` for `mod46`, i.e. the host loader must obtain the itab from `runtime.getitab(module interface type, host implementation type)`, not from the host interface fallback.

The verified images are:

`mod8 mod30 mod31 mod32 mod14 mod33 mod35 mod36 mod37 mod38 mod39 mod40 mod41 mod42 mod44 mod45 mod46 mod47 mod51 mod52 mod53 mod54 mod55 mod56 mod57 mod58 mod59 mod60 mod61 mod62 mod63 mod64 mod65 mod66 mod67 mod68 mod69 mod70 mod71 mod72 mod73 mod74 mod75 mod76 mod77 mod78 mod79a mod79b mod80 mod81 mod84 mod86 mod87 mod88 mod89 mod90 mod91 mod92 mod93`.

G7 compute/I/O targets: PASS (Linux 0.993/1.008, Windows 1.008/1.001; mod86 compute >=0.97, mod88 I/O >=0.90).

Verified runs: Linux [51767699082](https://github.com/GodGavin/myos/actions/runs/51767699082), Windows [51767717563](https://github.com/GodGavin/myos/actions/runs/51767717563).

- `mod46`: module-defined interface type × host implementation obtains the itab from `runtime.getitab`; output `module-interface-canonical-ok`.
- `mod53`: module-defined interface × module implementation through the compiler-generated static itab (`go:itab.*`), including `R_METHODOFF` method tables and a value-receiver method wrapper; output `module-iface-static-itab-ok`. The loader also resolves `runtime.getitab(module interface, module impl)` through the UncommonType method table and calls `itab.Fun[0]`; output `getitab-call=42`, `module-iface-getitab-ok`.
- `mod54`: module implementation × host interface — the host loader obtains the itab with `runtime.getitab(host interface mod46.I, module type T)` and calls `Fun[0]`; output `host-iface-call=42`, `module-impl-host-iface-ok`.
- `mod55`: module code directly uses the predefined `error` interface (`var e error = myErr{}`); the image imports `type:error` from the host export table and uses a compiler-generated `go:itab.*,error` static itab; output `Run()=1`, `module-error-iface-ok`.
- `mod56`: multi-method module interface with one exported and one unexported method; verifies the 2-entry static itab, the 2-method UncommonType table, and `runtime.getitab(module I, module impl)` with calls through `Fun[0]`/`Fun[1]`; output `Run()=83`, `getitab methods=41,42`, `module-multi-iface-ok`.
- `mod57`: module type implements `fmt.Stringer` and the module calls `fmt.Sprintf("%s", s)`; the host `fmt` runs the interface assertion and calls back into the module `String()` method; verifies `type:func() string`, `type:fmt.Stringer`, `type:[]interface {}`, `fmt.Sprintf`, `runtime.zerobase`, `runtime.nilinterequal` exports; output `Run()=1`, `module-fmt-stringer-ok`.
- `mod58`: module type assertion `var x any = T{}; i, ok := x.(I)`; the loader keeps data imports out of trampolines, registers module `go:itab.*` in `md.itablinks` so `getitab` returns the static itab, and exports the `runtime.typeAssert` machinery; output `Run()=42`, `module-any-iface-assert-ok`.
- `mod59`: multi-case interface type switch (`switch v := x.(type) { case int; case I; default }`) through `runtime.interfaceSwitch` and `runtime.emptyInterfaceSwitchCache`; output `Run()=1008`, `module-type-switch-ok`.
- `mod60`: failed type assertion `var x any = T{}; _ = x.(I)`; the loader recovers the panic and verifies the `TypeAssertionError` text `interface conversion: mod60.T is not mod60.I: missing method M`; output `module-assert-panic-ok`.
- `mod61`: module struct `T{V int; s string}` formatted by the host `fmt` reflect path (`fmt.Sprintf("%v", T{V:7,s:"x"})` = `"{7 x}"`); output `Run()=5`, `module-reflect-fmt-ok`; adds `runtime.memequal` host export.
- `mod62`: module type name via `fmt.Sprintf("%T", T{})` (expects `"mod62.T"`); host reflect reads module type `Str`/pkg path/name data; output `Run()=7`, `module-reflect-typename-ok`; adds `runtime.zeroVal` host export.
- `mod63`: module directly imports `reflect` and calls `reflect.TypeOf(T{})` + `PkgPath()/Name()`; fork adds `reflect/myos_alias.go` (flag alias + noinline wrappers), loaders export `reflect.TypeOf`, the `reflect.flag.*` methods and reflect type descriptors; output `Run()=11`, `module-reflect-import-ok`.
- `mod64`: host fmt/reflect prints struct field names via `%+v` for a module struct (`{V:7 s:x}`); output `Run()=9`, `module-reflect-fieldnames-ok`.
- `mod65`: host fmt/reflect formats a module pointer type name (`%T` → `*mod65.T`) and a slice (`%v` → `[1 2 3]`); adds `type:[]int` and `runtime.convTslice` exports; output `Run()=15`, `module-reflect-ptr-slice-ok`.
- `mod66`: generic module init execution — the loader finds `<pkg>..inittask`, calls `runtime.MyOSRunInitTask`, and runs all compiler-generated init functions in order before the entry; output `module-init-task=2`, `Run()=42`, `module-multi-init-ok`.
- `mod67`: multi-object module image and multi-package init dependency order — `myosimage2` accepts comma-separated objects; the loader orders `<pkg>..inittask` tasks by `R_INITORDER` (type 99) and runs each via `runtime.MyOSRunInitTask`; output `module-init-task=2`, `Run()=42`, `module-multi-package-init-ok`.
- `mod68`: more standard-library calls — `sort.Ints`, `strings.Split`, `bytes.Equal`, `strconv.Atoi`; output `Run()=47`, `module-stdlib-sort-ok`.
- `mod69`: host stdlib calls back into a module closure — `sort.Slice(a, func(i, j int) bool { ... })` sorts `[5,2,9,1]` into `[1,2,5,9]`; output `Run()=1259`, `module-sort-slice-callback-ok`.
- `mod70`: host named struct with unexported fields and pointer-receiver methods — module stack `var b strings.Builder`, `WriteString`/`WriteByte`/`Len`; output `Run()=3`, `module-strings-builder-ok`.
- `mod71`: host value type with value-receiver methods — `time.Unix(1700000000,0).UTC()` and `Year/Day/Hour/Minute/Second`; output `Run()=2092`, `module-time-methods-ok`.
- `mod72`: module heap allocation of a host type plus module global GC root — `Save` stores `&time.Unix(...).UTC()` into `var saved *time.Time`; loader runs `runtime.GC()` then `Run` returns `saved.Year()=2023`; output `module-heap-gc-root-ok`.
- `mod73`: module-defined `Node` heap object with exact GC data — `Next`/`When` pointer fields survive two `runtime.GC()` calls plus 20000-slot allocation pressure; output `Run()=2072`, `module-custom-type-gc-ok`.
- `mod74`: module `Holder` with interface/slice/pointer fields — its GC bitmap keeps `Any any`, `Sl []int`, `P *Node`, `T *time.Time` alive across GC plus allocation pressure; interface assertion after GC works; output `Run()=2116`, `module-complex-type-gc-ok`.
- `mod75`: module directly uses `os` file APIs — `os.CreateTemp(".", "myos75-*")`, `(*File).Write("hello")`, `Close`, `os.ReadFile`, `os.Remove`; output `Run()=105`, `module-file-io-ok`. Adds `os`/`sync/atomic` host exports and fork aliases for unexported `os.dirInfo`/`atomic.noCopy`; Windows regular files use the `FILE_FLAG_OVERLAPPED`/runtime IOCP path, and Linux regular files use the io_uring backend (CI output `io-uring submits=3 completions=3`).
- `mod76`: module directly uses `reflect.Value` methods — `reflect.ValueOf(42)`, `v.Int()`, `v.String()`; output `Run()=53`, `module-reflect-value-ok`.
- Shared loader core: automatic host symbol/type exports, `.myx` parsing, init ordering, relocation, runtime layout and moduledata construction live in `cmd/myoscore`; module-specific data patches for mod14/33/35/36/40/41/45/47 were removed after rebuilding images with the current builder. Linux regular files use io_uring; Windows regular files use `FILE_FLAG_OVERLAPPED`/runtime IOCP.
- Full stdlib host: fork `cmd/link` adds `-myoskeepall`; `gen-stdlib-imports.sh` blank-imports the complete non-internal standard library and hosts build with `-ldflags=-myoskeepall`. Host loader now relies on automatic symbol/type exports for standard-library calls (35 manual stdlib function exports removed); module-specific data patches for mod14/33/35/36/40/41/45/47 were removed after rebuilding images with the current builder.
- Build-time manifest: fork `cmd/link` adds `-myosmanifest` to emit all text/data ABI versions plus `type:` descriptors (PE addresses normalized to RVA); the loader prefers ABIInternal text symbols, reads `<host>.myosmanifest`, and the two loaders no longer carry manual `type:` entries (43 removed per side) or manual runtime entries (38 removed per side). The manual export table is reduced to only the two synthetic equal symbols `runtime.memequal64·f` and `runtime.interequal·f`.

Repository scope: this repository currently contains the minimal CI set (MyOS-specific Go source files, the 44 `.myx` images, docs, workflows and test scripts). The full module source corpus and verification tools remain in the local workspace and have not all been pushed yet.

## Current status and limits

The prototype has verified same-SHA256 `.myx` loading on Windows/Linux for the modules above, plus module init/main, type assertions, host interface/itab dispatch, a module-defined interface type obtaining a canonical itab from a host implementation, goroutines, channels, maps, select, panic/recover, defer, generics and module global-data GC roots.

Host exports are now automatic for symbols present in the host binary and for runtime typelinks types (shared `cmd/myoscore` package); the manual table remains a fallback while the build-time manifest and full standard-library host retention are implemented.

Full Go type-signature ABI verification is implemented: the compiler records each function's canonical Go type symbol, the host manifest includes `sig` (covered by `abi_digest`), `.myx` images carry import signature records, and the loader rejects missing/mismatched signatures. Linker-direct `.myx` output is implemented: `cmd/link -myosout` emits the module container from the same link that produces pclntab/rodata, using module object files for text/data/relocs and the loader for import type-signature identities. Ordinary-file pending I/O cancellation is covered on Linux by a deterministic io_uring O_DIRECT + IOSQE_ASYNC read-cancel self-test; on Windows, local NTFS read IRPs are not cancellable via CancelIoEx (documented), so deterministic cancellation uses the named-pipe IOCP test and close/error/short-read tests. Cross-generation type and itab identity is implemented: identical `myos/` types are canonicalized by `typesEqual`, static type/itab references are rewritten after registration (type-slot rewrite beyond the 2GB PC-relative range), and mod85a/b show equal type and itab pointers across generations. Still incomplete: G8 new-OS port and G9 Go-version upgrade.

## Documents

- [MyOS原始要求.md](MyOS原始要求.md)
- [MyOS原生模块技术规格书.md](MyOS原生模块技术规格书.md)
- [MyOS原生模块原型验证报告.md](MyOS原生模块原型验证报告.md)
- [MyOS宿主加载与运行时复用专项技术方案.md](MyOS宿主加载与运行时复用专项技术方案.md)
- [MyOS宿主加载实现日志与跨OS移植指南.md](MyOS宿主加载实现日志与跨OS移植指南.md)
