# MyOS 宿主加载与运行时复用专项技术方案

## 0. 文档目的与结论

本文件回答三个问题：

1. 当前设计下，宿主实现难度是否显著降低；
2. 难点是否主要在“把模块加载成原生 OS 二进制格式”，加载完成后的执行是否能完全复用宿主运行时；
3. 原规格书是否已经覆盖这部分；如果没有，给出可实施的专项方案和实现顺序。

结论：

- **是的，宿主运行时实现难度显著降低。** 模块镜像 `.myx` 里的业务代码已经是原生 amd64 机器码；加载并注册为 `moduledata` 后，模块的 goroutine、调度、GC、堆、栈、抢占、channel、map、panic/recover、defer、netpoll、定时器、finalizer、标准库调用和 OS I/O 全部复用宿主 Go Runtime 和宿主标准库。**不创建每模块进程、每模块线程、每模块 Runtime/调度器/GC/堆。**
- **但“难点主要在加载成原生 OS 二进制格式”这个说法不准确。** 当前设计**不把 `.myx` 转成 PE/ELF，也不重新编译业务代码**。`.myx` 已经是原生机器码；loader 做的是动态链接器/绑定器的工作：解析 `.myx`、映射代码和数据、按名字+ABI 解析 imports、重定位、修补跳板、规范化和注册类型/GC/栈图元数据、注册 `moduledata`、执行初始化并启动入口 goroutine。
- **真正困难的是四件事：**
  1. 共享的 loader/binder 核心与 ABI/重定位/跳板；
  2. **canonical 类型元数据、GC 根、栈图、reflect、接口/itab 的跨 OS 合同**（当前最大缺口）；
  3. 完整的宿主导出表/ABI wrapper/标准库覆盖；
  4. 生命周期、热更新/回滚/排空/退役/物理卸载，以及 Windows/Linux 的薄 OS 后端和安全加固。
- **加载并注册完成后的执行路径是完全复用的。** 不需要为模块重写调度器、GC、channel、map、panic/recover、defer、netpoll 或标准库；模块 `main` 只是宿主里的一个普通 goroutine，模块内 `go` 语句进入宿主调度器，模块里的标准库调用进入宿主标准库。
- 原规格书第 4、5、6、8 节分别写了 HostLoader、Runtime 注册、标准库/异步 I/O、实施顺序，但**没有把“实现难度分解、复用边界、共享 loader 核心 + OS 薄后端、canonical 类型/GC/ABI 合同、宿主导出 ABI wrapper”单独成章**。本文件就是该专项方案；规格书 §4.4 已引用本文件。

当前原型状态（截至本文件编写时）：
- 实现记录/跨 OS 移植指南见 [MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>)。

- 19 个自包含 `.myx` 在 Windows/Linux 使用同一 SHA256 通过：mod8、mod30、mod31、mod32、mod14、mod33、mod35、mod36、mod37、mod38、mod39、mod40、mod41、mod42、mod44、mod45、mod46、mod47、mod51。
- 宿主导出表当前 43 项 ABI=0；ABI 负向测试输出 `ABI mismatch for type:int: image 1 host 0`，exit 2。
- 当前已验证的跨 OS 能力包括：panic/recover、循环 defer 慢路径、map 删除/迭代、channel 发送/接收/close/range、select 与多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型描述符类型断言、宿主接口/itab 方法分派、双 goroutine/全局 channel、模块全局数据 GC 根。
- 当前明确未完成：canonical 类型注册表/reflect/接口 itab（mod46 仍宿主接口/itab）、接口类型断言、宿主 main 函数直接调用、完整标准库/ABI、Linux 透明 io_uring `os.File`、Linux/跨 OS 热更新与物理卸载、G7 性能目标、G8/G9。

---

## 1. 两个层次：模块镜像格式与宿主可执行格式

这是理解整个设计的前提。

| 层次 | Windows | Linux |
|---|---|---|
| 模块镜像 | 同一个 `.myx` 文件 | 同一个 `.myx` 文件 |
| 模块格式 | `.myx` TLV：sections/symbols/imports/relocs/pclntab/gofunc/类型/GC/ABI | 同一 `.myx` 格式 |
| 模块 imports | 只有名字和 ABI，不含宿主地址 | 同一组名字和 ABI |
| 宿主可执行格式 | PE | ELF |
| 宿主符号解析 | PE 符号表 | ELF 符号表 |
| 宿主导出表 | 名字+ABI → Windows 宿主地址 | 名字+ABI → Linux 宿主地址 |
| 加载时 | 解析 `.myx`，按名字/ABI 解析 imports，重定位到宿主地址，映射，注册 moduledata | 同一流程 |
| 模块机器码 | 原生 amd64，同一段机器码 | 同一段机器码 |

要点：

