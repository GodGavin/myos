# 【已由新模型取代】MyOS 统一原生模块要求核对与验证报告

> 用户已澄清：OS 专用代码表示用户只想在对应 OS 运行，不存在“必须跨 OS”的硬冲突。当前验证记录见 [MyOS原生模块原型验证报告.md](<MyOS原生模块原型验证报告.md>)。本文件仅保留历史记录。

**日期：2026-12-16**
**环境：Windows/amd64，工作区 Go 1.27.5 工具链（G9 升级后；历史条目中的 1.26 为当时版本）**
**核对对象：[MyOS原始要求.md](<MyOS原始要求.md>)（冻结，未修改）**
**规格对象：[MyOS统一原生模块技术规格书.md](<MyOS统一原生模块技术规格书.md>)**

---

## 1. 结论摘要

### 1.1 要求核对结论

逐条核对后，绝大多数硬约束、原则和目标在规格层面有对应设计。但存在一条**不能由实现消除的硬冲突**：

> 冻结要求同时规定：
> 1. 业务代码只编译一次，只生成一份跨 OS 的业务原生机器码；不得拆成“通用核心 + OS 特定片段”分别编译；
> 2. 用户代码完全兼容原生纯 Go，包括依赖编译期 OS 语义的代码。
>
> 但依赖编译期 OS 语义的纯 Go 代码（构建标签、`runtime.GOOS` 常量用于数组长度/类型、`syscall`/`unsafe` 布局）在不同 OS 上必须有不同的机器码或类型布局。实际验证已证明这一点。

因此，**严格按冻结要求的字面，当前规格书不能宣称完全满足原始要求**。当前规格书采用“一次构建、一次链接、一个统一镜像；共享代码一份，OS 特定源码在镜像内生成原生区域”的工程解释。它满足“一个模块文件、宿主不编译、共享代码不复制、不生成每 OS 完整程序”，但不满足“连 OS 特定源码也不能在镜像内生成对应原生代码”的严格字面。

冻结要求第 3.1 节本身也把这个边界列为必须由用户决策的问题，并规定在决策前不得把按 OS 生成业务代码当作已确认方案。用户随后指示“方案和实现由你解决、不要再问实现问题”。本报告把规格书的选择记录为**工程决策**，不伪称为用户已确认的需求变更。

### 1.2 实际验证结论

已完成 Windows 侧可复核实验，确认了部分事实，但没有确认完整架构可行：

| 事实 | 结果 |
|---|---|
| 同一纯函数的机器码 | Linux 与 Windows 均为 `48 01 d8 c3`（`ADDQ BX,AX; RET`），地址不同 |
| 同一源码的对象头 | Linux/Windows 对象头不同，SHA-256 不同 |
| `runtime.GOOS` 用于数组长度 | Windows 编译为 7，Linux 编译为 5；Windows 程序输出 7 |
| 构建标签 | Linux/Windows 选中不同源文件，`main.main` 中字符串长度分别为 6/8 |
| Windows 原生异步抢占 | `preempt-ok`；关闭异步抢占后外部超时退出 124 |
| Windows SEH 元数据 | 生成的 PE 含 `.pdata`、`.xdata` |
| Windows 默认文件句柄 | 源码显示默认 `os.Open` 不设置 `FILE_FLAG_OVERLAPPED`，不是自动 IOCP |
| Linux 运行 | 当前环境没有可用 Linux 运行器，只做编译/反汇编静态检查 |
| P0/P1/P2 核心原型 | 尚未实现，未验证 |

**总体方案可行性尚未确认。** 已验证的是问题侧事实和部分宿主机制，不是“统一原生模块 + 规范 ABI + 动态 Runtime 注册”的完整链路。规格书中的 P0/P1/P2 门禁仍未通过。

---

## 2. 验证环境与方法

```text
OS: Windows/amd64
Go: go1.26.0 windows/amd64
GOROOT: <repo-root>\research\toolchain\go
CGO_ENABLED=0
GOAMD64=v1
```

Linux 目标只使用 `GOOS=linux GOARCH=amd64` 交叉编译和 `cmd/objdump` 反汇编；没有 Linux 执行结果。环境没有可用 WSL 发行版、Docker 或 QEMU。

