# MyOS 原生模块原型 / MyOS Native Module Prototype

[中文](#中文) | [English](#english)

---

## 中文

### 项目简介

- 一个纯 Go 业务模块**只构建一次**，得到自包含的 `.myx` 镜像；同一份字节在 Linux/amd64 与 Windows/amd64 宿主上加载运行，模块执行原生 amd64 机器码。
- 宿主拥有唯一的 Go Runtime、调度器、GC、堆、netpoll、标准库与 OS 平台；模块不创建每模块进程/线程/独立 Runtime。
- 宿主与 loader 按 OS 构建；模块 import 是「符号名 + ABI + Go 类型签名」，加载时绑定到宿主导出表，缺失或不匹配即拒绝加载。
- 宿主提供单进程模块管理命令（`ctl <script>`）：加载、热更新、切换、回滚、命名路由、引用计数、排空、退役、受限物理卸载。

### 开始使用

**完整 demo 使用说明（从编译到 CLI 命令）：[MyOS模块管理Demo使用指南.md](<MyOS模块管理Demo使用指南.md>)**

5 分钟快速体验（仓库已自带宿主、镜像与 demo 脚本，在仓库根目录执行）：

```bat
rem Windows：一次性跑完 15 步 demo
research\verify\bin\myosmeta.exe ctl research\verify\module-ctl-demo.txt
rem Windows：持续运行 demo（默认每 1000ms 一个 tick，Ctrl+C 退出）
research\verify\bin\myosmeta.exe live
```

```bash
# Linux：一次性跑完 15 步 demo
research/verify/bin/myosmetalinux ctl research/verify/module-ctl-demo.txt
# Linux：持续运行 demo（Ctrl+C 退出）
research/verify/bin/myosmetalinux live
```

```bash
# macOS（darwin/amd64 宿主；Apple Silicon 可用 Rosetta 2 运行）
research/verify/bin/myosmetadarwin ctl research/verify/module-ctl-demo.txt
research/verify/bin/myosmetadarwin live
```

- demo 脚本：[research/verify/module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>)
- 完整参考输出：[research/verify/module-ctl-demo.out](<research/verify/module-ctl-demo.out>)
- **持续运行 demo**：`live`（或 `ctl research/verify/module-ctl-live.txt`）在同一进程内持续服务 `api`/`admin` 路由，每 4 个 tick 执行一次完整热更新（加载新代 → 切换 → 回滚验证 → 再切换 → 排空/退役/物理卸载旧代），每 7 个 tick 演示“持有引用时退役返回 Busy”，默认无限运行直到 Ctrl+C；`live <ms> <cycles>` 可跑固定次数（如 `live 100 8` → `live-demo-ok ticks=8`）。
- **交互式 `ctl`**：`myosmeta.exe ctl`（不带脚本参数）进入 `myos> ` 提示符，手工输入命令直到 `quit`/`exit` 或 Ctrl+D。
- 从源码构建（fork 工具链 → 宿主 loader → 镜像）见[使用指南第 3 节](<MyOS模块管理Demo使用指南.md>)；CLI 命令全集与错误语义见第 5 节。
- 自动化验证：`run-windows-native.ps1` / `run-linux-native.sh` / `run-darwin-native.sh` 的 `module-ctl-demo` 与 `live-demo` 步骤会运行并检查关键标记，输出 `module-ctl-demo-ok` / `live-demo-ok`。

### 模块管理 Demo

15 步 demo 依次演示：

1. `load` / `activate` / `run` 加载并运行 gen1（`mod79a`，`Run()=1`）；
2. `update` 热更新到 gen2（`mod79b`，`Run()=2`）、`rollback`、`switch`；
3. `acquire` 后 `retire` 返回 `generation busy`；`release`/`drain`/`retire` 成功；
4. `hold` 注册宿主侧隐藏 `uintptr` 引用后 `unload` 被拒（安全退役，映射保留，仍可 `run`）；`drop` 后对干净代 gen2 物理卸载成功；
5. 命名路由 `route set/switch/rollback/run/acquire/release`；
6. 跨代 `myos/mod85.Type` / `Itab` 指针两代相等；
7. 最终 `list` / `status`。

命令全集：`load`、`update`、`activate`、`switch`、`rollback`、`run`、`acquire`、`release`、`drain`、`retire`、`hold`、`drop`、`unload`、`list`、`status`、`route list|set|switch|rollback|acquire|release|run`、`call`、`echo`、`sleep`、`help`。

### 当前状态与限制

- 60+ 可移植 `.myx` 镜像在 Linux/Windows 上同 SHA256 加载；清单与逐项验证点见 [MyOS模块语料清单.md](<MyOS模块语料清单.md>)。
- 已实现：完整 Go 类型签名 ABI 校验、链接器直出 `.myx`（`-myosout`）、普通文件 pending 取消（Linux io_uring 确定性自测；Windows 本地 NTFS 读不可由 `CancelIoEx` 取消，已记录平台边界）、跨代类型/itab 身份、`ctl` 模块管理命令、`live` 持续 demo、**macOS（darwin/amd64）宿主**（G8，真实 macOS CI 验证）、G7 吞吐比（`native ns/op ÷ module ns/op`，7 轮中位数；目标计算 0.97 / I/O 0.90）。
- 未完成：**G9 Go 版本升级（进行中）**。进展：Go 1.27.5 源码 + fork 已能构建出完整 Windows 工具链（`make.bat` 成功）；fork linker 可用 `-myosout` 直出 1.27 `.myx`（`mod79a-1275.myx`）；1.27 宿主可编译并加载到 `BuildModuleData`/`MyOSRegisterModule`。已适配：`runtime/myos_register.go`（`moduleTypelinks`、`itaboffset/itabsize`、`typemap` 改为 `*_type` 键）、1.27 `deadcode.go` 仅加 `-myoskeepall`、`encoding/json` 缓存清理加 `goexperiment.jsonv2` 构建标签（1.27 默认启用 jsonv2）、`os/file_windows.go` 的 `shouldUseOverlapped` 移植、1.27 自带 `fd_mutex.go` 已含 `readWriteLock` 修复。剩余：loader 的 `moduledata` 镜像仍是 1.26 布局（1.27 新增 `typedesclen`/`itaboffset`/`itabsize`，`moduledata` 字段偏移变化，当前在 `modulesinit` 崩溃）；需按 1.27 `STYPE` 连续布局（`typedesclen`/`itaboffset`）重建模块 types 区域并适配重定位/typecanon。Go 1.26 主线保持全绿；1.27 未验证、不宣称可用。G8 新 OS 宿主已由 macOS（darwin/amd64）宿主验证：`research/verify/bin/myosmetadarwin` + `.myosmanifest`，`darwin-native` CI（`macos-15-intel`）在真实 macOS 上构建 fork 工具链与宿主，跑通 60 个可移植镜像（`meta-image-darwin-ok`）、dynamic-load、unload-refuse、typed-unload ×5、target mismatch、负向 manifest/ABI 测试、hot-update + route table、cross-gen-type-itab、`module-ctl-demo`（5 次）、`live-demo`。
- 物理卸载是**受限能力**：运行时证明无 goroutine PC、无 GC 可见指针槽引用（全局/堆/loader 持有引用）后才解除映射；堆中指针对象按 GC 指针位图精确扫描，noscan 对象保守扫描但跳过末尾 padding 字，`hold`/`unloadTestSlice` 把引用放在指针槽中。隐藏的原始 `uintptr`（noscan 内存）不在可证明范围内（见 `MyOS原始要求.md` §7）。
- 已修复的健壮性问题：`unload gen 2` 误拒（复用堆槽 padding 旧地址，已用精确扫描消除；`module-ctl-demo` 本地连续 40 次通过，CI 对 demo 重复 5 次）；`typed-unload mod84` 死锁（`internal/poll.(*FD).readWriteLock` 在等待写锁期间 fd 被关闭时泄漏读锁/引用，导致 `Close` 永久等待 `csema`；已修复并循环 150 次通过）；`MyOSModuleInUse` 访问已回收 `moduledata` 崩溃（pin + 扫描期间保留 loader 引用 + 拒绝后恢复）。
- 已知平台边界：Windows 本地 NTFS 普通文件 pending 读不可由 `CancelIoEx` 取消（确定性取消自测在 Linux io_uring 上运行）；macOS 无 io_uring（`MyOSUringStats` 返回 false，文件 I/O 走 darwin 原生系统调用）；macOS 宿主为 darwin/amd64，OS-targeted 的 `windows/amd64`、`linux/amd64` 镜像在 macOS 上按设计被拒绝（`target mismatch`）；G9 Go 版本升级最后处理。
- 最近一次三端全绿 CI（commit `d7f6a50b`，含 macOS 宿主二进制/文档；代码与 `e9651755` 相同）：Linux [51836112010](https://github.com/GodGavin/myos/actions/runs/51836112010)、Windows [51836112000](https://github.com/GodGavin/myos/actions/runs/51836112000)、macOS [51836111986](https://github.com/GodGavin/myos/actions/runs/51836111986)；`e9651755` 也全绿（Linux [51833942666](https://github.com/GodGavin/myos/actions/runs/51833942666)、Windows [51833942654](https://github.com/GodGavin/myos/actions/runs/51833942654)、macOS [51833942697](https://github.com/GodGavin/myos/actions/runs/51833942697)）。

### 文档

- [MyOS模块管理Demo使用指南.md](<MyOS模块管理Demo使用指南.md>)（从编译到 CLI 命令的完整 demo 流程）
- [MyOS模块语料清单.md](<MyOS模块语料清单.md>)（镜像清单、哈希与逐项验证点）
- [MyOS原始要求.md](<MyOS原始要求.md>)（唯一验收基线）
- [MyOS原生模块技术规格书.md](<MyOS原生模块技术规格书.md>)
- [MyOS原生模块原型验证报告.md](<MyOS原生模块原型验证报告.md>)
- [MyOS宿主加载与运行时复用专项技术方案.md](<MyOS宿主加载与运行时复用专项技术方案.md>)
- [MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>)

---

## English

### What this is

- A pure-Go business module is built **once** into a self-contained `.myx` image; the same bytes load and run on Linux/amd64 and Windows/amd64 hosts, and the module executes native amd64 machine code.
- The host owns the single Go runtime, scheduler, GC, heap, netpoll, standard library and OS platform; there is no per-module process/thread/runtime.
- Hosts and loaders are built per OS; module imports are `symbol name + ABI + Go type signature` and are bound to the host export table at load time; missing or mismatched entries are rejected.
- The host exposes a single-process module-management command mode (`ctl <script>`): load, hot update, switch, rollback, named routes, caller refs, drain, retire and restricted physical unload.

### Getting Started

**Full demo guide (build → CLI commands): [MyOS模块管理Demo使用指南.md](<MyOS模块管理Demo使用指南.md>)** (Chinese; commands and outputs are language-neutral).

Five-minute quick start (host, images and demo script are already in the repository; run from the repository root):

```bat
rem Windows: one-shot 15-step demo
research\verify\bin\myosmeta.exe ctl research\verify\module-ctl-demo.txt
rem Windows: long-running demo (one tick per 1000ms, Ctrl+C to stop)
research\verify\bin\myosmeta.exe live
```

```bash
# Linux: one-shot 15-step demo
research/verify/bin/myosmetalinux ctl research/verify/module-ctl-demo.txt
# Linux: long-running demo (Ctrl+C to stop)
research/verify/bin/myosmetalinux live
```

```bash
# macOS (darwin/amd64 host; Apple Silicon can run it under Rosetta 2)
research/verify/bin/myosmetadarwin ctl research/verify/module-ctl-demo.txt
research/verify/bin/myosmetadarwin live
```

- Demo script: [research/verify/module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>)
- Full reference output: [research/verify/module-ctl-demo.out](<research/verify/module-ctl-demo.out>)
- **Long-running demo**: `live` (or `ctl research/verify/module-ctl-live.txt`) keeps serving the `api`/`admin` routes in one process, performs a full hot update every 4 ticks (load new generation → switch → rollback check → switch again → drain/retire/physical unload of the old generation), and demonstrates a Busy retire while a reference is held every 7 ticks. With default `cycles=0` it runs until Ctrl+C; `live <ms> <cycles>` runs a fixed number of ticks (e.g. `live 100 8` → `live-demo-ok ticks=8`).
- **Interactive `ctl`**: `myosmeta.exe ctl` (no script argument) shows a `myos> ` prompt and keeps accepting commands until `quit`/`exit` or Ctrl+D.
- Building from source (fork toolchain → host loader → images) is covered in section 3 of the guide; the complete command reference and error semantics are in section 5.
- Automated check: the `module-ctl-demo` and `live-demo` steps in `run-windows-native.ps1` / `run-linux-native.sh` / `run-darwin-native.sh` run and validate the key markers and print `module-ctl-demo-ok` / `live-demo-ok`.

### Module Management Demo

The 15-step demo covers:

1. `load` / `activate` / `run` for gen1 (`mod79a`, `Run()=1`);
2. `update` to gen2 (`mod79b`, `Run()=2`), `rollback`, `switch`;
3. `acquire` then `retire` returns `generation busy`; `release`/`drain`/`retire` succeed;
4. `hold` registers a hidden host-side `uintptr` reference, so `unload` is refused (safe retire, mapping retained, still callable); after `drop`, physical unload of the clean gen2 succeeds;
5. named routes: `route set/switch/rollback/run/acquire/release`;
6. cross-generation `myos/mod85.Type` / `Itab` pointers are equal;
7. final `list` / `status`.

Command set: `load`, `update`, `activate`, `switch`, `rollback`, `run`, `acquire`, `release`, `drain`, `retire`, `hold`, `drop`, `unload`, `list`, `status`, `route list|set|switch|rollback|acquire|release|run`, `call`, `echo`, `sleep`, `help`.

### Current Status and Limits

- 60+ portable `.myx` images load with identical SHA256 on Linux/Windows; see [MyOS模块语料清单.md](<MyOS模块语料清单.md>) for the list, hashes and per-module verification points.
- Implemented: full Go type-signature ABI verification, linker-direct `.myx` output (`-myosout`), ordinary-file pending I/O cancellation (deterministic Linux io_uring self-test; Windows local NTFS reads are not cancellable via `CancelIoEx` — documented platform boundary), cross-generation type/itab identity, `ctl` module-management commands, the `live` continuous demo, the **macOS (darwin/amd64) host** (G8, verified on a real macOS runner), G7 throughput ratios (`native ns/op ÷ module ns/op`, 7-trial median; targets 0.97 compute / 0.90 I/O).
- Not yet complete: **G9 Go-version upgrade (in progress)**. Progress: Go 1.27.5 source + fork builds a complete Windows toolchain (`make.bat` succeeds); the fork linker emits a 1.27 `.myx` via `-myosout` (`mod79a-1275.myx`); the 1.27 host compiles and loads up to `BuildModuleData`/`MyOSRegisterModule`. Ported: `runtime/myos_register.go` (`moduleTypelinks`, `itaboffset/itabsize`, `typemap` keyed by `*_type`), 1.27 `deadcode.go` with only the `-myoskeepall` addition, `encoding/json` cache purge with `goexperiment.jsonv2` build tags (1.27 enables jsonv2 by default), the `shouldUseOverlapped` port in `os/file_windows.go`, and 1.27 `fd_mutex.go` (which already contains the `readWriteLock` fix). Remaining: the loader `moduledata` mirror is still the 1.26 layout (1.27 adds `typedesclen`/`itaboffset`/`itabsize` and shifts field offsets; it currently crashes in `modulesinit`); the module types region must be rebuilt in the 1.27 `STYPE` contiguous layout (`typedesclen`/`itaboffset`) with matching relocation/typecanon changes. The Go 1.26 mainline stays green; 1.27 is not claimed as working. G8 new-OS extensibility is demonstrated by the macOS (darwin/amd64) host: `research/verify/bin/myosmetadarwin` + `.myosmanifest`; the `darwin-native` CI (`macos-15-intel`) builds the fork toolchain and host on real macOS and passes 60 portable images (`meta-image-darwin-ok`), dynamic-load, unload-refuse, typed-unload x5, target mismatch, negative manifest/ABI tests, hot-update + route table, cross-gen-type-itab, `module-ctl-demo` (5x) and `live-demo`.
- Restricted physical unload: the runtime unmaps only after proving there are no goroutine PCs, no GC-visible pointer-slot references (globals/heap/loader holds) and no pending I/O; pointer-containing heap objects are scanned via their GC pointer bitmap, noscan objects conservatively with the trailing padding word excluded, and `hold`/`unloadTestSlice` keep the reference in pointer-typed slots. A raw `uintptr` hidden in noscan memory is outside the provable set (see `MyOS原始要求.md` §7).
- Fixed robustness issues: the occasional false refusal of `unload gen 2` (stale heap padding; now precise pointer-slot scan; `module-ctl-demo` passed 40/40 locally and CI repeats the demo 5 times); the `typed-unload mod84` deadlock (`internal/poll.(*FD).readWriteLock` leaked the read lock/ref when the fd was closed while waiting for the write lock, so `Close` waited forever on `csema`; fixed and passed 150/150 runs); the `MyOSModuleInUse` crash on a collected `moduledata` (pin + loader reference kept during the scan + restore after refusal).
- Known platform boundaries: Windows local NTFS ordinary-file pending reads cannot be cancelled via `CancelIoEx` (the deterministic cancel self-test runs on Linux io_uring); macOS has no io_uring (`MyOSUringStats` returns false; file I/O uses native darwin syscalls); the macOS host is darwin/amd64 and rejects OS-targeted `windows/amd64` / `linux/amd64` images by design (`target mismatch`); the G9 Go-version upgrade is handled last.
- Latest all-green CI (commit `d7f6a50b`, with the macOS host binary/docs; same code as `e9651755`): Linux [51836112010](https://github.com/GodGavin/myos/actions/runs/51836112010), Windows [51836112000](https://github.com/GodGavin/myos/actions/runs/51836112000), macOS [51836111986](https://github.com/GodGavin/myos/actions/runs/51836111986); `e9651755` is green too (Linux [51833942666](https://github.com/GodGavin/myos/actions/runs/51833942666), Windows [51833942654](https://github.com/GodGavin/myos/actions/runs/51833942654), macOS [51833942697](https://github.com/GodGavin/myos/actions/runs/51833942697)).

### Documents

- [MyOS模块管理Demo使用指南.md](<MyOS模块管理Demo使用指南.md>) — full build-to-CLI demo guide
- [MyOS模块语料清单.md](<MyOS模块语料清单.md>) — image list, hashes and per-module verification points
- [MyOS原始要求.md](<MyOS原始要求.md>) — sole acceptance baseline
- [MyOS原生模块技术规格书.md](<MyOS原生模块技术规格书.md>) — technical specification
- [MyOS原生模块原型验证报告.md](<MyOS原生模块原型验证报告.md>) — verification report
- [MyOS宿主加载与运行时复用专项技术方案.md](<MyOS宿主加载与运行时复用专项技术方案.md>) — host loading / runtime reuse design
- [MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>) — implementation log and cross-OS porting guide

---

## 模块语料 / Module Corpus

- 中文：60+ 可移植镜像的清单、哈希校验、运行脚本与逐项验证点见 [MyOS模块语料清单.md](<MyOS模块语料清单.md>)。
- English: see [MyOS模块语料清单.md](<MyOS模块语料清单.md>) for the image list, hash list, run scripts and per-module verification points.