- **PE/ELF 是宿主可执行文件的格式，不是模块格式。** hostloader 用自己的 PE/ELF 符号表查找宿主自己的 `runtime`、标准库、运行时符号，并据此构建 `hostExports`。
- **模块的符号表在 `.myx` 里。** 模块的 sections、symbols、imports、relocs、pclntab、gofunc、类型/GC/ABI 元数据由镜像构建器写入 `.myx`；hostloader 解析 `.myx`；PE/ELF 解析器只用于查找宿主符号。
- 模块的 imports 只有名字和 ABI，例如 `runtime.morestack_noctxt`、`type:myos/mod46.I`、`strings.ToUpper`；模块里没有这些函数或类型的宿主地址。
- Windows 宿主从自己的 PE 中找到 `runtime.morestack_noctxt` 的地址，Linux 宿主从自己的 ELF 中找到另一个地址；两边各自构建导出表，加载器把模块中的调用、类型加载和数据指针重定位到自己的地址。**模块文件本身不变，SHA256 不变。**
- 模块的机器码是原生 amd64；同一个 `.myx` 里的机器码在 Windows/Linux 上是同一段。宿主 runtime/stdlib 提供与 OS 相关的实现，模块的调用在加载时绑定到宿主地址。
- OS 专属代码是单独的 OS-targeted 模块（`target=linux`/`windows`），不要求跨 OS；它仍然共享宿主 Runtime。Portable 模块只承载 OS-neutral 的纯 Go 业务代码。

---

## 2. 复用边界：哪些复用，哪些需要新增

| 能力/组件 | 每模块 | 每 OS 宿主 | 共享/复用 | 说明 |
|---|---|---|---|---|
| 业务模块机器码 | 是（`.myx`） | 否 | 模块加载后直接执行 | 原生 amd64，无解释器/VM/指令翻译 |
| 宿主 Go Runtime：调度器、GC、堆、栈、抢占、netpoll、定时器、finalizer | 否 | 是 | 模块完全复用 | 不为模块创建 Runtime/进程/线程 |
| 宿主标准库 | 否 | 是 | 模块按 imports 调用 | 标准库允许按 OS 分别构建；模块代码不变 |
| 模块 goroutine / `go` 语句 | 是 | 否 | 进入宿主调度器 | 模块 goroutine 就是宿主 goroutine |
| 模块 `main` | 是 | 否 | 宿主普通 goroutine | 不是每模块进程入口 |
| 类型系统 / reflect / 接口 itab | 模块类型元数据 | 宿主类型注册表 | 共享类型系统，需 canonical 合同 | 当前最大缺口 |
| 宿主导出表 / ABI wrapper | 模块 imports | 是 | ABI 合同一致 | 宿主地址可不同，ABI 必须匹配 |
| 模块 loader / binder | 是 | 共享核心 + OS 薄后端 | 核心逻辑共享 | 解析、重定位、映射、注册、跳板 |
| 类型/GC/栈图元数据 | 是 | 宿主注册表 | 需 canonical 化 | 当前最大缺口之一 |
| 生命周期/热更新/回滚/排空/退役/卸载 | 是 | 是 | 共享宿主 Runtime | 不创建专属进程/线程 |
| OS 映射/保护/展开/安全/异步 I/O | 否 | 是 | 薄后端 | Windows/Linux 差异集中在这里 |
| 性能/trampoline/ABI wrapper | 是 | 是 | 调用路径共享 | 小函数调用开销需优化 |

### 2.1 完全复用的部分

模块加载并注册后，以下全部复用宿主：

- Go 调度器、G/M/P、抢占、栈增长、栈回溯；
- GC、堆、写屏障、扫描、终结器；
- channel、select、map、slice、string、interface、panic/recover、defer；
- netpoll、定时器、finalizer、信号、进程级状态；
- 标准库实现、OS 系统调用、文件/网络/时间/同步原语；
- `os.Args`、环境变量、工作目录、stdio、信号、`os.Exit`、`GOMAXPROCS`、GC 设置。

因此，模块加载完成后的**执行路径**不需要重新实现，也不应该重新实现。模块业务代码与宿主 Go 代码共享同一个 Runtime、同一个堆、同一个类型系统、同一个 netpoll。

### 2.2 需要新增/规范化的部分

- **Loader/binder**：`.myx` 解析、校验、映射、imports 解析、重定位、跳板、moduledata 注册；
- **canonical 类型/GC/栈图/接口 itab 合同**；
- **完整宿主导出表 + 稳定 ABI wrapper + 完整标准库导出**；
- **生命周期**：init/main、热更新、回滚、排空、退役、物理卸载、跨代类型身份；
- **OS 薄后端**：宿主符号提取、映射/保护、W^X、展开/SEH、安全加固、异步 I/O；
- **性能路径**：跳板/PLT/ABI wrapper 的小函数调用开销。

---

## 3. 目标架构：共享 Loader Core + 薄 OS Backend

### 3.1 组件划分

```text
┌─────────────────────────────────────────────────────────────┐
│ 共享 Loader Core（OS 无关源码，按 OS 分别编译）              │
│  - ImageParser / Validator：.myx、target、ABI、签名、校验     │
│  - Symbol/Import/Reloc 模型                                  │
│  - ImportResolver：名字+ABI → 宿主导出表                     │
│  - Relocator / Trampoline                                    │
│  - TypeRegistry：canonical 类型/GC/栈图/接口 itab             │
│  - ModuleRegistry：moduledata、GC 根、typelinks、PC 查找      │
│  - Lifecycle：init/main/retire/unload 状态机                 │
└─────────────────────────────────────────────────────────────┘
              │ 调用
┌─────────────────────────────────────────────────────────────┐
│ OS Backend（每 OS 薄层）                                     │
│  - HostSymbols：PE/ELF 符号提取                               │
│  - Memory：CreateFileMapping/MapViewOfFile/VirtualAlloc/mmap  │
│  - Protect：W^X / VirtualProtect / mprotect                   │
│  - Unwind：RtlAddFunctionTable / ELF unwind / SEH             │
│  - Thread/Signal/Process                                      │
│  - Security：CFG/CET/签名/allowlist                           │
│  - AsyncIO：IOCP / io_uring                                   │
│  - HostRuntime/Stdlib 构建与宿主导出表                        │
└─────────────────────────────────────────────────────────────┘
              │ 复用
┌─────────────────────────────────────────────────────────────┐
│ 宿主 Go Runtime + 标准库（每 OS 构建）                       │
│  调度器、GC、堆、栈、抢占、netpoll、channel、map、panic、     │
│  recover、defer、reflect、接口 itab、OS 系统调用              │
└─────────────────────────────────────────────────────────────┘
```