实验源码在 [research/verify](<research/verify>)；实验程序位于 `research/verify/cmd/`。

---

## 3. 逐条要求核对

状态说明：

- **满足（规格）**：规格书有明确实现设计，尚未运行验证。
- **部分/未验证**：规格有设计，但依赖未实现的核心门禁。
- **硬冲突**：冻结要求之间不能同时成立，或规格与冻结字面冲突。
- **工程决策**：用户授权实现方解决后，规格作出的取舍；不是用户确认的需求变更。

### 3.1 第 2 节：不可协商的硬约束

| # | 原始要求 | 规格对应 | 状态 | 说明 |
|---:|---|---|---|---|
| 2.1 | 宿主按 OS 分别构建 | §1.2、§4.3、§7 | 满足（规格） | 每 OS 构建宿主、Runtime、标准库、HostLoader；尚未实现 |
| 2.2 | 业务只交付一个跨 OS 模块文件；同一字节文件；宿主不编译 | §1、§3、§7 | 满足（规格） | 一个 `.myx`、一个统一镜像；宿主只解析/映射/注册；尚未构建真实模块 |
| 2.3 | 标准库可按 OS 构建；业务与对应 OS 的 ABI 匹配 | §4.2、§8.1 | 满足（规格） | 宿主标准库按 OS；共享区域用便携 ABI 子集；特化区域用原生 ABI；尚未实现 |
| 2.4 | 一个宿主进程只有一套 Go Runtime；共享调度/GC/堆/类型/netpoll；禁止每模块进程/线程/Runtime；禁止 LockOSThread | §1.2、§2.3、§6、§7 | 满足（规格） | 模块注册到唯一 Runtime；入口用普通 goroutine；无专属线程；尚未实现 |
| 2.5 | 用户代码完全兼容原生纯 Go；普通 main/init/go/标准库；完整运行时行为 | §5、§6、§10 | **部分/未验证，受硬冲突影响** | 共享区域需 P0 规范 ABI 证明；OS 特定代码需特化区域；与“不得拆分业务代码”冲突 |
| 2.6 | 模块直接包含原生机器码；无解释器/VM/指令翻译；允许 fork | §1、§4、§5 | 满足（规格） | 共享和特化区域都是原生机器码；无解释器/VM；尚未实现 |
| 2.7 | 单进程模型不可牺牲；模块共享指针/对象/接口/channel/函数值 | §1.2、§2.3、§7 | 满足（规格） | 不创建每模块进程/线程/Runtime；同一 Go 堆；尚未实现 |
| 2.8 | 实现自由；无行数上限；该 fork 就 fork；全局架构先定 | §0、§4、§12 | 满足（规格） | 规格无行数限制；fork 编译器/链接器/Runtime/标准库/加载器 |
| 2.9 | 最大复用和可维护性 | §4、§12 | 部分/未验证 | 复用编译器/链接器/Runtime/标准库；但新增规范 ABI、thunk、类型身份、加载器，需 P0–P3 验证 |
| 2.10 | 保留原始工程目标：异步抢占、透明异步 I/O、热更新/回滚/回收、无翻译损耗、新宿主扩展、OS 原生语义、物理卸载评估 | §7、§8、§9、§10、§13 | 部分/未验证 | 规格有设计；Windows 原生抢占和 PE 节已验证；模块级抢占、异步 I/O、热更新、新宿主、卸载未验证 |

### 3.2 第 3 节：编译一次、同一模块文件

