# MyOS 模块管理 Demo 使用指南（从编译到 CLI 命令）

本文档面向第一次接触 MyOS 的读者，给出**从构建 fork 工具链、构建宿主 loader、构建/复用 `.myx` 镜像，到运行模块管理 CLI demo** 的完整流程，并逐条解释 demo 中的命令与输出。

- Demo 脚本：[research/verify/module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>)
- 完整参考输出：[research/verify/module-ctl-demo.out](<research/verify/module-ctl-demo.out>)
- 命令解释器实现：[cmd/myoscore/ctl.go](<research/toolchain/go/src/cmd/myoscore/ctl.go>)
- 宿主适配：Windows [cmd/myosmeta/main.go](<research/toolchain/go/src/cmd/myosmeta/main.go>)、Linux [cmd/myosmetalinux/main.go](<research/toolchain/go/src/cmd/myosmetalinux/main.go>)

---

## 1. Demo 能证明什么

`ctl` 是宿主 loader 的**单进程模块管理命令模式**。所有命令都在同一个进程、同一个 Go Runtime、同一个堆内执行；代际、引用计数、路由由 `cmd/myoscore.GenerationManager` 管理，镜像映射、调用、物理卸载由各 OS 的 loader 完成。

Demo 覆盖：

| 能力 | Demo 中的体现 |
|---|---|
| 加载与运行 | `load` → `activate` → `run` |
| 热更新 | `update <新代镜像>` 加载新代并切换默认路由 |
| 回滚 / 再切换 | `rollback`、`switch <id>` |
| 调用者引用计数 | `acquire` / `release`、`route acquire` / `route release` |
| 排空与退役 | `drain`、`retire`；有引用时 `retire` 返回 `generation busy` |
| 物理卸载拒绝 | `hold` 注册宿主侧 `uintptr` 引用后 `unload` 被拒（安全退役，映射保留） |
| 物理卸载成功 | `drop` 后对已退役且无引用的干净代 `unload` 成功，映射释放 |
| 命名路由 | `route set/switch/rollback/run/acquire/release/list` |
| 跨代类型/itab 身份 | `call <id> myos/mod85.Type`、`call <id> myos/mod85.Itab` 两代地址相等 |
| 状态观察 | `list`、`status` |
| **持续运行服务 demo** | `live`：同一进程持续服务两个命名路由，周期性热更新/回滚/排空/退役/物理卸载，直到 Ctrl+C |

> 物理卸载是**受限能力**：只有运行时能证明没有 goroutine、堆对象、全局变量引用时才允许解除映射；否则返回 `Busy`/拒绝，保留映射（安全退役）。

---

## 2. 前置条件

- 平台：Windows 10/11 x64、Linux x64 或 macOS（Intel/amd64；Apple Silicon 可用 Rosetta 2 运行 darwin/amd64 宿主）；本文给出三端命令。
- 仓库：`GodGavin/myos`（本地示例路径 `<repo-root>`，如 `C:\work\myos` 或 `/home/user/myos`）。
- 工具：
  - `bash`、`curl`、`tar`（Windows 可用 Git Bash 执行 `apply-fork.sh`；macOS 自带 BSD sed/awk，`apply-fork.sh` 已做兼容）；
  - 一个 bootstrap Go（CI 用 `actions/setup-go` 的 `stable`，当前为 go1.27.5），用于从源码构建 Go 1.27.5 fork；
  - 已构建的 fork 工具链（仓库本地 `research/toolchain/go`），或按第 3.1 节从源码构建。
- 仓库自带、可直接使用（已提交到 `research/verify/bin/`）：
  - 宿主：Windows `research/verify/bin/myosmeta.exe` + `myosmeta.exe.myosmanifest`；Linux `research/verify/bin/myosmetalinux` + `myosmetalinux.myosmanifest`；macOS `research/verify/bin/myosmetadarwin` + `myosmetadarwin.myosmanifest`；
  - 镜像：`research/proto/build/mod79a-meta.myx`、`mod79b-meta.myx`、`mod85a-meta.myx`、`mod85b-meta.myx`（以及 60+ 其他可移植镜像）；
  - demo 脚本与参考输出：`research/verify/module-ctl-demo.txt`、`research/verify/module-ctl-demo.out`；
  - 持续运行 demo 脚本：`research/verify/module-ctl-live.txt`。