### 3.4 可维护性、跨 Go 版本、跨 OS 的硬约束

MyOS 需要长期跟进 Go 版本并移植到其他 OS，因此实现必须遵守以下原则：

1. **共享 core 单一真源。** `.myx` 解析、imports/ABI 解析、重定位、类型 canonical 化、GC/栈图、moduledata 构造、init 顺序、manifest 读取都放在 OS 无关的 `cmd/myoscore`。OS main 只保留薄 backend（符号提取、映射/保护、调用/跳板、OS I/O、unwind/security）。
   - 当前已落地：`cmd/myoscore` 承载 `HostExport`、`HostTypePtr`、`HostTypeKey`、`HostTypeExports`、`AutoSymbolExports`，pclntab/字符串/GC mask 共享辅助（`ReadString`、`FindFunc`、`FindFuncMaybe`、`BuildDataGCMask`），OS 无关的 `.myx` 容器解析器（`ParseImage`/`ImageBuilder`），模块 init task 依赖排序（`InitSymbol`/`InitReloc`/`InitTaskOrder`），OS 无关的重定位器（`RelocState`/`Relocate`），runtime `moduledata`/pclntab 布局类型（`ModuleData`/`PCHeader`/`Functab`/`BitVector` 等），共享 `moduledata` 构造/注册（`ModuleDataInput`/`BuildModuleData`）；Linux/Windows loader 已改为调用它，并已移除 mod14/33/35/36/40/41/45/47 的模块专用数据补丁（通过重建镜像 + 通用重定位/类型/GC 处理）。已复用 Go 链接器实现 `-myoskeepall` + 全标准库 blank-import 宿主，删除 35 个手工标准库函数导出；并新增 `-myosmanifest` 构建期类型 manifest，双端 loader 删除 43 条手工 `type:` 条目。函数/数据/itab/ABI hash 扩展、通用 canonical interning 仍是下一步。
   - 已移入：`.myx` 解析、重定位、GC mask、moduledata 构造、init 顺序、manifest 读取、通用测试 harness（`HarnessEnv`/`RunTests`）。下一步：把 loader 主加载流程本身抽成共享 core + OS backend，并让链接器直接输出 `.myx`。
2. **薄 OS backend 接口。** 新 OS 只实现 `HostSymbols`（ELF/PE/Mach-O）、`Map/Protect`、`Call/Trampoline`、OS I/O、unwind/security；不复制 loader 核心。OS-targeted 模块只切换对应 OS 的 host/stdlib manifest。
3. **fork overlay 最小化。**
   - 优先新增文件并加 build tag：`runtime/myos_register.go`、`reflect/myos_alias.go`、`os/myos_alias.go`、`sync/atomic/myos_alias.go`、`internal/poll/uring_linux.go`、`internal/poll/uring_stub.go`；
   - 对上游文件的修改保持最小 hunk（例如 `internal/poll/fd_unix.go` 的少量 hook），记录在 patch 系列/文档；
   - 每次升级 Go：重新应用 overlay，跑双端 CI + 语料；manifest/ABI hash/build ID 检查防止漂移；
   - loader 核心不放 `modNN` 测试分支；测试由外部 harness/脚本驱动。
4. **自动导出优先于手工表。** 宿主导出从宿主二进制符号表 + runtime typelinks（后续是构建期 manifest）自动生成；手工 `hostExports` 只作 fallback。最终 manifest + canonical interning 完成后删除逐 API 条目和按类型加的 fork 别名。
5. **OS 中立 manifest。** manifest 包含 Go 版本、GOOS/GOARCH、build ID、函数/数据符号、ABI/签名 hash、类型描述符、itab 地址；格式跨 OS 一致，生成器只隔离 OS 符号提取部分。
6. **新 OS 移植清单。** 实现 backend + manifest generator + OS I/O 后端，复用同一 `.myx` 格式、同一 core、同一 ABI 规则；portable 模块只依赖跨 OS 一致的符号/ABI，OS 专属模块使用对应 OS manifest。

### 3.2 模块加载流程（目标版）

```text
Load(path):
  1. 读取 .myx，校验容器/签名/目标/ABI/构建 ID/版本
  2. 解析 sections、symbols、imports、relocs、pclntab、gofunc、
     type metadata、GC/stack metadata
  3. 校验 target：Portable 接受任意支持的 OS/架构；OS-targeted 只接受匹配目标
  4. 解析 imports：按名字+ABI 查宿主导出表；检查签名/类型/GC 元数据/ABI
  5. 映射模块：代码段、数据段、只读段、跳板/类型槽
  6. 应用重定位；外部调用经跳板/稳定 ABI wrapper；校验重定位范围
  7. 类型/GC/栈图规范化：类型注册、接口 itab、GC 根、stack map、typelinks
  8. 设置权限：代码 RX、数据 RW、只读 R；生产环境 W^X
  9. 构造 moduledata；注册模块、类型、itab、GC 根、PC 查找
 10. 执行包 init（按链接顺序）；启动模块 main goroutine；返回 handle
```