| # | 原始要求 | 规格对应 | 状态 | 说明 |
|---:|---|---|---|---|
| 3.1 | 业务方只执行一次构建，只交付一个模块文件 | §2.1、§2.4 | 部分/工程决策 | `myos build` 一次任务、一次链接、一个镜像；编译器内部仍为共享/特化源码生成不同原生代码 |
| 3.2 | 业务代码只编译一次，生成一份跨 OS 的业务原生机器码 | §1.4、§2.4 | **硬冲突** | 规格为 OS 特定源码生成对应 OS 的原生区域；不是字面上的“一份业务机器码” |
| 3.3 | 不得为不同 OS 分别编译业务代码 | §2.4、§2.6 | **硬冲突** | 编译器内部按目标 OS 为特化源码生成原生代码；虽在一次构建任务/一个镜像内完成，仍不是严格字面 |
| 3.4 | 不得把业务代码拆成“通用核心 + OS 特定片段”分别编译 | §2.3、§2.4、§4 | **硬冲突** | 规格的共享区域 + OS 特化区域正是这种拆分；区别是一次构建/一个镜像，不生成独立交付物 |
| 3.5 | 不得在模块内复制整份业务程序 | §1.1、§2.4、§3 | 满足（规格） | 共享代码一份；OS 特化区域只覆盖 OS 特定源码；不生成每 OS 完整程序 |
| 3.6 | 宿主不编译业务源码、不生成另一份业务模块 | §1、§4.5、§7 | 满足（规格） | HostLoader 只解析/映射/重定位/注册；尚未实现 |
| 3.7 | 标准库和宿主可按 OS 构建；OS 差异由宿主/Runtime/标准库承担；业务模块保持 OS-neutral | §4、§7、§8 | **硬冲突** | 规格允许业务模块内存在 OS 特化区域，业务模块不是完全 OS-neutral |
| 3.8 | 不能用“通用部分一次、OS 特定部分按 OS”解释替代 | §2.4 | **硬冲突** | 规格实际采用该解释，作为工程决策；不能宣称符合第 3.8 条字面 |

### 3.3 第 3.1 节：逻辑边界

| 要求 | 规格对应 | 状态 | 说明 |
|---|---|---|---|
| 依赖编译期 OS 语义的纯 Go 代码无法用单份机器码同时保持两 OS 原生编译期语义 | §1.2、§2.3、§5 | 满足（事实） | 实测：`runtime.GOOS` 数组长度 7/5；构建标签选不同文件 |
| 该边界必须由用户明确决策 | 用户指示“方案和实现由你解决” | 工程决策 | 规格选择统一镜像内 OS 特化区域；不是用户确认的需求变更 |
| 在用户决策前不得把按 OS 生成业务代码当作已确认方案 | §2.4 | **冲突** | 规格把它作为实现方案；报告中记录为工程决策，不能伪称用户已确认 |

### 3.4 第 4 节：纯 Go 与兼容性边界

| # | 原始要求 | 规格对应 | 状态 | 说明 |
|---:|---|---|---|---|
| 4.1 | 纯 Go 不使用 cgo；业务手写汇编不在保证范围；宿主标准库可用汇编 | §0、§2.3、§10.3 | 满足（规格） | 规格拒绝业务 cgo/手写汇编；宿主标准库可用汇编 |
| 4.2 | 语言和运行时行为与同版本原生 Go 一致 | §5、§6、§10 | 部分/未验证 | 共享区域依赖规范 ABI 和 host thunk；P0/P2 未实现 |
| 4.3 | OS 专属纯 Go 代码的边界属第 3.1 节待决策；决策前不得当作已确认方案 | §2.3、§4 | **冲突/工程决策** | 规格用 OS 特化区域支持 OS 专属纯 Go；与第 4.3 条字面冲突 |
| 4.4 | 模块共享宿主进程级状态；不是独立 OS 进程 | §1.2、§6.5、§10.2 | 满足（规格） | 规格明确 `os.Args`/环境/工作目录/stdio/信号/凭据/os.Exit/GOMAXPROCS/GC 共享 |
| 4.5 | 模块是可信原生代码，不是安全沙箱 | §11 | 满足（规格） | 规格明确签名/ABI 不隔离恶意代码 |
| 4.6 | 默认保持原生进程级语义；受管模式是显式策略 | §6.5、§9.5 | 满足（规格） | 规格明确默认原生语义；受管模式不伪装默认语义 |

### 3.5 第 5 节：设计原则