> **只想先跑 demo？** 直接跳到[第 4 节](#4-运行-demo)；想让 demo **持续运行不退出**，看[第 4.1 节 `live`](#41-持续运行-demolive不退出)。第 3 节是从源码构建的完整流程。

---

## 3. 从源码编译（完整流程）

以下命令均假设当前目录是**仓库根目录**，并用 `<ABS>` 表示仓库根目录的绝对路径。

### 3.1 构建 fork 工具链

1. 下载 Go 1.27.5 源码并解压：

   ```bash
   # Linux
   cd /tmp
   curl -fsSLO https://go.dev/dl/go1.27.5.src.tar.gz
   tar -xzf go1.27.5.src.tar.gz
   # 得到 /tmp/go
   ```

   ```bat
   rem Windows（Git Bash 或 cmd 均可下载解压）
   cd /d %RUNNER_TEMP%
   curl -fsSLO https://go.dev/dl/go1.27.5.src.tar.gz
   tar -xzf go1.27.5.src.tar.gz
   rem 得到 %RUNNER_TEMP%\go
   ```

2. 应用 MyOS fork 文件：

   ```bash
   # Linux
   bash research/toolchain/apply-fork.sh /tmp/go linux
   ```

   ```bash
   # Windows（Git Bash；路径用 / 或 %RUNNER_TEMP% 展开后的路径）
   bash research/toolchain/apply-fork.sh "$RUNNER_TEMP/go" windows
   ```

   `apply-fork.sh` 会复制/注入：

   - 共享核心 `cmd/myoscore`（镜像解析、重定位、moduledata 构造、manifest 校验、代际管理、`ctl` 解释器、基准）；
   - 宿主 loader：`cmd/myosmeta`（Windows）、`cmd/myosmetalinux`（Linux）、`cmd/myosimage2`（独立镜像工具）、`cmd/myosgencheck`（共享核心自检）、`cmd/internal/myosimg`（共享镜像构建器）；
   - 运行时：`runtime/myos_register.go`（模块注册/typemap/itab/卸载/跨代类型规范化/`MyOSGetItab` 等）；
   - 链接器：`-myoskeepall`、`-myosmanifest`、`-myosout` 以及 `myosmanifest.go`、`myosimage.go`；
   - 编译器：`compile_gotype.patch`（在 `prepareFunc` 中记录函数 Go 类型签名符号）；
   - `encoding/json`、`reflect` 的模块缓存清理钩子；
   - Linux 额外复制 `internal/poll/fd_unix.go`、`uring_linux.go`、`uring_stub.go` 并应用 `iface_debug.patch`；
   - 注：`os/file_windows.go`、`internal/poll/fd_windows.go` 仅在 Windows 构建时生效。

3. 构建工具链：

   ```bash
   # Linux
   cd /tmp/go/src
   GOROOT_BOOTSTRAP="$(go env GOROOT)" ./make.bash
   ```

   ```bat
   rem Windows
   cd /d %RUNNER_TEMP%\go\src
   for /f "delims=" %%i in ('go env GOROOT') do set GOROOT_BOOTSTRAP=%%i
   make.bat
   ```

   构建完成后工具链在 `/tmp/go/bin/go`（Windows：`%RUNNER_TEMP%\go\bin\go.exe`）。

后续所有命令使用这套工具链，并设置：

```bash
export GOROOT=/tmp/go            # Windows: set GOROOT=%RUNNER_TEMP%\go
export GOTOOLCHAIN=local
export GOPROXY=off
export CGO_ENABLED=0
export GOOS=linux                # 或 windows
export GOARCH=amd64
```

### 3.2 构建宿主 loader

1. 生成完整标准库导入文件（让宿主保留并导出完整非 internal 标准库）：

   ```bash
   # Linux
   GO="$GOROOT/bin/go" bash research/verify/gen-stdlib-imports.sh linux amd64 "$GOROOT/src/cmd/myosmetalinux/stdlib_all.go" main
   ```

   ```bash
   # Windows（Git Bash）
   GO="$GOROOT/bin/go.exe" bash research/verify/gen-stdlib-imports.sh windows amd64 "$GOROOT/src/cmd/myosmeta/stdlib_all.go" main
   ```

2. 构建宿主：

   **Linux**

   ```bash
   export GOROOT=/tmp/go GOTOOLCHAIN=local GO111MODULE=off GOPROXY=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64
   mkdir -p research/verify/bin
   "$GOROOT/bin/go" build -trimpath \
     -ldflags="-myoskeepall -myosmanifest=$PWD/research/verify/bin/myosmetalinux.myosmanifest" \
     -o research/verify/bin/myosmetalinux cmd/myosmetalinux
   ```

   **Windows（cmd）**

   ```bat
   set GOROOT=%RUNNER_TEMP%\go
   set GOTOOLCHAIN=local
   set GO111MODULE=off
   set GOPROXY=off
   if not exist research\verify\bin mkdir research\verify\bin
   set LDFLAGS=-myoskeepall -myosmanifest=research\verify\bin\myosmeta.exe.myosmanifest
   "%GOROOT%\bin\go.exe" build -trimpath -ldflags="%LDFLAGS%" -o research\verify\bin\myosmeta.exe cmd\myosmeta
   ```

   **macOS（darwin/amd64；先按 3.1 用 `apply-fork.sh <go-root> darwin` 构建 fork）**

   ```bash
   export GOROOT=/tmp/go GOTOOLCHAIN=local GO111MODULE=off GOPROXY=off CGO_ENABLED=0 GOOS=darwin GOARCH=amd64
   GO="$GOROOT/bin/go" bash research/verify/gen-stdlib-imports.sh darwin amd64 "$GOROOT/src/cmd/myosmetadarwin/stdlib_all.go" main
   "$GOROOT/bin/go" build -trimpath \
     -ldflags="-myoskeepall -myosmanifest=$PWD/research/verify/bin/myosmetadarwin.myosmanifest" \
     -o research/verify/bin/myosmetadarwin cmd/myosmetadarwin
   ```

   说明：macOS 宿主解析自身 Mach-O 符号表（`main.hostAnchor` 等），用 hint-only `mmap`（不传 `MAP_FIXED`，避免覆盖 dyld/运行时映射）映射模块；无 io_uring，文件 I/O 走 darwin 原生系统调用；`MYOS_TEST=1` 成功标记为 `meta-image-darwin-ok`。

   说明：

   - `-myoskeepall` 保留全部符号，供宿主导出表使用；
   - `-myosmanifest=<path>` 由 fork 链接器在链接时写出 `<path>`，包含所有 text/data 符号、ABI、`sig`（Go 类型签名）和 `abi_digest`；loader 启动时读取 `<exe>.myosmanifest` 并校验 build ID / ABI digest；
   - **manifest 是链接副作用**：Go build cache 命中时链接器不会运行，旧 manifest 不会更新。构建时请使用**新的/绝对路径**的 `-myosmanifest`，或先删除旧文件；构建完成后确保 manifest 与 exe 同名（如 `myosmeta.exe` → `myosmeta.exe.myosmanifest`）；
   - **构建宿主必须加 `-trimpath`（或使用独立 `GOCACHE`）**：Go 发布版按版本号（`go1.27.5`）而非构建 ID 作为缓存键。构建 fork 工具链时，上游 `go1.27.5` bootstrap 会先把 `runtime`、`internal/runtime/maps`、`internal/bytealg` 等标准库归档以不带 MyOS `Gotype` 签名的形式写入同一个 `GOCACHE`；若随后宿主构建不带 `-trimpath`，会命中这些缓存归档，导致链接出的 manifest 缺少 `runtime.mapassign_fast64`、`runtime.memequal`、`runtime.memequal_varlen` 等函数签名，加载模块时报 `host has no ABI signature for ...`。`-trimpath` 既改变缓存键、强制由已安装的 fork 编译器重新编译标准库，又移除本地用户名/路径；CI 与仓库宿主均以此方式构建；
   - 产物：`research/verify/bin/myosmetalinux` + `.myosmanifest`、`research/verify/bin/myosmeta.exe` + `.myosmanifest`，或 `research/verify/bin/myosmetadarwin` + `.myosmanifest`。

3. 可选自检：`"$GOROOT/bin/go" run cmd/myosgencheck`（共享核心解析/重定位/manifest 校验自检）。

### 3.3 构建 demo 镜像（可选；仓库已带预构建镜像）

镜像由**模块对象**和**链接器直出 `.myx`** 两步生成。以 `mod79a`（gen1，`Run()=1`）为例：

```bat
rem Windows cmd；Linux 把路径换成 / 形式即可
set GOROOT=%RUNNER_TEMP%\go
set GOTOOLCHAIN=local
set GOPROXY=off
set GO111MODULE=on
set GOOS=linux
set GOARCH=amd64
set CGO_ENABLED=0

rem 1) 编译模块对象（业务代码只编译一次）
"%GOROOT%\bin\go.exe" build -C research\proto\prog79a -gcflags=all=-l ^
  -o "%CD%\research\proto\build\mod79a-linux.o" myos/mod79

rem 2) 链接 metadata exe 的同一次链接中直接写出 .myx（-myosout）
"%GOROOT%\bin\go.exe" build -C research\proto\prog79a -gcflags=all=-l ^
  -ldflags="-myosout=%CD%\research\proto\build\mod79a-meta.myx -myosmoduleobjs=%CD%\research\proto\build\mod79a-linux.o -myosentry=myos/mod79.Run -myostarget=portable" ^
  -o "%CD%\research\verify\bin\prog79a.exe" .\main
```

要点：

- 第 2 步中，链接器在生成 metadata exe 的**同一次链接**里：
  - 模块 text/data/relocs 来自原始模块对象（`-myosmoduleobjs`）；
  - pclntab/rodata/gofunc 来自同一次链接的输出（metadata exe）；
  - import 的 Go 类型签名/ABI 来自链接器 loader 的 `SymGoType`，写入 `.myx` 记录 9；
  - `-myosentry` 指定入口符号，`-myostarget` 为 `portable`（可移植）或 `windows/amd64`、`linux/amd64` 等 OS-targeted 目标。
- 同理构建：
  - `mod79b`：`prog79b`，入口 `myos/mod79.Run`；
  - `mod85a` / `mod85b`：`prog85a` / `prog85b`，入口 `myos/mod85.Run`（`Type()` / `Itab()` 用于跨代类型/itab 检查）。
- **metadata exe 必须与模块对象使用相同 GOOS**（可移植镜像用 `GOOS=linux`）；混用 Windows metadata exe 可能报 `function size too small`。
- 仓库自带镜像位于 `research/proto/build/`；62 个可移植镜像的 SHA256 记录在 [research/verify/portable-image-hashes.txt](<research/verify/portable-image-hashes.txt>)，可用 `bash research/verify/check-image-hashes.sh` 校验。
- 单独加载一个镜像确认宿主正常：

  ```bat
  set MYOS_TEST=1
  research\verify\bin\myosmeta.exe research\proto\build\mod79a-meta.myx
  rem 期望末尾输出 meta-image-ok（Linux 为 meta-image-linux-ok，macOS 为 meta-image-darwin-ok）
  ```

### 3.3.1 模块例子源码（全部在 `research/proto/prog*/`）

每个示例模块都是一个独立的 Go module（`go.mod`：`module myos`），目录结构统一：

```text
research/proto/prog79a/
├── go.mod              # module myos
├── main/main.go        # 普通 package main，仅用于生成 metadata exe（pclntab/rodata）
└── mod79/mod.go        # 业务模块包：普通 Go 包，无任何 MyOS 特殊约定
```

仓库包含 90+ 个示例模块源码（`research/proto/prog*`，约 290 个 `.go`/`go.mod` 文件），对应 [MyOS模块语料清单.md](<MyOS模块语料清单.md>) 中的全部镜像。Demo 直接用到的 4 个模块完整源码如下：

**mod79a（gen1，`Run()=1`）— `research/proto/prog79a/`**

```go
// research/proto/prog79a/mod79/mod.go
package mod79

func Run() int { return 1 }
```

```go
// research/proto/prog79a/main/main.go
package main

import (
	"fmt"
	"myos/mod79"
)

func main() { fmt.Println(mod79.Run()) }
```

**mod79b（gen2，`Run()=2`）— `research/proto/prog79b/`**：与 prog79a 相同，仅 `mod79/mod.go` 返回 `2`。

```go
// research/proto/prog79b/mod79/mod.go
package mod79

func Run() int { return 2 }
```

**mod85a / mod85b（跨代类型与 itab 身份）— `research/proto/prog85a/`、`research/proto/prog85b/`**（两者源码相同）：

```go
// research/proto/prog85a/mod85/mod.go（prog85b 同）
package mod85

import (
	"reflect"
	"unsafe"
)

type I interface{ M() int }

type T struct{ V int }

func (t T) M() int { return t.V }

// Run/Type 返回 reflect.TypeOf(T{}) 的描述符地址。
func Run() int {
	t := reflect.TypeOf(T{})
	return int((*[2]uintptr)(unsafe.Pointer(&t))[1])
}

func Type() int { return Run() }

// Itab 返回 var i I = T{} 的 itab 地址。
func Itab() int {
	var i I = T{V: 7}
	return int((*[2]uintptr)(unsafe.Pointer(&i))[0])
}
```

对应的 `main/main.go` 都是：

```go
package main

import (
	"fmt"
	"myos/mod85"
)

func main() { fmt.Println(mod85.Run()) }
```

**一键从源码重建这 4 个 demo 镜像**（在仓库根目录执行，需要 fork 工具链；可跨平台运行）：

```bash
bash research/verify/build-demo-modules.sh
```

脚本内容见 [research/verify/build-demo-modules.sh](<research/verify/build-demo-modules.sh>)：对每个模块先用 `go build -trimpath` 编译 `modXX` 包得到 `modXX-linux.o`，再用 `-ldflags='-myosout=... -myosmoduleobjs=... -myosentry=... -myostarget=portable'` 链接 metadata exe 并同时写出 `.myx`（即 3.3 节的两步）。重建后镜像位于 `research/proto/build/`；可运行 `MYOS_TEST=1 <宿主> research/proto/build/mod79a-meta.myx` 验证 `meta-image-ok`。

> **重建模块镜像不需要重建宿主。** 宿主（`myosmeta.exe` / `myosmetalinux`）是每个 OS 各一份的 loader 程序，包含 Go Runtime、标准库、加载器与 `ctl` 命令解释器；只有**宿主侧代码**（`cmd/myosmeta*`、`cmd/myoscore`、`runtime/myos_register.go`、fork 的 stdlib/编译器/链接器）变化时才需要重新构建宿主。业务模块的新增/修改只编译模块本身得到 `.myx`，同一个宿主直接加载。
>
> 所有 90+ 示例模块的源码与构建方式相同（`progN` → `modN`；多包示例见 `prog67`：`mod67` 与 `mod67/sub`，构建时对象列表为 `mod67-linux.o,mod67sub-linux.o`）。全量重建脚本见 [research/verify/rebuild-portable-images.py](<research/verify/rebuild-portable-images.py>)。

### 3.3.2 运行 Go 自带测试（上游测试套件）

除 MyOS 模块语料外，CI 还会运行 Go 自带测试套件（`go tool dist test`：标准库 + runtime + cmd 工具链 + 特殊测试）：

```bash
# 在仓库根目录；脚本自动找 fork 工具链（GOROOT / $RUNNER_TEMP/go / /tmp/go）
bash research/verify/run-go-tests.sh
# 只跑指定测试（例：runtime 包）
bash research/verify/run-go-tests.sh -run '^runtime$'
```

说明：

- 测试以 **module 模式**（`GO111MODULE=on`）、`CGO_ENABLED=0` 运行，临时目录放 `$RUNNER_TEMP`（或 `TMPDIR`）下（不在仓库内）；这是必须的：GOPATH 模式会把 GODEBUG 默认值强制成 go1.20 导致 `crypto/rsa`/`crypto/tls` 失败，仓库内的 `research/verify/go.mod` 会让 `go/build` 的 `TestImportPackageOutsideModule` 失败。
- 默认只排除 `cmd/api:check` 与 `cmd/relnote:check`（上游 API 冻结检查）：fork 在 `runtime`/`os`/`reflect`/`sync/atomic`/`encoding/json` 增加了导出 `MyOS*` 钩子；其余全部真实运行。
- 宿主 loader 启动时设置 `poll.MyOSAsyncFiles = true` 才启用 io_uring（Linux）/`FILE_FLAG_OVERLAPPED`+IOCP（Windows）；`go` 工具与 Go 自带测试不设该开关，保持上游同步文件语义。
- 稳定性：`run-go-tests.sh` 仅当唯一失败为 `TestEntropySamples`（CPU 抖动熵健康测试）时重试该测试；CI 的 G7 基准与 `mod77` 计时检查各重试 1 次。
- 已知边界：模块代码把宿主进程中自身打开的 `*os.File` 作为 `os/exec` 子进程 stdio 或对 `Fd()` 做裸 `syscall.Write` 时，子进程/裸调用看到的是重叠句柄（宿主自身与 Go 自带测试路径不受影响）。

### 3.4 准备 demo 脚本

- 直接使用仓库自带 [research/verify/module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>)，或复制为 `my-demo.txt` 修改；
- 脚本格式：每行一条命令，`#` 开头为注释，空行忽略；
- 脚本中的镜像路径是**相对路径**（`research/proto/build/...`），请在**仓库根目录**运行宿主。

---

## 4. 运行 Demo

在仓库根目录执行：

**Windows（cmd 或 PowerShell）**

```bat
research\verify\bin\myosmeta.exe ctl research\verify\module-ctl-demo.txt
```

**Linux**

```bash
research/verify/bin/myosmetalinux ctl research/verify/module-ctl-demo.txt
```

**macOS**

```bash
research/verify/bin/myosmetadarwin ctl research/verify/module-ctl-demo.txt
```

预期：

- 输出约 164 行；每条命令先回显 `myos> <命令>`，随后是结果或 `error: ...`；
- 完整参考输出见 [research/verify/module-ctl-demo.out](<research/verify/module-ctl-demo.out>)；
- 关键标记（自动化脚本会检查）：
  - `run gen 1: myos/mod79.Run() = 1`
  - `run gen 2: myos/mod79.Run() = 2`
  - `error: generation busy`
  - `error: unload refused: module still has references (goroutine, heap, or globals)`
  - `unload gen 2: ok (mapping released)`
  - `run route api -> gen 3: myos/mod79.Run() = 2`
  - `run route admin -> gen 4: myos/mod79.Run() = 1`
  - `route api rolled back -> gen 3`
  - `acquire route api: gen 3 refs=1`
  - `release route api: gen 3 refs=0`
  - `call gen 5 myos/mod85.Type(0,0) = <地址>` 与 `call gen 6 myos/mod85.Type(0,0) = <同一地址>`
  - `call gen 5 myos/mod85.Itab(0,0) = <地址>` 与 `call gen 6 myos/mod85.Itab(0,0) = <同一地址>`

自动化验证：

- Windows：[research/verify/run-windows-native.ps1](<research/verify/run-windows-native.ps1>) 的 `module-ctl-demo` 步骤运行脚本并检查上述标记，输出 `module-ctl-demo-ok`；
- Linux：[research/verify/run-linux-native.sh](<research/verify/run-linux-native.sh>) 的 `module-ctl-demo` 步骤同理；
- CI 的 “Run .myx tests natively” 步骤包含该检查。

### 4.1 持续运行 Demo（`live`，不退出）

脚本 demo 跑完即退出；如果希望**持续观察**模块管理，用 `live`：

**方式一：直接运行 `live`（默认每 1000ms 一个 tick，持续运行直到 Ctrl+C）**

```bat
rem Windows
research\verify\bin\myosmeta.exe live
```

```bash
# Linux
research/verify/bin/myosmetalinux live
```

```bash
# macOS
research/verify/bin/myosmetadarwin live
```

**方式二：运行持续 demo 脚本（仓库自带）**

```bat
research\verify\bin\myosmeta.exe ctl research\verify\module-ctl-live.txt
```

```bash
research/verify/bin/myosmetalinux ctl research/verify/module-ctl-live.txt
```

```bash
# macOS
research/verify/bin/myosmetadarwin ctl research/verify/module-ctl-live.txt
```

脚本内容：[research/verify/module-ctl-live.txt](<research/verify/module-ctl-live.txt>)，核心只有一行 `live 1000 0`（1000ms 间隔、0 = 无限循环）。

`live` 的持续行为：

- 启动时加载两代：`mod79a`（gen1，`Run()=1`）作为默认 current + 命名路由 `admin`；`mod79b`（gen2，`Run()=2`）作为命名路由 `api`；
- 每个 tick 输出一行带时间戳的“请求”结果：`[live 22:32:03.811 tick 1] default=1 api=2 admin=1`；
- 每 4 个 tick 执行一次完整热更新：
  1. 加载新代（`mod79a`/`mod79b` 交替）；
  2. `route switch api` 切到新代并调用（`new=...`）；
  3. `route rollback api` 回滚并调用（`rollback=...`，证明旧代仍可服务）；
  4. 再切回新代并调用（`new-again=...`）；
  5. 对上一代 api 执行 `drain` → `retire` → `unload`，输出 `unload gen N: ok (mapping released)`；
- 每 7 个 tick 演示“持有引用时退役被拒”：`retire gen 1 while refs=1 -> generation busy`；
- `cycles=0` 时无限循环，按 **Ctrl+C** 结束（原生 Go 进程语义，直接终止）；也可用 `live <ms> <cycles>` 跑固定 tick 数后退出（CI 用 `live 100 8`，结束时输出 `live-demo-ok ticks=8`）。

示例输出（`live 1000 0`，运行约 4 秒后被终止）：

```text
live-demo-started interval=1000ms cycles=0 (Ctrl+C to stop)
live: gen 1 (myos/mod79.Run) = current default + route admin; gen 2 (myos/mod79.Run) = route api
[live 22:32:03.811 tick 1] default=1 api=2 admin=1
[live 22:32:04.862 tick 2] default=1 api=2 admin=1
[live 22:32:05.862 tick 3] default=1 api=2 admin=1
...
[live 22:32:08.862 tick 4] hot-update: gen 3 -> route api: new=1 rollback=2 new-again=1
[live 22:32:08.862 tick 4] unload gen 2: ok (mapping released)
...
```

参数：`live [interval-ms] [cycles] [pathA] [pathB]`

- `interval-ms`：tick 间隔，默认 1000；
- `cycles`：运行 tick 数，`0`（默认）表示持续运行；`N>0` 时跑完 N 个 tick 输出 `live-demo-ok ticks=N` 后退出；
- `pathA` / `pathB`：两代镜像路径，默认 `research/proto/build/mod79a-meta.myx` / `mod79b-meta.myx`（在 QEMU/initramfs 等环境可传 `/mod79a-meta.myx` 等绝对路径）。

自动化验证：三端脚本（[run-linux-native.sh](<research/verify/run-linux-native.sh>)、[run-windows-native.ps1](<research/verify/run-windows-native.ps1>)、[run-darwin-native.sh](<research/verify/run-darwin-native.sh>)）都有 `live-demo` 步骤，运行 `live 100 8` 并检查 `hot-update`、`unload gen 2: ok`、`retire gen 1 while refs=1 -> generation busy`、`live-demo-ok ticks=8`，输出 `live-demo-ok`。

### 4.2 交互式 `ctl`（不退出，手工操作）

不带脚本参数（或传 `-`）时，`ctl` 从 stdin 读取命令；**stdin 是终端**时显示 `myos> ` 提示符并持续等待输入，直到输入 `quit`/`exit` 或按 Ctrl+D：

```bat
rem Windows
research\verify\bin\myosmeta.exe ctl
```

```bash
# macOS
research/verify/bin/myosmetadarwin ctl
```

```text
myos> load research/proto/build/mod79a-meta.myx
gen 1 loaded: myos/mod79.Run
myos> activate 1
default route -> gen 1
myos> run
run gen 1: myos/mod79.Run() = 1
myos> live 1000 0
live-demo-started interval=1000ms cycles=0 (Ctrl+C to stop)
...
```

- 交互模式下命令**不回显**（终端自身回显），脚本/管道模式仍回显 `myos> <命令>` 便于阅读；
- 可先用交互命令 `load`/`activate`/`run`/`list`/`route ...` 手工探索，再输入 `live` 进入持续演示，Ctrl+C 结束；
- `quit` / `exit` 结束交互会话；管道输入（`printf 'list\nquit\n' | loader ctl -`）在 `quit` 或 EOF 时结束。

---

## 5. CLI 命令参考

### 5.1 调用方式

```text
<loader> ctl <script>     # 从脚本文件读取命令（跑完退出）
<loader> ctl -            # 从 stdin 读取命令；终端交互时显示 myos> 提示符
<loader> ctl              # 同上，交互模式
<loader> live [ms] [n] [pathA] [pathB]   # 持续运行服务 demo（n=0 无限循环，Ctrl+C 退出）
```

- 脚本模式下每条命令执行前回显 `myos> <命令>`；终端交互模式下显示 `myos> ` 提示符（命令由终端回显）；
- 单条命令失败只打印 `error: ...`，脚本继续执行（适合演示失败路径，如 Busy 退役、卸载拒绝）；
- 所有命令在**同一进程**内共享代际、引用、路由状态；
- `quit` / `exit` 结束交互/脚本会话；Ctrl+C 按原生 Go 语义终止进程；
- 三端调用方式相同，只需把 `<loader>` 换成 `research/verify/bin/myosmetalinux`、`research\verify\bin\myosmeta.exe` 或 `research/verify/bin/myosmetadarwin`。

### 5.2 命令全集

| 命令 | 参数 | 作用 | 成功输出 / 失败语义 |
|---|---|---|---|
| `load` | `<image.myx>` | 映射镜像并注册为一代（Ready） | `gen <id> loaded: <entry>` |
| `update` | `<image.myx>` | 加载新代并切换默认路由 | `gen <id> loaded and switched: <entry>` |
| `activate` / `switch` | `<id>` | 切换默认路由到指定代；旧 current 若不再被路由使用则变 Draining | `default route -> gen <id>` |
| `rollback` | — | 默认路由回滚到上一代 | `default route rolled back -> gen <id>` |
| `run` | `[id]` | 调用当前（或指定）代入口，返回 `int` | `run gen <id>: <entry>() = <n>`；已卸载代报错 |
| `acquire` | `[id]` | 增加当前（或指定）代调用者引用 | `acquire gen <id>: refs=<n>` |
| `release` | `[id]` | 减少引用 | `release gen <id>: refs=<n>` |
| `drain` | `<id>` | 等待该代引用归零（要求 Draining/Retired） | `drained gen <id>: refs=0` |
| `retire` | `<id>` | 退役（要求 Draining、refs=0、非 current、未被路由使用） | `retired gen <id>`；有引用 `error: generation busy`；状态不符 `error: invalid generation state` |
| `hold` | `<id>` | 宿主侧登记一个指向该代入口的隐藏 `uintptr` 引用 | `hold gen <id>: host-side uintptr reference registered` |
| `drop` | `<id>` | 移除 `hold` 登记 | `drop gen <id>: host-side reference removed` |
| `unload` | `<id>` | 物理卸载（要求已 Retired 且无任何引用） | `unload gen <id>: ok (mapping released)`；否则 `error: unload refused: ...` 或 `generation <id> is not retired` |
| `list` | — | 列出代际：id、entry、state、refs、flags（current/route/held/unmapped） | 表格 |
| `status` | — | 输出 current、previous、命名路由、held 代 | 多行 |
| `route list` | — | 列出命名路由 | `route <name> -> gen <id>` |
| `route set` / `route switch` | `<name> <id>` | 绑定/切换命名路由 | `route <name> -> gen <id>` |
| `route rollback` | `<name>` | 命名路由回滚到上一目标 | `route <name> rolled back -> gen <id>` |
| `route acquire` | `<name>` | 通过路由获取引用（refs+1） | `acquire route <name>: gen <id> refs=<n>` |
| `route release` | `<name>` | 释放路由引用 | `release route <name>: gen <id> refs=<n>` |
| `route run` | `<name>` | 调用路由目标代入口 | `run route <name> -> gen <id>: <entry>() = <n>` |
| `call` | `<id> <symbol> [a] [b]` | 调用模块任意符号（如 `myos/mod85.Type`） | `call gen <id> <symbol>(<a>,<b>) = <n>` |
| `live` | `[interval-ms] [cycles] [pathA] [pathB]` | **持续运行服务 demo**：持续服务 `api`/`admin` 路由并周期性热更新/回滚/排空/退役/卸载；`cycles=0` 无限循环直到 Ctrl+C；`cycles=N` 跑 N 个 tick 后输出 `live-demo-ok ticks=N` 退出 | 每 tick `[live HH:MM:SS.mmm tick N] default=.. api=.. admin=..`；每 4 tick `hot-update: ...` 与 `unload gen N: ok`；每 7 tick `retire gen 1 while refs=1 -> generation busy` |
| `echo` | `<text>` | 原样输出文本 | `<text>` |
| `sleep` | `<ms>` | 休眠毫秒 | — |
| `quit` / `exit` | — | 结束命令会话 | — |
| `help` | — | 列出命令名 | 一行 |

### 5.3 代际状态机

```text
Ready ──activate/update/route set──► Active ──switch/rollback/route 切换──► Draining
Draining ──drain（refs 归零）──► Retired ──unload（无引用）──► Unmapped
```

- `Active` 是默认路由当前目标；被命名路由引用的代即使不是 current 也保持 `Active`；
- 一个代只有既不是 current、也未被任何命名路由使用、且 refs=0 时，才能从 `Draining` 进入 `Retired`；
- `unload` 只接受 `Retired` 代；成功卸载后 `list` 中显示 `unmapped`，之后 `run`/`call` 该代会报 `generation <id> is unmapped`。

---

## 6. Demo 15 步逐条说明

| 步骤 | 命令 | 目的 | 预期 |
|---|---|---|---|
| 1 | `load mod79a`；`list` | 加载 gen1（`Run()=1`） | gen1 `Ready` |
| 2 | `activate 1`；`run`；`list` | 激活默认路由并运行 | `run gen 1 ... = 1`；gen1 `Active current` |
| 3 | `update mod79b`；`run`；`list` | 热更新到 gen2（`Run()=2`） | gen2 `Active current`；gen1 `Draining`；`run = 2` |
| 4 | `rollback`；`run` | 默认路由回滚 | `run gen 1 ... = 1` |
| 5 | `switch 2`；`run`；`list` | 再切到 gen2 | `run gen 2 ... = 2` |
| 6 | `acquire 1`；`retire 1` | 有引用时退役应被拒 | `acquire ... refs=1`；`error: generation busy` |
| 7 | `release 1`；`drain 1`；`retire 1`；`list` | 释放、排空、退役 | `retired gen 1` |
| 8 | `hold 1`；`unload 1` | 宿主侧隐藏 `uintptr` 引用使物理卸载被拒 | `error: unload refused: module still has references ...` |
| 9 | `drop 1`；`run 1` | 移除隐藏引用；被拒后映射保留、仍可调用 | `run gen 1 ... = 1` |
| 10 | `load mod79b`（gen3）；`switch 3`；`drain 2`；`retire 2`；`unload 2` | 对干净代完成物理卸载 | `unload gen 2: ok (mapping released)`；gen2 `unmapped` |
| 11 | `load mod79a`（gen4）；`route set api 3`；`route set admin 4`；`route list`；`route run api/admin` | 命名路由绑定与运行 | `api -> gen 3`（`=2`），`admin -> gen 4`（`=1`） |
| 12 | `route switch api 4`；`route run api`；`route rollback api`；`route run api` | 路由切换与回滚 | `api -> gen 4`（`=1`），回滚后 `api -> gen 3`（`=2`） |
| 13 | `route acquire api`；`route release api`；`status` | 路由引用计数与状态 | `refs=1` → `refs=0`；`current=3 previous=2` |
| 14 | `load mod85a`（gen5）；`load mod85b`（gen6）；`call 5/6 myos/mod85.Type`、`Itab` | 跨代类型/itab 身份 | 两代 `Type` 地址相同；两代 `Itab` 地址相同 |
| 15 | `list`；`status` | 最终状态 | gen1/gen2 `Retired`（gen2 `unmapped`），gen3/gen4 `Active`（带 route 标记），gen5/gen6 `Ready` |

> 第 8 步的拒绝是**预期行为**：`hold` 让宿主堆里保留一个指向 gen1 入口的 `uintptr`，运行时无法证明无引用，因此安全退役、保留映射。第 10 步选择**另一代干净模块 gen2** 演示成功卸载，是因为被拒绝卸载的句柄在准备阶段已被清理，同一句柄不支持重复 `unload`。

---

## 7. 写自己的管理脚本

脚本就是一行一条命令的文本。示例（`my-script.txt`）：

```text
# 加载两代，切到新代，路由绑定，引用保护，排空退役，物理卸载
load research/proto/build/mod79a-meta.myx
activate 1
run
update research/proto/build/mod79b-meta.myx
run
route set api 2
route run api
acquire 1
retire 1          # 预期 generation busy（gen1 仍有引用）
release 1
drain 1
retire 1
unload 1          # 预期 ok
route switch api 2
status
```

运行：

```bat
research\verify\bin\myosmeta.exe ctl my-script.txt
```

建议：

- 先 `list` 确认代际 id，再对 id 操作；
- `retire` 前确保：不是 current、未被命名路由使用、`refs=0`；
- `unload` 前确保：状态为 `Retired`，没有 `hold`、没有后台 goroutine/堆引用；
- 需要演示失败路径时直接写命令即可，脚本会在 `error:` 后继续。

---

## 8. 结果解读与边界

- **物理卸载是受限能力**：被拒绝时模块仍映射、运行时注册恢复、可继续 `run`/`call`（安全退役）；loader 句柄在拒绝后**已恢复**（`lm` 字段恢复、`syms`/`offsets` 从镜像重建），因此同一句柄可**重试 `unload`**（`drop` 后再次 `unload 1` 会成功）。
- **已修复的健壮性问题**：`unload gen 2` 误拒（旧实现保守堆扫描读到复用槽 padding 旧地址；现指针对象按 GC 位图精确扫描、noscan 对象保守扫描去尾字、`hold` 用指针槽；`module-ctl-demo` 连续 40 次 40/40 通过，CI 对 demo 重复 5 次）；`typed-unload mod84` 死锁（`internal/poll.(*FD).readWriteLock` 在等待写锁期间 fd 被关闭时泄漏读锁/引用；已修复，循环 150/150 通过）；`MyOSModuleInUse` 访问已回收 `moduledata` 崩溃（pin + 扫描期间保留 loader 引用 + 拒绝后恢复）。
- **跨代类型/itab**：类型身份按 `typesEqual`（包路径、类型名、结构）判定，与原生 Go/plugin `typelinksinit` 一致；首个加载代的描述符与 itab 为规范对象，后代同名同结构类型共享；方法表指向首代。修改类型名或结构得到不同类型。
- **Windows 本地普通文件 pending 取消**：`CancelIoEx` 无法在 pending 期取消本地 NTFS 读（文档已记录）；确定性取消由命名管道 IOCP 测试覆盖，普通文件 close/error/短读由 mod84/mod87 覆盖。
- **G7 比例**：`native ns/op ÷ module ns/op`（module/native 吞吐比），7 轮交替、每轮比值取中位数；计算类目标 0.97、I/O 类 0.90。
- **macOS 宿主（G8）**：`research/verify/bin/myosmetadarwin`（darwin/amd64）已在真实 macOS CI（`macos-15-intel`）验证：60 个可移植镜像 `meta-image-darwin-ok`、dynamic-load、unload-refuse、typed-unload ×5、target mismatch、负向 manifest/ABI、hot-update + route table、cross-gen-type-itab、`module-ctl-demo`（5 次）、`live-demo`；无 io_uring，文件 I/O 走 darwin 原生系统调用；`windows/amd64`/`linux/amd64` targeted 镜像在 macOS 上按设计 `target mismatch`。
- **G9 已完成**：fork 升级到 Go 1.27.5；宿主/镜像/三端 CI 均基于 1.27.5；`moduledata` 连续类型布局（record 11）与运行时缓存清理已适配，详见 README 与验证报告。

---

## 9. 常见问题

| 现象 | 原因 / 处理 |
|---|---|
| manifest 未更新 / loader 报 build ID 或 ABI digest 不匹配 | `-myosmanifest` 是链接副作用；Go build cache 命中时链接器未运行。用新的/绝对路径的 manifest 路径重链，或先删除旧 manifest；确保 `<exe>.myosmanifest` 与 exe 同名 |
| `-myosout` 没有生成 `.myx` | 同上，build cache 命中导致链接器未运行；使用新的 `-myosout`/`-o` 路径，或 `go clean -cache` 后重试 |
| `function size too small: myos/modXX...` | metadata exe 与模块对象 GOOS 不一致；可移植镜像请用 `GOOS=linux` 构建 metadata exe（与 `modXX-linux.o` 一致） |
| `ABI signature mismatch for ...` / `missing ABI signature` | 宿主 manifest 与镜像的 import 类型签名不一致；用同一套 fork 工具链重建宿主与镜像。负向测试可用 `MYOS_BAD_SIG=runtime.makeslice` 观察拒绝 |
| `target mismatch: ...` | 镜像 target 与宿主 OS 不匹配；`portable` 可在 Linux/Windows/macOS amd64 加载，OS-targeted 镜像只能在对应 OS 加载（macOS 上 `windows/amd64`、`linux/amd64` 均被拒绝） |
| `run gen N` 报 `generation N is unmapped` | 该代已成功物理卸载，不能再次调用 |
| `unload` 报 `generation N is not retired` | 先 `switch`/`drain`/`retire`，再 `unload` |
| `retire` 报 `generation busy` | 还有 `acquire`/`route acquire` 引用未 `release` |
| `retire` 报 `invalid generation state` | 该代仍是 current 或被命名路由使用，或尚未进入 `Draining` |
| 想定位卸载拒绝原因 | 设置 `MYOS_UNLOAD_DEBUG=1` 再运行；会打印堆扫描命中的对象、地址、目标范围或 moduledata 链 |
| 在非仓库根目录运行 `ctl` | 脚本里的 `research/proto/build/...` 是相对路径；请 `cd` 到仓库根目录，或改用绝对路径 |
| demo 一闪而过、程序马上退出 | `ctl <脚本>` 是按脚本跑完即退出的批处理模式。要持续运行请用 `live`（`myosmeta.exe live` 或 `ctl research/verify/module-ctl-live.txt`，默认每 1000ms 一个 tick，Ctrl+C 退出），或直接 `myosmeta.exe ctl` 进入交互提示符；详见第 4.1/4.2 节 |
| `live` 想跑固定次数用于自动化 | `live 100 8` 表示 100ms 间隔、8 个 tick 后输出 `live-demo-ok ticks=8` 并退出；`cycles` 省略或为 0 时无限循环 |
| macOS 上 `meta-image-ok` 没出现 | darwin 宿主的成功标记是 `meta-image-darwin-ok`；`MYOS_TEST=1` 下 Linux 为 `meta-image-linux-ok`、Windows 为 `meta-image-ok` |
| macOS 上文件 I/O 没有 `io-uring submits=...` | macOS 无 io_uring；darwin 宿主 `MyOSUringStats` 返回 false，文件 I/O 走原生系统调用；`mod75`/`mod78`/`mod80` 在 macOS 只检查 `module-file-io-ok` 等功能标记 |
| macOS 上 `check-image-hashes.sh` 报 `sha256sum: command not found` | macOS 无 `sha256sum`；脚本已回退到 `shasum -a 256 -c` |

---

## 10. 相关文档

- [README.md](<README.md>)（中英双语入口）
- [MyOS原始要求.md](<MyOS原始要求.md>)（唯一验收基线）
- [MyOS原生模块技术规格书.md](<MyOS原生模块技术规格书.md>)
- [MyOS原生模块原型验证报告.md](<MyOS原生模块原型验证报告.md>)
- [MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>)
- [MyOS模块语料清单.md](<MyOS模块语料清单.md>)（60+ 镜像与逐项验证点）