### 3.3 加载后复用的边界

- 模块的 `main` 由宿主在普通 goroutine 中调用；
- 模块内 `go` 语句进入宿主调度器；
- 模块内标准库调用经 imports 进入宿主标准库；
- 模块内 channel/map/select/defer/panic/recover 使用宿主实现；
- 模块内 interface 调用使用宿主 itab；
- 模块内 `reflect` 使用宿主 reflect + canonical 类型元数据；
- 模块内 `os.File` 使用宿主标准库的异步 I/O 实现；
- 模块的 GC 根、栈图、类型元数据由 loader 注册到宿主 Runtime；
- 模块退役/卸载由生命周期状态机处理，不创建每模块 Runtime/线程/进程。

**loader 的工作在注册和入口启动后基本结束；后续执行全部复用宿主 Runtime。**

---

## 4. 当前设计中的“难点”重新划分

### 4.1 不是难点：把 `.myx` 转成 PE/ELF

当前不转。`.myx` 里已经是原生 amd64 机器码；loader 直接映射、重定位、绑定 imports、注册 moduledata。没有业务源码重编译，没有字节码/VM，没有指令翻译。PE/ELF 只是宿主自己的可执行格式和宿主符号来源。

### 4.2 真正的难点

#### 难点一：Loader/binder + 重定位/跳板/ABI

- `.myx` 解析、校验、target/ABI 检查；
- 名字+ABI 的 imports 解析，宿主导出表构建；
- 重定位类型、跳板、类型槽、数据指针修补；
- 映射/保护/展开/异常/安全；
- 失败语义：注册前失败释放映射；注册后失败保留并标记；
- 生产环境 W^X、SEH、CFG、CET、签名、allowlist。

#### 难点二：canonical 类型元数据 / GC 根 / 栈图 / reflect / 接口 itab（当前最大缺口）

当前原型只验证了：

- mod45：宿主提供同名类型，类型断言 `global.(T).X` 通过；
- mod46：宿主提供接口类型、实现和 itab，模块全局接口调用 `M()` 通过；
- mod14：泛型字典/shape 通过；
- mod5/mod7 等单平台参考原型：模块类型/接口/itab 参考路径通过。

但当前仍缺少：

- 模块类型描述符的 canonical 化；
- 类型名/包路径/方法集/接口满足关系；
- 模块类型与宿主类型的统一 `ModuleID`/`TypeID`；
- 模块类型的 GC bitmap、stack map、typelinks；
- 模块接口的 itab 构造和类型断言；
- 模块全局数据的 GC 根；
- reflect 对模块类型的完整支持；
- 跨代类型身份、退役/卸载时类型/itab/GC 根的移除。

已观察到的失败路径：

- 直接调用宿主 main 包函数（返回接口/指针/接收 interface 参数）触发宿主 `fmt`/`internal/poll` 路径崩溃；
- 模块 `reflect` 导入镜像包含 `reflect.flag.kind` 等 reflect 内部符号，当前导出表无法解析；
- 接口类型断言 `any→I` 调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；
- 宿主同名类型/reflect/接口 itab 尝试触发运行时崩溃。

这些不是“模块格式按 OS 分叉”，而是 **canonical 类型/GC/ABI 合同和宿主导出 ABI wrapper 尚未完成**。专项方案必须先把这一层做对。

#### 难点三：完整宿主导出表 / ABI wrapper / 完整标准库

- 当前只有 43 个导出项、4 个标准库函数；
- 模块 imports 是名字+ABI；宿主地址可以按 OS 不同，但 ABI 合同必须一致；
- 需要完整标准库导出、版本化 ABI、签名/类型/GC 元数据、allowlist；
- 宿主 main 包函数、类型、接口值不能以裸指针形式暴露给模块；
- 所有模块可见的宿主服务应通过**稳定 ABI wrapper**暴露。

#### 难点四：生命周期 / 热更新 / 回滚 / 排空 / 退役 / 物理卸载

- 模块注册、代际、路由快照、在途引用、排空、回滚、退役；
- 类型/itab/GC 根/PC 查找的动态增删；
- 跨代类型身份；
- 物理卸载必须证明无引用；
- 不创建每模块 Runtime/线程/进程；
- Linux/跨 OS 尚未完成，Windows 只有参考原型。

#### 难点五：OS 薄后端与安全

- Windows：PE 符号提取、映射/保护、W^X、`RtlAddFunctionTable`/SEH、CFG/CET、签名、IOCP；
- Linux：ELF 符号提取、`mmap`/`mprotect`、ELF unwind、信号、io_uring；
- 两者共享 loader core；OS 差异限制在薄后端；
- 当前原型 Windows 使用 `CreateFileMapping`/`MapViewOfFile`（Kaspersky 环境），仍为 RWX；Linux 为 QEMU TCG 验证。

#### 难点六：性能 / 跳板 / ABI wrapper 开销

- 小函数调用、标准库调用、跳板/PLT 开销；
- G7 目标 0.97/0.90；
- 当前初测有波动，MaxInt 等小函数调用开销明显；
- Linux 原生性能尚未测量（QEMU TCG 不是原生环境）；
- 需要正式基准方法（独立进程、绑核、中位数、长采样）。

---

## 5. 宿主导出表与稳定 ABI wrapper 设计