| 原则 | 规格对应 | 状态 | 说明 |
|---|---|---|---|
| P1 复用优先 | §4、§5、§12 | 部分/未验证 | 复用编译器/链接器/Runtime/标准库；新增规范 ABI/thunk/类型身份/加载器 |
| P2 原生语义优先 | §5、§6、§10 | 部分/未验证 | 共享区域需证明规范 ABI 不改变 Go 语义；OS 特化区域原生 |
| P3 宿主承担 OS 差异；业务模块普通 Go | §2、§4、§8 | **冲突/部分** | 规格业务模块含 OS 特化区域；用户代码仍是普通 Go，但模块不是完全 OS-neutral |
| P4 构建独立 | §2.5、§4.3、§4.4 | 满足（规格） | 宿主构建不依赖业务模块；业务构建不依赖宿主二进制 |
| P5 单进程共享 | §1.2、§2.3、§6 | 满足（规格） | 唯一 Runtime；无每模块进程/线程/Runtime |
| P6 版本化/fail-closed | §3、§4、§5、§7 | 满足（规格） | 容器/ABI/运行时/标准库摘要版本化；加载前拒绝不匹配 |
| P7 证据驱动 | §13、本报告 | 部分 | 已做部分实验；P0/P1/P2 未实现，不能把假设当事实 |
| P8 可维护 | §12、§13 | 部分/未验证 | 无行数上限；但 fork 改动面大，需升级回归 |

### 3.6 第 6 节：验收目标 G1–G9

| 目标 | 规格对应 | 状态 | 说明 |
|---|---|---|---|
| G1 同一模块文件跨 OS | §1、§3、§7 | 满足（规格）/未验证 | 一个 `.myx` 一个镜像；宿主选择区域；尚未真实加载 |
| G2 纯 Go 零源码修改，含 OS 专属纯 Go | §2.3、§4、§10 | **硬冲突/设计覆盖** | 设计支持；但依赖 OS 特化区域，与“不得拆分业务代码”冲突 |
| G3 完整运行时能力 | §5、§6、§13 | 部分/未验证 | P0/P2 未实现；Windows 原生抢占已做宿主级实验 |
| G4 真异步抢占 | §5、§6.6 | 部分/未验证 | Windows 原生 Go 抢占已验证；模块代码/ Linux 未验证 |
| G5 热更新与回滚 | §9 | 满足（规格）/未验证 | 状态机/接口有；P5 未实现 |
| G6 透明真异步文件 I/O | §8 | 部分/未验证 | 设计有；Windows 默认句柄非自动异步，需 fork 改打开路径；Linux 无运行器 |
| G7 无指令翻译损耗 | §1、§5、§13 | 部分/未验证 | 原生机器码；性能未测 |
| G8 新宿主可扩展 | §2.6 | 满足（规格） | 规格已补充新增 OS/架构流程；未实际新增第三 OS |
| G9 可维护 | §12、§13 | 已验证 | fork 已升级到 Go 1.27.5；ABI/加载/GC/抢占/异步 I/O/热更新回归在三端 CI 通过（见验证报告 1.166） |

### 3.7 第 7、8 节：热更新、卸载和非目标

| 要求 | 规格对应 | 状态 | 说明 |
|---|---|---|---|
| 热更新：新旧代共享 Runtime/堆；无专属进程/线程 | §9 | 满足（规格）/未验证 | 路由/代际/排空/回滚设计有；未实现 |
| 物理卸载默认安全退役、无法证明返回 Busy | §6.9、§9.5 | 满足（规格） | 默认 `RETIRED_MAPPED`/`Busy`；不强行 munmap |
| 物理卸载仅在证明无引用时执行 | §6.9 | 满足（规格） | 证明条件已列出；未实现 |
| 不实现新 OS/解释器/VM/指令翻译 | §0、§1 | 满足（规格） | 明确非目标 |
| 不要求 cgo 业务代码跨 OS | §0、§10.3 | 满足（规格） | cgo 拒绝进入纯 Go 模块 |
| 不承诺任意 Go 模块无条件物理卸载 | §6.9、§9.5 | 满足（规格） | 默认 Busy/保留映射 |
| 不承诺安全沙箱/独立进程 | §11、§10.2 | 满足（规格） | 模块可信；共享进程状态 |
| 不把源码跨平台、各 OS 分别编译出不同业务文件当目标 | §1、§2.4 | 部分/工程决策 | 只交付一个文件；但内部为 OS 特定源码生成原生区域，非严格字面 |

---

## 4. 实际验证记录

### 4.1 跨 OS 对象头

命令（在 `research/verify`）：

```sh
GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 go tool compile -p verify/pure -o bin/pure-linux.o pure/add.go
GOOS=windows GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 go tool compile -p verify/pure -o bin/pure-windows.o pure/add.go
```

结果：

