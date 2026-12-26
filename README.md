# MyOS 原生模块原型 / MyOS Native Module Prototype

[中文](#中文) | [English](#english)

---

## 中文

### 项目简介

- 一个纯 Go 业务模块**只构建一次**，得到自包含的 `.myx` 镜像；同一份字节在 Linux/amd64 与 Windows/amd64 宿主上加载运行，模块执行原生 amd64 机器码。
- 宿主拥有唯一的 Go Runtime、调度器、GC、堆、netpoll、标准库与 OS 平台；模块不创建每模块进程/线程/独立 Runtime。
- 宿主与 loader 按 OS 构建；模块 import 是「符号名 + ABI + Go 类型签名」，加载时绑定到宿主导出表，缺失或不匹配即拒绝加载。
- 宿主提供单进程模块管理命令（`ctl <script>`）：加载、热更新、切换、回滚、命名路由、引用计数、排空、退役、受限物理卸载。

### 分支与 Go 版本

MyOS 按 Go 版本维护独立分支，便于跟踪 Go 升级并保留旧版本可复现环境：

| 分支 | Go 版本 | 说明 |
|---|---|---|
| `go1.26.0` | Go 1.26.0 | 1.26.0 维护分支：1.26 工具链/宿主/镜像/CI（含 macOS G8 宿主）；分支 CI 全绿 commit `54f21f09`（Linux [51929537322](https://github.com/GodGavin/myos/actions/runs/51929537322)、Windows [51929537304](https://github.com/GodGavin/myos/actions/runs/51929537304)、macOS [51929537294](https://github.com/GodGavin/myos/actions/runs/51929537294)） |
| `main` | Go 1.27.5（G9） | 跟踪最新已验证 Go 版本；当前三端 CI 全绿（见下方“当前状态与限制”） |

约定：升级 Go 前先从 `main` 切出当前版本分支（例如未来的 `go1.27.5`），再在 `main` 上升级；每个版本分支只构建/验证自己的 Go 版本（fork 源码、宿主、镜像与 CI 下载的 Go 源码版本一一对应），1.26 与 1.27 的镜像/宿主 ABI 互不通用（`go1.26.0/amd64` vs `go1.27.5/amd64`）。旧版本分支保留其 README 与验证记录，不回填新版本内容。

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

### Go 自带测试（上游测试套件）

除自研模块语料外，三端 CI 还运行 **Go 自带测试套件**（`go tool dist test`：标准库、runtime、cmd 工具链与特殊测试）；`main` 与 `go1.26.0` 两分支都执行：

```bash
bash research/verify/run-go-tests.sh                    # 默认：全部测试，仅排除两项上游 API 冻结检查
bash research/verify/run-go-tests.sh -run '^runtime$'   # 只跑指定测试
```

- 脚本自动定位 fork 工具链（`GOROOT` / `$RUNNER_TEMP/go` / `/tmp/go`），在 module 模式（`GO111MODULE=on`）、`CGO_ENABLED=0`、临时目录位于仓库外（`$RUNNER_TEMP`）下运行；三端 workflow 在 `.myx` 测试之后执行，`timeout-minutes: 240`。
- 唯一排除项：`cmd/api:check` 与 `cmd/relnote:check`（`cmd/api -check` / `cmd/relnote -check` 上游 API 冻结检查）。fork 有意在 `runtime`、`os`、`reflect`、`sync/atomic`、`encoding/json`（及 `/v2`）增加导出的 `MyOS*` 钩子（宿主 loader 需要），上游 API 冻结检查会把这些当作新增 API；`cmd/api`、`cmd/relnote` 的常规包测试仍作为 std 测试运行。其余测试全部真实运行。
- 为通过 Go 自带测试修复的 fork 问题：新增 fork 文件补 BSD 版权头、`gen-stdlib-imports.sh` 生成文件带版权头；`go/build` 依赖策略（`internal/poll/uring_linux.go` 用 `internal/strconv`、`os/file_windows.go` 不导入 `strings`）；Windows `debug.SetCrashOutput` 在重叠句柄上同步 `WriteFile` 失败（`runtime/debug/stack_windows.go` 对普通文件按路径同步重开）；**`MyOSAsyncFiles` 开关**——io_uring / `FILE_FLAG_OVERLAPPED` 只在宿主 loader 启动时启用（`poll.MyOSAsyncFiles = true`），Go 自带工具与测试保持上游同步文件语义（否则 Windows `os` 测试的 `TestOpenFileFlags`/`TestNonpollableDeadline`/`TestReaddirOfFile` 失败，Linux 上 `go` 构建 `cmd/dist` 后立即 exec 会触发 `ETXTBSY`）；`encoding/json` 缓存清理按 `goexperiment.jsonv2` 拆分构建标签。
- 稳定性处理（均为窄范围重试，不放宽判据）：`run-go-tests.sh` 仅在唯一失败为 `crypto/internal/fips140test` 的 `TestEntropySamples`（SP 800-90B CPU 抖动熵健康测试，上游注释即说明健康测试有不可忽略失败概率）时重试该测试最多 3 次；CI 的 G7 基准（mod86/mod88）与 `mod77` 异步抢占计时检查在首次未达标记时各重试 1 次（共享 runner 噪声/计时敏感），`typed-unload`（mod8/mod53/mod60/mod84/mod90）在首次被拒时最多重试 3 次（模块 goroutine 在 `wg.Done()` 与 `goexit` 之间仍短暂持有模块 PC，参考扫描可能瞬时判定仍被引用），`run-go-tests.sh` 的临时目录清理为 best-effort（FIPS 模块缓存测试会留下只读文件）。
- 注意：Go 自带测试必须以 **module 模式** 运行（`GO111MODULE=on`）；GOPATH 模式会把 GODEBUG 默认值强制成 go1.20，导致 `crypto/rsa`、`crypto/tls` 失败（非 fork 问题）。
- 已知边界：模块代码把宿主进程中自身打开的 `*os.File` 直接作为 `os/exec` 子进程 stdio 或对 `Fd()` 做裸 `syscall.Write` 时，子进程/裸系统调用看到的是重叠句柄（宿主自身与 Go 自带测试路径不受影响）。
- 最近一次三端全绿（含 Go 自带测试）：`main` commit `76e55c3e3fc5345e60a05d4887a0d55cbc3c5d2e`：Linux [51967706779](https://github.com/GodGavin/myos/actions/runs/51967706779)、Windows [51967706795](https://github.com/GodGavin/myos/actions/runs/51967706795)、macOS [51967706775](https://github.com/GodGavin/myos/actions/runs/51967706775)；`go1.26.0` commit `307a09b2094c28b14a14c4f5f58aadc3db27b625`：Linux [51967723548](https://github.com/GodGavin/myos/actions/runs/51967723548)、Windows [51967723540](https://github.com/GodGavin/myos/actions/runs/51967723540)、macOS [51967723528](https://github.com/GodGavin/myos/actions/runs/51967723528)。

### 当前状态与限制

- 60+ 可移植 `.myx` 镜像在 Linux/Windows 上同 SHA256 加载；清单与逐项验证点见 [MyOS模块语料清单.md](<MyOS模块语料清单.md>)。
- 已实现：完整 Go 类型签名 ABI 校验、链接器直出 `.myx`（`-myosout`）、普通文件 pending 取消（Linux io_uring 确定性自测；Windows 本地 NTFS 读不可由 `CancelIoEx` 取消，已记录平台边界）、跨代类型/itab 身份、`ctl` 模块管理命令、`live` 持续 demo、**macOS（darwin/amd64）宿主**（G8，真实 macOS CI 验证）、G7 吞吐比（`native ns/op ÷ module ns/op`，7 轮中位数；目标计算 0.97 / I/O 0.90）。
- **G9 Go 版本升级已完成**：fork 升级到 **Go 1.27.5**（`research/toolchain/go`，`VERSION=go1.27.5`；三端 CI 下载 `go1.27.5.src.tar.gz` 并以新工具链构建宿主/镜像）。1.27 适配：`moduledata` 连续类型布局（`types/typedesclen/etypes`、`itaboffset/itabsize`）——镜像数据段按“8 字节 types 头 → typelinks（按类型字符串排序）→ itabs → 其余数据”布局并写入 record 11；loader 的 `ModuleData`/`BuildModuleData` 对齐 1.27；`moduleTypelinks`/`addModuleItabs` 替代 `typelinks`/`itablinks`，`typemap` 以 `*_type` 为键；`os/file_windows.go` 移植 `shouldUseOverlapped`；`fd_windows.go`/`fd_mutex.go` 用 1.27 原版（1.27 已含 `readWriteLock` 修复）；`deadcode.go` 1.27 版仅加 `-myoskeepall`；`encoding/json`（默认 jsonv2）加 v2 缓存清理钩子并在卸载时清理 `encoding/json/v2`、`encoding/json`、`reflect` 缓存；runtime 卸载时清理 `moduleToTypelinks[md]` 与 typehash 临时切片，避免残留模块类型指针；`apply-fork.sh` 精简为 1.27.5 fork。**宿主构建统一加 `-trimpath`**（或独立 `GOCACHE`）：Go 发布版按版本号做缓存键，上游 go1.27.5 bootstrap 会先把无 MyOS `Gotype` 签名的 `runtime`/`internal/runtime/maps` 等归档写入共享 `GOCACHE`，不带 `-trimpath` 的宿主构建会命中它们并丢失 manifest 签名（`host has no ABI signature for ...`）；详见指南 3.2 与实现日志 2.116。G8 新 OS 宿主由 macOS（darwin/amd64）验证：`research/verify/bin/myosmetadarwin` + manifest，`darwin-native` CI（`macos-15-intel`）真实 macOS 上跑通 60 可移植镜像（`meta-image-darwin-ok`）、dynamic-load、unload-refuse、typed-unload ×5、target mismatch、负向 manifest/ABI、hot-update + route table、cross-gen-type-itab、`module-ctl-demo`（5 次）、`live-demo`。
- 物理卸载是**受限能力**：运行时证明无 goroutine PC、无 GC 可见指针槽引用（全局/堆/loader 持有引用）后才解除映射；堆中指针对象按 GC 指针位图精确扫描，noscan 对象保守扫描但跳过末尾 padding 字，`hold`/`unloadTestSlice` 把引用放在指针槽中。隐藏的原始 `uintptr`（noscan 内存）不在可证明范围内（见 `MyOS原始要求.md` §7）。
- 已修复的健壮性问题：`unload gen 2` 误拒（复用堆槽 padding 旧地址，已用精确扫描消除；`module-ctl-demo` 本地连续 40 次通过，CI 对 demo 重复 5 次）；`typed-unload mod84` 死锁（`internal/poll.(*FD).readWriteLock` 在等待写锁期间 fd 被关闭时泄漏读锁/引用，导致 `Close` 永久等待 `csema`；已修复并循环 150 次通过）；`MyOSModuleInUse` 访问已回收 `moduledata` 崩溃（pin + 扫描期间保留 loader 引用 + 拒绝后恢复）。
- 已知平台边界：Windows 本地 NTFS 普通文件 pending 读不可由 `CancelIoEx` 取消（确定性取消自测在 Linux io_uring 上运行）；macOS 无 io_uring（`MyOSUringStats` 返回 false，文件 I/O 走 darwin 原生系统调用）；macOS 宿主为 darwin/amd64，OS-targeted 的 `windows/amd64`、`linux/amd64` 镜像在 macOS 上按设计被拒绝（`target mismatch`）；G9 已完成（fork 与三端 CI 均为 Go 1.27.5）。
- 三端 CI 现在包含 Go 自带测试（`go tool dist test`），两分支均执行，详见“Go 自带测试（上游测试套件）”；最近一次三端全绿（含 Go 自带测试）见该节。
- 此前（仅 `.myx` 语料测试、未含 Go 自带测试）最近一次三端全绿 CI（commit `ecab8aae`，G9 Go 1.27.5 升级 + 缓存陷阱修复；宿主 `-trimpath` 构建）：Linux [51915841230](https://github.com/GodGavin/myos/actions/runs/51915841230)、Windows [51915841100](https://github.com/GodGavin/myos/actions/runs/51915841100)、macOS [51915841101](https://github.com/GodGavin/myos/actions/runs/51915841101)；此前 G8/macOS 全绿为 commit `d7f6a50b`/`e9651755`（Linux [51836112010](https://github.com/GodGavin/myos/actions/runs/51836112010)、Windows [51836112000](https://github.com/GodGavin/myos/actions/runs/51836112000)、macOS [51836111986](https://github.com/GodGavin/myos/actions/runs/51836111986)）。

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

### Branches and Go versions

MyOS keeps one branch per Go version so upgrades can be tracked while older versions stay reproducible:

| Branch | Go version | Notes |
|---|---|---|
| `go1.26.0` | Go 1.26.0 | 1.26.0 maintenance line: 1.26 toolchain/hosts/images/CI (including the macOS G8 host); branch CI green at commit `54f21f09` (Linux [51929537322](https://github.com/GodGavin/myos/actions/runs/51929537322), Windows [51929537304](https://github.com/GodGavin/myos/actions/runs/51929537304), macOS [51929537294](https://github.com/GodGavin/myos/actions/runs/51929537294)) |
| `main` | Go 1.27.5 (G9) | Tracks the latest verified Go version; all three CI workflows green (see "Current Status and Limits" below) |

Convention: before upgrading Go, cut a branch for the current version from `main` (for example `go1.27.5` in the future), then upgrade on `main`. Each version branch builds and verifies only its own Go version (fork source, hosts, images and the Go source downloaded by CI match that version); 1.26 and 1.27 hosts/images are not ABI-compatible (`go1.26.0/amd64` vs `go1.27.5/amd64`). Old version branches keep their own README and verification records and are not retrofitted with newer-version content.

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

### Go self-tests (upstream test suite)

Besides the MyOS module corpus, all three CI workflows also run **Go's own test suite** (`go tool dist test`: standard library, runtime, cmd toolchain and special tests); both `main` and `go1.26.0` run it:

```bash
bash research/verify/run-go-tests.sh                    # default: everything except the two upstream API-freeze checks
bash research/verify/run-go-tests.sh -run '^runtime$'   # run selected tests only
```

- The script auto-detects the fork toolchain (`GOROOT` / `$RUNNER_TEMP/go` / `/tmp/go`) and runs in module mode (`GO111MODULE=on`), `CGO_ENABLED=0`, with temp trees outside the repository (`$RUNNER_TEMP`); the workflows run it after the `.myx` tests with `timeout-minutes: 240`.
- The only exclusions are `cmd/api:check` and `cmd/relnote:check` (the upstream `-check` API-freeze tests). The fork intentionally adds exported `MyOS*` hooks to `runtime`, `os`, `reflect`, `sync/atomic`, `encoding/json` (and `/v2`) for the host loader, which those checks report as added API; the ordinary `cmd/api` / `cmd/relnote` package tests still run in the std pass. Everything else runs for real.
- Fork fixes needed for Go's own tests: BSD copyright headers on all new fork files and on `gen-stdlib-imports.sh` output; `go/build` dependency policy (`internal/poll/uring_linux.go` uses `internal/strconv`, `os/file_windows.go` does not import `strings`); Windows `debug.SetCrashOutput` fails to write to an overlapped handle with synchronous `WriteFile` (`runtime/debug/stack_windows.go` reopens regular files synchronously in append mode); the **`MyOSAsyncFiles` switch** — io_uring / `FILE_FLAG_OVERLAPPED` are enabled only by the host loader at startup (`poll.MyOSAsyncFiles = true`), while Go's tools and tests keep upstream synchronous file semantics (otherwise Windows `os` tests `TestOpenFileFlags`/`TestNonpollableDeadline`/`TestReaddirOfFile` fail and Linux `go` building then exec'ing `cmd/dist` hits `ETXTBSY`); `encoding/json` cache purge build tags split by `goexperiment.jsonv2`.
- Stability handling (all narrow retries, no weakened criteria): `run-go-tests.sh` retries `TestEntropySamples` (SP 800-90B CPU-jitter health test, which upstream notes "have a non-negligible chance of failing") up to 3 more times only when it is the sole failure; the G7 benchmark (mod86/mod88) and the `mod77` async-preemption timing check each retry once in CI when the marker is missed (shared-runner noise / timing sensitivity); `typed-unload` (mod8/mod53/mod60/mod84/mod90) retries up to 3 times when the first attempt is refused (a module goroutine can still be exiting between `wg.Done()` and `goexit` and transiently holds module PCs), and `run-go-tests.sh` temp cleanup is best-effort (the FIPS module-cache tests leave read-only files).
- Note: Go's own tests must run in **module mode** (`GO111MODULE=on`); GOPATH mode forces GODEBUG defaults to go1.20 and breaks `crypto/rsa` and `crypto/tls` (not a fork problem).
- Known boundary: when module code in the host process passes an `*os.File` it opened to `os/exec` child stdio or calls raw `syscall.Write` on `Fd()`, the child/raw syscall sees an overlapped handle (host paths and Go's own tests are unaffected).
- Latest all-green CI (including Go self-tests): `main` commit `76e55c3e3fc5345e60a05d4887a0d55cbc3c5d2e`: Linux [51967706779](https://github.com/GodGavin/myos/actions/runs/51967706779), Windows [51967706795](https://github.com/GodGavin/myos/actions/runs/51967706795), macOS [51967706775](https://github.com/GodGavin/myos/actions/runs/51967706775); `go1.26.0` commit `307a09b2094c28b14a14c4f5f58aadc3db27b625`: Linux [51967723548](https://github.com/GodGavin/myos/actions/runs/51967723548), Windows [51967723540](https://github.com/GodGavin/myos/actions/runs/51967723540), macOS [51967723528](https://github.com/GodGavin/myos/actions/runs/51967723528).

### Current Status and Limits

- 60+ portable `.myx` images load with identical SHA256 on Linux/Windows; see [MyOS模块语料清单.md](<MyOS模块语料清单.md>) for the list, hashes and per-module verification points.
- Implemented: full Go type-signature ABI verification, linker-direct `.myx` output (`-myosout`), ordinary-file pending I/O cancellation (deterministic Linux io_uring self-test; Windows local NTFS reads are not cancellable via `CancelIoEx` — documented platform boundary), cross-generation type/itab identity, `ctl` module-management commands, the `live` continuous demo, the **macOS (darwin/amd64) host** (G8, verified on a real macOS runner), G7 throughput ratios (`native ns/op ÷ module ns/op`, 7-trial median; targets 0.97 compute / 0.90 I/O).
- **G9 Go-version upgrade complete**: the fork and all three CI workflows are on **Go 1.27.5** (`research/toolchain/go`, `VERSION=go1.27.5`; CI downloads `go1.27.5.src.tar.gz` and builds the hosts/images with it). 1.27 adaptations: the contiguous `moduledata` types layout (`types/typedesclen/etypes`, `itaboffset/itabsize`) — image data is laid out as 8-byte types header, sorted typelinks, itabs, then remaining data, with record 11 carrying `typedesclen/itaboffset/itabsize`; loader `ModuleData`/`BuildModuleData` match 1.27; `moduleTypelinks`/`addModuleItabs` replace `typelinks`/`itablinks` and `typemap` is keyed by `*_type`; `shouldUseOverlapped` is ported into 1.27 `os/file_windows.go`; `fd_windows.go`/`fd_mutex.go` are 1.27 originals (1.27 already has the `readWriteLock` fix); `deadcode.go` is 1.27 plus only the `-myoskeepall` block; `encoding/json` has a json/v2 cache purge hook and unload purges `encoding/json/v2`, `encoding/json` and `reflect` caches; runtime unload drops `moduleToTypelinks[md]` and clears the typehash scratch slices so stale module type pointers do not remain on the host heap; `apply-fork.sh` is the 1.27.5 fork. **Host builds use `-trimpath`** (or a separate `GOCACHE`): Go release builds key the build cache by version string, so the upstream go1.27.5 bootstrap first writes `runtime`/`internal/runtime/maps` archives without MyOS `Gotype` signatures into the shared `GOCACHE`; a host build without `-trimpath` reuses them and loses manifest signatures (`host has no ABI signature for ...`). See guide section 3.2 and implementation log 2.116. G8 is demonstrated by the macOS (darwin/amd64) host: `research/verify/bin/myosmetadarwin` + manifest; the `darwin-native` CI (`macos-15-intel`) runs on real macOS and passes 60 portable images (`meta-image-darwin-ok`), dynamic-load, unload-refuse, typed-unload x5, target mismatch, negative manifest/ABI tests, hot-update + route table, cross-gen-type-itab, `module-ctl-demo` (5x) and `live-demo`.
- Restricted physical unload: the runtime unmaps only after proving there are no goroutine PCs, no GC-visible pointer-slot references (globals/heap/loader holds) and no pending I/O; pointer-containing heap objects are scanned via their GC pointer bitmap, noscan objects conservatively with the trailing padding word excluded, and `hold`/`unloadTestSlice` keep the reference in pointer-typed slots. A raw `uintptr` hidden in noscan memory is outside the provable set (see `MyOS原始要求.md` §7).
- Fixed robustness issues: the occasional false refusal of `unload gen 2` (stale heap padding; now precise pointer-slot scan; `module-ctl-demo` passed 40/40 locally and CI repeats the demo 5 times); the `typed-unload mod84` deadlock (`internal/poll.(*FD).readWriteLock` leaked the read lock/ref when the fd was closed while waiting for the write lock, so `Close` waited forever on `csema`; fixed and passed 150/150 runs); the `MyOSModuleInUse` crash on a collected `moduledata` (pin + loader reference kept during the scan + restore after refusal).
- Known platform boundaries: Windows local NTFS ordinary-file pending reads cannot be cancelled via `CancelIoEx` (the deterministic cancel self-test runs on Linux io_uring); macOS has no io_uring (`MyOSUringStats` returns false; file I/O uses native darwin syscalls); the macOS host is darwin/amd64 and rejects OS-targeted `windows/amd64` / `linux/amd64` images by design (`target mismatch`); G9 is complete (fork and all three CI workflows use Go 1.27.5).
- All three CI workflows now also run Go's own tests (`go tool dist test`) on both branches; see "Go self-tests (upstream test suite)". Latest all-green CI including Go self-tests is listed there.
- Earlier all-green CI before Go self-tests (commit `ecab8aae`, G9 Go 1.27.5 upgrade + cache-collision fix; hosts built with `-trimpath`): Linux [51915841230](https://github.com/GodGavin/myos/actions/runs/51915841230), Windows [51915841100](https://github.com/GodGavin/myos/actions/runs/51915841100), macOS [51915841101](https://github.com/GodGavin/myos/actions/runs/51915841101); the earlier G8/macOS green runs were commit `d7f6a50b`/`e9651755` (Linux [51836112010](https://github.com/GodGavin/myos/actions/runs/51836112010), Windows [51836112000](https://github.com/GodGavin/myos/actions/runs/51836112000), macOS [51836111986](https://github.com/GodGavin/myos/actions/runs/51836111986)).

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