### 5.1 目标

- 模块 imports 只有**名字+ABI**；
- 宿主导出表是**名字+ABI+签名/类型/GC 元数据 → 稳定 ABI wrapper/函数**；
- 宿主地址可以按 OS 不同；ABI 合同必须一致；
- 模块镜像不包含宿主地址，不因 OS 重新构建；
- 所有模块可见的宿主服务都通过稳定 ABI wrapper 暴露；模块不直接调用任意宿主 main 包函数，不直接持有宿主 main 包类型/接口值。

### 5.2 为什么需要 wrapper

当前原型中，自定义宿主服务（如 `hostT`、`hostUseType`、`hostMakeI`、`hostType`）通过 `reflect.ValueOf(fn).Pointer()` 取得裸函数地址并写入宿主导出表。这个做法适合原型，但存在：

- 宿主 main 包函数没有稳定 ABI 合同；
- 宿主类型/接口值/类型描述符直接泄漏给模块；
- 函数可达性、栈图、GC 元数据、接口 ABI 没有统一约束；
- 链接器可能把未使用的方法替换为 `runtime.unreachableMethod`；
- 模块直接调用宿主 main 包函数后，宿主 `fmt`/GC 路径出现崩溃；
- 反射/接口参数/返回值的类型元数据不在 canonical 合同内。

目标设计：

- 在宿主侧建立专门的 **Host Export 包**（按 OS 构建），每个导出项是一个稳定 ABI wrapper；
- wrapper 使用 canonical 类型（`int`、`string`、`[]byte`、`error`、canonical 模块类型/接口等），不暴露宿主 main 包私有类型；
- wrapper 标记 `//go:noinline`，在宿主中保持可达，不依赖偶然的链接器保留；
- wrapper 内部可以调用宿主 runtime/stdlib/reflect，但模块只看到稳定 ABI；
- wrapper 的参数/返回值/栈图/GC 元数据由宿主侧保证；模块调用点只按名字+ABI 调用；
- 导出表记录 ABI 版本、签名、类型/GC 元数据、allowlist 标记；
- 模块 import 的名字+ABI 与导出表匹配才允许加载；ABI 不匹配拒绝。

示例（目标形态）：

```go
// Host Export 包；不是模块源码，模块只通过 import 名字+ABI 调用
//go:noinline
func ExportReflectKind(v any) int {
    return int(reflect.TypeOf(v).Kind())
}
```

模块侧：

```go
func hostReflectKind(any) int // import: myos/host.ExportReflectKind, ABI=0
func Run() int { return hostReflectKind(0) }
```

注意：上面的 `any` 参数仍然需要 canonical 类型/接口 ABI；如果当前模块调用宿主函数时 interface 参数 ABI 仍不稳定，wrapper 也需要在 ABI 层解决 interface 参数/返回的 canonical 表示。wrapper 不是“绕过 ABI”，而是把 ABI 固定在一处，便于验证和演进。

### 5.3 完整标准库导出

- 宿主按 OS 构建标准库；
- 模块使用普通标准库 API；
- 宿主导出表覆盖模块可能导入的标准库符号；
- 每个导出项有 ABI 版本、签名、类型/GC 元数据；
- 宿主标准库实现按 OS 不同；模块代码不变；
- 宿主保留模块可能导入的符号；宿主体积增大是可接受代价；
- 当前 43 项/4 个标准库函数只是原型子集，不是上限。

---

## 6. canonical 类型元数据 / GC / 栈图 / reflect / 接口 itab

### 6.1 目标合同

每个类型需要统一表示：

```text
ModuleID        // 宿主类型为 0；模块类型唯一
TypeID          // 模块内唯一；跨代规则明确
Kind / Size / PtrBytes / Hash / TFlag / Align / FieldAlign
Equal / GCData / Str / PtrToThis
Name / PkgPath / Namedata
Methods / Interface method set
Field layout / embedded fields
GC bitmap / stack map
Typelinks / itab / type equality
```

模块镜像的 `.myx` 需要携带（或可被 loader 从模块对象/规范元数据重建）：

- 类型描述符和 name/package 数据；
- 字段/方法/接口方法集；
- GC bitmap / ptrdata / 栈图；
- 类型间引用（指针类型、数组/切片/map/chan/函数/接口/结构体字段）；
- 模块 ID/类型 ID/ABI 版本/校验和；
- 需要由宿主注册的类型、itab、GC 根、typelinks。

### 6.2 类型注册流程

```text
1. 解析 .myx 类型段
2. 校验 kind/size/ptrdata/name/fields/methods/GC/stack 元数据
3. 在宿主 TypeRegistry 分配 canonical 类型描述符
4. 解析类型引用（host 类型 ID=0；模块类型按 ModuleID/TypeID）
5. 构造接口 itab（模块接口 × 模块/宿主实现）
6. 将类型加载、类型断言、接口调用、类型描述符数据重定位到 canonical 类型
7. 注册 typelinks、itab、GC 根、stack map、PC 查找
8. 退役/卸载时按引用计数移除；跨代类型身份按 ModuleID/TypeID 规则处理
```

### 6.3 与宿主类型的关系