```text
bin/pure-linux.o
go object linux amd64 go1.26.0 GOAMD64=v1 X:regabiwrappers,regabiargs,dwarf5,greenteagc,randomizedheapbase64

bin/pure-windows.o
go object windows amd64 go1.26.0 GOAMD64=v1 X:regabiwrappers,regabiargs,dwarf5,greenteagc,randomizedheapbase64
```

SHA-256 不同：

```text
pure-linux.o   e3a1c66fb733e43774038437d5b8b7c5c8d841849d68602e97bdf9b95b31ee4d
pure-windows.o 48647672db2a1a67cb950c40d0986b6bb1099a5715a5aaf5d841cad2f17c6553
```

结论：同一源码的对象头携带目标 OS；不能直接拿一个 OS 的对象头作为另一个 OS 的对象。它不证明机器码一定不同。

### 4.2 纯函数机器码

用 `-gcflags=all=-l` 禁止内联后，分别反汇编 Windows 和 Linux 可执行文件：

```text
verify/pure.Add:
Windows: 0x1400b05e0  4801d8  ADDQ BX, AX ; c3 RET
Linux:   0x4aa7a0     4801d8  ADDQ BX, AX ; c3 RET
```

结论：简单纯函数的机器码字节相同，支持“共享区域可以共用一份机器码”的假设；不证明调用 Runtime/GC/标准库时也相同。

### 4.3 `runtime.GOOS` 编译期常量影响类型长度

源码 [research/verify/cmd/oslen2/main.go](<research/verify/cmd/oslen2/main.go>)：

```go
var a [len(runtime.GOOS)]byte
func main() { println(len(a)) }
```

Windows 运行输出：

```text
7
```

反汇编：

```text
Windows main.main: MOVL $0x7, AX
Linux   main.main: MOVL $0x5, AX
```