- 宿主类型是 `ModuleID=0`；
- 模块类型是 `ModuleID!=0`；
- 同名但不同模块/不同构建的类型不合并；
- `reflect.Type.PkgPath` 保持源码路径；
- 模块类型与宿主类型/其他模块类型的接口满足关系由 TypeRegistry 计算 itab；
- **Go `abi.Type` 的 `TypeOff` 是 32 位相对偏移**：模块映射与宿主类型距离必须 <2GB，或使用 canonical 类型表/运行时类型解析扩展；当前已让模块映射接近宿主类型 ±2GB，但 name data/type data 仍需链接器布局；
- **方法类型指针必须 canonical 相等**：模块接口的方法类型与宿主实现的方法类型必须 intern 到同一类型；当前已把 `type:func() int` 映射到宿主 canonical 类型，`type:.namedata` 已生成 `abi.Name` 头；但 type name/`Str`/`TypeAssertionError` 类型数据布局仍未完整；
- **object 的 type data 不是链接器最终布局**：镜像构建器需要执行 Go 链接器的类型/name data 变换（`abi.Name` 结构、类型偏移表等），或使用 linked final type metadata；已实现 `type:.namedata` 的 Name 头，但 type name/`Str`/类型数据布局仍不完整，`getitab`/`TypeAssertionError` 仍失败；
- 跨代更新时，新代模块类型与旧代类型是否同一身份，由 ModuleID/TypeID/代际规则决定，不能简单按名字合并。

### 6.4 模块全局数据 GC 根

当前原型的模块全局数据（如 mod41/mod47 的全局 channel）没有注册为 GC 根，测试通道仍被 `Run` 栈引用才保持存活。目标设计：

- 镜像携带数据段 GC 位图或类型/指针布局；
- loader 把模块数据段、全局变量、类型/itab 注册为 GC 根；
- 写屏障继续使用宿主 `runtime.writeBarrier`/`gcWriteBarrier*`；
- 退役/卸载时移除 GC 根；必须证明无引用；
- 跨代共享类型/itab 的引用计数。

### 6.5 reflect / 接口 / 类型断言

- 模块调用宿主 reflect 函数必须走稳定 ABI wrapper；
- wrapper 内部使用宿主 reflect + canonical 类型；
- 模块类型在宿主 reflect 中应显示正确 Kind/Name/PkgPath/方法集；
- 接口 itab 由 TypeRegistry 构造；模块接口调用、类型断言、类型 switch 使用 canonical itab；
- 接口参数/返回值的 ABI 必须固定并测试；
- 不能依赖宿主 main 包同名类型/宿主 itab 作为最终实现；mod45/mod46 的宿主提供方案只是原型过渡。

### 6.6 当前失败路径与专项解决方向

| 失败路径 | 现象 | 目标解决方向 |
|---|---|---|
| 宿主 main 函数直接调用 | 返回接口/指针/接收 interface 参数后宿主 `fmt`/`internal/poll` 崩溃 | 稳定 ABI wrapper；不暴露裸宿主 main 函数；固定 interface/类型参数 ABI |
| 模块 reflect 导入 | 镜像包含 `reflect.flag.kind` 等 reflect 内部符号，导出表无法解析 | 模块不直接链接 reflect 内部；通过宿主 reflect ABI wrapper；canonical 类型元数据 |
| 接口类型断言 `any→I` | 调用 `runtime.typeAssert`/`panicnildottype` 后崩溃 | canonical itab/type registry；host `runtime.typeAssert` 路径规范化；接口 ABI 测试 |
| 模块接口类型 × host impl `getitab` | 方法类型已通过模块映射 ±2GB/`type:func() int` 映射为宿主 canonical 类型；`type:.namedata` 已生成 `abi.Name` 头；但 `getitab` 仍返回 `missingMethod=*mod46.I`/`TypeAssertionError` 接口类型名解析 slice bounds；type name/`Str`/类型数据布局仍未完整 | 完成 Go 链接器的类型/name/type data 布局，或使用 linked final type metadata；canonical type registry |
| 宿主同名类型/宿主 itab | 原型能过部分断言/方法调用，但类型名/reflect/GC/类型身份不完整 | 从镜像类型元数据构造 canonical 类型；不再依赖宿主预定义同名类型 |
| 全局数据 GC 根 | 全局 channel 未注册为根 | 镜像数据 GC 位图；loader 注册 GC 根；卸载移除 |

---

## 7. 生命周期 / 热更新 / 物理卸载

### 7.1 模块生命周期

```text
Loaded → Registered → Initialized → Active
                         │
                         ├── Retiring → Drained → Retired → Unloaded
                         └── Failed
```

- `Loaded`：镜像已映射，imports/relocs 已解析，尚未注册；
- `Registered`：moduledata/类型/itab/GC 根已注册；
- `Initialized`：包 init 完成；
- `Active`：入口 goroutine 已启动；
- `Retiring`：停止新路由/新调用，允许在途调用完成；
- `Drained`：在途引用归零；
- `Retired`：旧代不可再进入；
- `Unloaded`：确认无引用后释放映射、类型、itab、GC 根。

### 7.2 热更新

- 新旧代共享同一 Runtime/堆；不创建专属进程/线程；
- 路由请求取快照并增加在途引用；调用锁外执行；defer 释放；
- 新代初始化/就绪后切换；失败回滚旧代；
- 旧代排空/退役/卸载；
- 跨代类型身份：类型元数据带 ModuleID/代际；接口 itab/类型断言按身份规则处理；
- 模块 `main` 返回不代表模块已无 goroutine/回调/定时器/异步请求；卸载前必须确认。

### 7.3 物理卸载

- 默认 `Busy`/保留映射；只有证明无引用才解除；
- 需要处理：moduledata、GC 根、typelinks、itab、PC 查找、类型注册表、异步请求、定时器、finalizer、goroutine 栈/闭包、模块数据、代码/数据映射；
- 不创建每模块 Runtime/线程/进程；
- Windows/Linux 都需要测试；当前 Windows 只有参考原型，Linux/跨 OS 未完成。

---

## 8. OS 薄后端

### 8.1 Windows

- 宿主符号：PE 符号表；
- 映射：`CreateFileMapping`/`MapViewOfFile` 或生产环境 `VirtualAlloc`/`VirtualProtect`；
- W^X：代码 RX、数据 RW、只读 R；
- 展开/异常：`RtlAddFunctionTable`；SEH；
- 安全：CFG、CET、签名/信任、allowlist；
- 标准库：IOCP/重叠 I/O，`os.Open` 对普通文件设置 `FILE_FLAG_OVERLAPPED`；
- 当前原型：Kaspersky 阻止 `VirtualAlloc`，使用 `CreateFileMapping`/`MapViewOfFile`；仍为 RWX。

### 8.2 Linux

- 宿主符号：ELF 符号表；
- 映射：`mmap`/`mprotect`；
- 展开/异常：ELF unwind；信号；栈回溯使用宿主实现；
- 标准库：io_uring 普通文件异步 I/O；
- 当前原型：QEMU TCG + Alpine 内核 + 自定义 initramfs；io_uring 平台读已验证，但透明 `os.File` 集成尚未完成。

### 8.3 共享部分

- `.myx` 解析/校验/重定位/类型/GC/ABI/生命周期核心共享；
- 模块文件同一 SHA256；
- 宿主导出表按 OS 构建，但 ABI 合同一致；
- 模块 imports 名字+ABI；ABI 不匹配拒绝；
- 宿主 Runtime/标准库按 OS 构建；模块代码不变。

---

## 9. 性能与基准

- 模块业务代码是原生机器码，执行复用宿主 Runtime；性能开销主要来自：
  - 模块调用入口；
  - 外部调用跳板/PLT；
  - 宿主 ABI wrapper；
  - 标准库调用路径；
  - 小函数调用。
- 当前 G7 初测（Windows 原生，module/native 时间比）：
  - `SumSlice(1M)` 0.866–0.993；
  - `SumSlice(10)` 0.877–1.130；
  - `mod30.Run` 1.020–1.125；
  - `mod32.Run` 0.800–1.212；
  - `MaxInt` 1.750–2.333；
  - `mod31.Run` 0.955（单次）。
- 结果波动明显；小函数调用开销明显；G7 的 0.97/0.90 目标尚未建立；Linux 原生性能未测（QEMU TCG 不能作为原生性能对照）。
- 目标优化：
  - 稳定 ABI wrapper 的调用路径优化；
  - 热路径减少跳板/间接跳转；
  - 直接调用宿主稳定函数（在 ABI 允许时）；
  - 避免小函数 wrapper 开销；
  - 独立进程、绑核、中位数、长采样的正式基准；
  - Linux 原生性能环境。

---

## 10. 实施顺序与里程碑

### Phase 0：冻结合同

- 冻结 `.myx` 类型/GC/栈图/ABI 元数据格式；
- 冻结宿主导出表记录格式：名字、ABI、签名、类型/GC 元数据、allowlist；
- 冻结 Host Export ABI wrapper 规则；
- 更新规格书/验证矩阵；
- 产出：ABI/类型/GC 合同文档 + 测试矩阵。

### Phase 1：类型/GC/ABI/reflect/接口（最高优先级）

- 宿主导出 ABI wrapper；
- canonical 类型注册表：ModuleID/TypeID、类型名/包路径、方法集、itab、GC bitmap、stack map、typelinks；
- 模块数据 GC 根；
- 模块接口/类型断言/reflect 路径；
- 修复当前 mod43/45/46/48/49/50 相关失败路径；
- 完整标准库导出表（先覆盖常用标准库，再扩展）；
- Windows/Linux 双端测试；ABI 负向测试；
- 验收：模块定义类型/接口/reflect/类型断言/全局数据 GC 根跨 OS 通过；完整标准库导出表可加载。

### Phase 2：共享 loader core + OS 后端 + 异步 I/O

- 抽取共享 loader core 与 OS backend 接口；
- Windows 生产映射/保护/W^X/SEH/CFG/CET/签名；
- Linux `mmap`/`mprotect`/ELF unwind/信号；
- Linux 透明 io_uring `os.File`；
- Windows IOCP 透明 `os.File` 回归；
- 宿主标准库按 OS 构建与导出；
- 验收：同一 `.myx` 双端；Linux io_uring `os.File` 语义；Windows IOCP 回归。

### Phase 3：生命周期/热更新/物理卸载

- 模块注册/代际/路由/排空/回滚/退役/卸载；
- 类型/itab/GC 根/PC 查找动态增删；
- 跨代类型身份；
- 物理卸载条件与验证；
- Linux/跨 OS 热更新；Windows 参考原型迁移；
- 验收：热更新、回滚、排空、退役、受限物理卸载在双端通过；无每模块 Runtime/线程/进程。

### Phase 4：完整语料、性能、G8/G9

- 完整纯 Go 语料：reflect、interface/itab、泛型、map/channel/select、panic/recover、defer、goroutine、init/main、标准库、OS 语义；
- 正式性能基准：G7 0.97/0.90；
- 新宿主扩展性、可维护性；
- 可复现证据、最终验收报告。