结论：`runtime.GOOS` 是编译期常量（[runtime/extern.go:380](<research/go/src/runtime/extern.go#L377-L380>)）；同一源码在两个 OS 上生成不同类型长度和机器码。单份机器码无法同时保留 5 和 7 两种类型布局。

### 4.4 构建标签

源码目录 `cmd/buildtag` 中：

- `main_linux.go`：`//go:build linux`，打印 `"linux"`（长度 6）
- `main_windows.go`：`//go:build windows`，打印 `"windows"`（长度 8）

反汇编显示：

- Windows `main.main` 来自 `main_windows.go`，`MOVL $0x8, BX`
- Linux `main.main` 来自 `main_linux.go`，`MOVL $0x6, BX`

结论：构建标签在编译期选择不同源文件/实现；支持 OS 专属纯 Go 代码需要对应 OS 的原生实现。

### 4.5 Windows 原生异步抢占

程序 `cmd/preempt` 在 `GOMAXPROCS=1` 下启动无函数调用的自增循环，另一个 goroutine 50ms 后关闭 channel。

结果：

```text
./bin/preempt-windows.exe
preempt-ok

timeout 3s env GODEBUG=asyncpreemptoff=1 ./bin/preempt-windows.exe
（无输出，外部超时退出 124）
```

结论：Windows 原生 Go 运行时的异步抢占机制可用；关闭异步抢占后，该循环不能被定时器 goroutine 打断。验证对象是宿主 Go Runtime，不是动态模块代码。

### 4.6 Windows 文件 I/O 与线程

测试程序 `cmd/asyncfile` 使用 128 个独立文件句柄，每句柄 16 次 `ReadAt`，`GOMAXPROCS=1`，`debug.SetMaxThreads(32)`：

```text
asyncfile-ok mode=sync goroutines=1 maxThreads=32 reads=2048 elapsed=20.0987ms
asyncfile-ok mode=overlapped goroutines=1 maxThreads=32 reads=2048 elapsed=45.1141ms
```

重要限制：

1. `runtime.ThreadCreateProfile` 在 Windows 上返回 false（程序曾因此 panic），无法用该 API 取得线程数。
2. 两个模式都完成，但读操作很快，不能据此证明默认 `sync` 模式使用了 IOCP。
3. 之前的同句柄测试被 `internal/poll` 的 `readWriteLock` 串行化，不能证明并发 IOCP。
4. 源码确认：`os.Open`/`os.Create` 默认不设置 `FILE_FLAG_OVERLAPPED`（[os/file_windows.go:153-163](<research/go/src/os/file_windows.go#L152-L164>)）；`internal/poll.FD.Init` 将非 pollable 句柄设为 `isBlocking=true`（[fd_windows.go:433-455](<research/go/src/internal/poll/fd_windows.go#L433-L456>)）；`Pread` 在 blocking 句柄上走 `Seek`/`ReadFile` 路径（[fd_windows.go:676-715](<research/go/src/internal/poll/fd_windows.go#L676-L715>)）。

结论：不能假设 Windows 默认 `os.File` 已经是透明真异步；宿主 fork 必须为适用普通文件改用重叠打开/完成端口，并保持语义。规格书 §8.4 已据此修正。该实验只证明“128 个独立句柄、32 线程上限下这批快速读取能完成”，不证明 IOCP。

### 4.7 Windows SEH 元数据

`pecheck` 检查 Windows 可执行文件，存在：

```text
.pdata  size=19456
.xdata  size=512
```

结论：Go 编译器/链接器会为 Windows 可执行文件生成异常展开节；这只证明文件里有节，不证明动态加载器注册、VEH/SEH、栈回溯和抢占在模块代码上正确。

### 4.8 源码核验

- `runtime.GOOS` 是 `const`（[runtime/extern.go:380](<research/go/src/runtime/extern.go#L377-L384>)）。
- `typelinksinit` 按类型哈希/结构相等去重（[runtime/type.go:435-507](<research/go/src/runtime/type.go#L435-L507>)）；跨模块/跨代私有类型身份必须另行设计。
- Windows 异常路径当前只检查 `firstmoduledata` 的代码范围（[runtime/signal_windows.go:75-81](<research/go/src/runtime/signal_windows.go#L75-L81>)）；动态模块加载必须修复。
- `moduledata` 包含代码/数据/类型/初始化任务（[runtime/symtab.go:402-450](<research/go/src/runtime/symtab.go#L402-L450>)）；`modulesinit` 构建活动模块快照（[runtime/symtab.go:526-578](<research/go/src/runtime/symtab.go#L526-L578>)）。
- `findfunc` 通过 `findmoduledatap` 遍历 moduledata 链（[runtime/symtab.go:859-872](<research/go/src/runtime/symtab.go#L859-L872>)）。
- 上游 plugin 需要 cgo/dlopen 且不支持 Windows（[plugin/plugin_dlopen.go:5-34](<research/go/src/plugin/plugin_dlopen.go#L5-L34>)、[internal/platform/supported.go:204-212](<research/go/src/internal/platform/supported.go#L204-L212>)）；自定义 HostLoader 是必要的。

---

## 5. 硬冲突的完整说明

### 5.1 冲突形式

冻结要求同时要求：

- **A**：业务代码只编译一次，只有一份跨 OS 的业务原生机器码；不得拆成“通用核心 + OS 特定片段”分别编译。
- **B**：用户代码完全兼容原生纯 Go，包括 OS 构建标签、`runtime.GOOS` 用于类型/常量、`syscall`/`unsafe` OS 布局。

反例 1（已实测）：

```go
var a [len(runtime.GOOS)]byte
```

Windows 的数组长度是 7，Linux 是 5；类型大小/布局不同，机器码中的常量不同。单份机器码无法同时表示两种类型布局。

反例 2（已实测）：

```go
// main_linux.go  //go:build linux
// main_windows.go //go:build windows
```

两个文件是不同的实现；构建标签在编译期选择。单份机器码要同时支持两者，就必须包含两套实现（或按 OS 重新编译）。

### 5.2 逻辑结论

在以下三条同时成立时，B 不能对上述代码成立：

1. 只有一份业务机器码；
2. 不按 OS 生成业务代码变体；
3. 不使用解释器/VM/指令翻译。

因此，**A 与 B 对任意纯 Go 代码不能同时成立**。这是 Go 编译期语义的结果，不是 fork 工作量或实现能力问题。

### 5.3 当前规格的选择

规格书选择：

- 一次构建、一次链接、一个统一镜像；
- 共享区域保存一份通用机器码；
- OS 特定源码在同一个镜像内生成对应 OS 的原生区域；
- 不生成每 OS 完整程序，不生成按 OS 分别交付的业务文件；
- 宿主不编译。

该选择满足“一个模块文件、宿主不编译、共享代码不复制、不复制整份业务程序”，但严格按 A 的字面（不得把业务代码拆成通用核心 + OS 特定片段分别编译）仍不满足。它是对冻结要求第 3.1 节待决策边界的工程决策，不是对原始要求的修改。

### 5.4 必须承认的结果

- **不能宣称当前方案完全符合冻结要求。**
- 若坚持 A 的严格字面，必须缩小 B（不支持依赖编译期 OS 语义的纯 Go 代码），这与“完整纯 Go”冲突。
- 若坚持 B，必须允许 OS 特定业务代码在模块内存在对应 OS 的原生实现，这与 A 的严格字面冲突。
- 没有解释器/VM/指令翻译时，不存在同时满足 A 和 B 的技术方案。

本报告不要求用户再次做实现选择；按用户“方案和实现由你解决”的指示，规格采用上述统一镜像工程解释，并把这个字面冲突保留为必须记录的需求问题。

---

## 6. 方案可行性判断

### 6.1 已确认的部分

- 简单纯函数的机器码可以跨 OS 相同。
- `runtime.GOOS` 的编译期类型影响和构建标签选择确实存在，且实测可见。
- Windows 原生 Go 异步抢占可用。
- Windows PE 含 SEH 元数据。
- Windows 默认 `os.File` 不是自动 IOCP；透明异步 I/O 必须 fork 打开路径。
- 上游 plugin 的 cgo/Windows 限制和 Runtime 多模块需求是真实存在的。

### 6.2 未确认的部分

- 共享区域规范 ABI、G/R14、Runtime thunk、类型/GC/栈/展开元数据。
- 统一镜像的链接器、HostLoader、重定位、导入解析。
- Runtime 动态模块注册、多 part moduledata、类型身份、GC 根、itab、抢占、Windows 异常。
- 便携标准库 ABI、宿主导出表、宿主 thunk。
- 热更新/回滚/排空/退役/卸载。
- Linux 实际运行（当前环境无运行器）。
- 性能、完整纯 Go 语料、真实业务模块。

**结论：整体方案尚未确认可行。** 规格书给出了实现设计，但 P0/P1/P2 核心门禁没有实现。下一步必须按规格书实现 P0/P1 最小原型，才能用运行结果确认或否定“共享区域规范 ABI + 统一镜像 + 动态 Runtime 注册”的可行性。不能把本报告中的部分实验当成完整方案已验证。

---

## 7. 本轮规格书修正

1. **Windows 异步 I/O**：§8.4 明确默认 `os.Open`/`os.Create` 不设置 `FILE_FLAG_OVERLAPPED`，不是自动 IOCP；宿主 fork 必须为适用普通文件改用重叠打开；测试需使用独立句柄或可控慢 I/O，不能把同句柄 `ReadAt` 当并发证明。
2. **新增 OS/架构**：§2.6 增加目标 OS/架构扩展流程，满足 G8 的规格要求。
3. **一次构建/一个镜像边界**：§1.4、§2.4 明确“一次构建任务、一次链接、一个镜像”的实现边界，同时记录编译器内部会为 OS 特定源码生成原生代码。
4. **需求文件**：[MyOS原始要求.md](<MyOS原始要求.md>) 保持冻结，未在本轮修改。

---

## 8. 结论

- **逐条核对**：除第 3 节/第 3.1 节/第 4.3 节关于“业务代码不得拆分、OS 特定纯 Go 边界”的硬冲突外，其余硬约束、原则和目标在规格层面有对应设计，其中多项仍需实现验证。
- **实际验证**：完成了 Windows 侧对象头、机器码、`runtime.GOOS`、构建标签、抢占、文件 I/O、PE 节和源码核验；Linux 只做静态检查；核心 P0/P1/P2 未实现。
- **方案可行性**：未确认。当前证据只支持部分假设，不支持宣称完整方案可落地。
- **必须保留的结论**：冻结要求中的 A（单份业务机器码、不得拆分）与 B（完整原生纯 Go，含编译期 OS 语义）对任意纯 Go 代码不能同时成立。当前规格采用统一镜像内 OS 特化区域的工程解释；该解释不满足 A 的严格字面，不能宣称完全符合原始要求。