### 立即下一步

1. 先做 **宿主导出 ABI wrapper + canonical 类型注册表 + 模块数据 GC 根**；这是当前所有类型/reflect/接口失败路径的共同基础。
2. 用 mod45/mod46 的现有测试作为回归基线，新增：
   - 模块定义类型 + reflect；
   - 模块定义接口 + 宿主实现；
   - 接口类型断言 `any→I`；
   - 宿主服务 wrapper（无裸宿主 main 函数）；
   - 模块全局数据 GC 根；
3. 再推进 Linux io_uring `os.File`、热更新/物理卸载、完整标准库导出和 G7。

---

### 当前状态与下一步（2026-12-23）

- 已通过双端 CI 的镜像：44 个（含 mod63 direct reflect、mod75 os 文件 API、mod76 reflect.Value）。
- 已完成：自动宿主导出（宿主符号表 + runtime typelinks）第一版；共享 `cmd/myoscore` 导出/类型键代码；Linux io_uring 普通文件后端（mod75 `io-uring submits=3 completions=3`）；Windows 普通文件 `FILE_FLAG_OVERLAPPED`/runtime IOCP 路径。
- 已完成：`-myoskeepall` + 全标准库 blank-import 宿主；`-myosmanifest` 构建期全部 text/data ABI 版本 + 类型 manifest，loader 优先 ABIInternal；手工导出表仅剩 `runtime.memequal64·f`/`runtime.interequal·f`；测试 harness/mod46 注入移入共享 `cmd/myoscore`；mod77 验证 G4 真异步抢占；mod78 验证 G6 并发文件 I/O；`.myx` 新增 rodata section 修复 stack object GC mask 基址；loader 支持 `MYOS_IMAGES` 多代加载，并加入 mod79a/b 热更新/回滚冒烟（同进程加载/切换/旧代 goroutine/回滚）。已实现 G5 宿主侧 generation registry（Ready/Active/Draining/Retired、Acquire/Release refcount、Busy 退役拒绝、Drain、Rollback）并通过双端 CI；下一步：G5 真实加载/路由表/隐藏引用追踪/受限物理卸载；G7 基准框架已加入但比值不稳定且低于 0.97；mod14 泛型实例在后台 GC 下栈展开崩溃，记录为待修复的泛型/栈映射问题；ABI 签名/版本哈希与 itab；合成 equal 符号通用化；链接器直接输出 `.myx`；通用 canonical 类型 interning；io_uring 取消/关闭竞态与完整 G4/G6 验收。
- 未完成：跨模块类型身份、热更新/回滚/排空/退役/受限物理卸载、G7/G8/G9、完整纯 Go 语料、生产级安全（W^X/SEH/CFG/CET/签名）。

## 11. 当前进展与缺口对照

### 已实际验证（原型）

- 44 个自包含 `.myx` 在 Windows/Linux 使用同一 SHA256 通过；
- 自动宿主导出（宿主符号表 + runtime typelinks）第一版；手工表作 fallback；
- 单进程/共享 Go Runtime：模块 goroutine、闭包 goroutine、双 goroutine、模块 init/main、多包/多 init 顺序、模块 main 在普通 goroutine；
- 原生机器码、无解释器/VM；
- panic/recover、循环 defer 慢路径、map、channel、select、selectgo；
- 泛型基础类型（mod14）；
- 模块接口 × 模块实现（静态 itab/getitab）、模块实现 × 宿主接口、error、fmt.Stringer、多方法/未导出方法、any→I 类型断言、类型 switch、断言失败路径；
- 宿主 fmt/reflect 格式化模块类型（%v/%+v/%T/指针/slice）、模块直接 import reflect（mod63）、reflect.Value（mod76）；
- 模块堆分配宿主类型、模块全局 GC 根、模块自定义类型 GCData/interface/slice/pointer 字段精确 GC 位图（mod72/73/74）；
- 标准库调用：sort/strings/bytes/strconv、sort.Slice 回调模块闭包、strings.Builder、time.Time、os 文件 API（mod68-71/75）；
- Linux io_uring 普通文件后端（mod75，CI run 51253620736）；
- 双端同镜像的 Windows/Linux 测试输出和 QEMU 结果。

### 未完成

- 构建期 manifest 的 ABI 签名 hash/itab 扩展与 runtime fallback 收敛；
- ABI 签名/版本/类型布局哈希校验；
- 通用 canonical 类型 interning（不再按未导出类型逐个加 fork 别名）；
- 跨模块类型身份；
- Linux/跨 OS 热更新/回滚/排空/退役/受限物理卸载；
- loader 核心完全移入 `cmd/myoscore`、移除 loader 中的 `modNN` 测试分支与逐 API 手工导出；
- Windows 生产级 W^X/SEH/CFG/CET/签名；
- G7 性能目标、G8/G9、完整纯 Go 语料与可复现证据。

### 结论

- 当前设计确实显著降低了宿主 Runtime 的实现难度：模块执行完全复用宿主 Go Runtime/标准库/OS 实现；
- 但 loader/binder、canonical 类型/GC/ABI、完整标准库导出、生命周期/OS 后端仍然是实质工作；
- 当前最大缺口不是模块格式分叉，而是类型元数据/GC 根/reflect/接口 itab 和完整标准库/ABI；
- 本文件是专项技术方案；后续实现按第 10 节 Phase 1 → Phase 4 推进。
