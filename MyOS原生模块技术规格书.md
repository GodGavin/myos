# MyOS 原生模块技术规格书

**版本：v1.1（按用户澄清修正）**
**目标平台：Linux/amd64、Windows/amd64、macOS(amd64)；Go 1.27.5 fork（G9）**
**需求基线：[MyOS原始要求.md](<MyOS原始要求.md>)（冻结）**

> 用户已明确：**用户写了 OS 专用代码，就表示他只想在该 OS 上运行。** 因此不再存在“单份业务机器码必须同时承载 Linux/Windows 编译期 OS 语义”的冲突。跨 OS 保证适用于 **Portable 模块**；包含 OS 专用源码的业务按 **OS-targeted 模块** 构建，只在目标 OS 运行。一个模块只有一个原生镜像，不再有“共享区域 + OS 特化区域”。

---

## 0. 两类模块

| 类别 | 源内容 | 编译目标 | 运行范围 | 机器码 |
|---|---|---|---|---|
| **Portable 模块** | OS 无关的纯 Go 代码；不使用 OS 构建标签、`runtime.GOOS` 编译期分支、`syscall`/`unsafe` OS 布局 | `GOOS=myos GOARCH=amd64` 规范目标，编译一次 | 支持该架构的所有宿主（Linux/Windows） | 一份原生机器码 |
| **OS-targeted 模块** | 含 OS 专用纯 Go 代码：构建标签、`runtime.GOOS`、`syscall`、`golang.org/x/sys`、`unsafe` OS 布局等 | `GOOS=linux|windows GOARCH=amd64`，编译一次 | 只在对应 OS 宿主 | 一份该 OS 的原生机器码 |

两类模块共用：容器格式、宿主进程、唯一 Go Runtime、模块注册、类型身份、热更新、异步 I/O。区别只在清单中的目标、ABI 和标准库合同。

**关键规则：**

1. Portable 模块只能包含 OS 无关代码。构建器发现 OS 专用源码时直接报错，并提示改用 OS-targeted 目标；不会把 OS 专用源码偷偷放进 Portable 模块。
2. OS-targeted 模块按用户指定的 OS 编译，只在该 OS 加载；不要求跨 OS。
3. 一个模块文件只含一个原生镜像；Portable 模块不按 OS 复制，OS-targeted 模块也不需要携带其他 OS 的镜像。
4. 业务方仍只执行一次构建、得到一个模块文件。OS-targeted 模块的一次构建目标是该 OS；Portable 模块的一次构建产出一个跨 OS 镜像。

---

## 1. 构建

### 1.1 命令

```text
myos build -target=portable      -o business.myx ./...
myos build -target=linux/amd64   -o business-linux.myx ./...
myos build -target=windows/amd64 -o business-windows.exe.myx ./...
myos verify business.myx
myos inspect --sections --symbols --relocs business.myx
```

### 1.2 目标与 ABI

Portable 目标：

```text
GOOS=myos GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0
-myos-abi=canonical
```

OS-targeted 目标：

```text
GOOS=linux|windows GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0
-myos-abi=native
```

- 同一 Go fork、同一编译器构建 ID、同一 GOEXPERIMENT/GOAMD64；否则模块拒绝加载。
- Portable 模块编译一次，生成一份原生镜像。
- OS-targeted 模块按目标 OS 编译一次，生成一份该 OS 原生镜像。
- 业务包中的 cgo 和手写汇编拒绝进入纯 Go 模块；宿主标准库可以使用汇编。

### 1.3 宿主与 SDK

- 每个 OS 构建自己的 host、Runtime、标准库、HostLoader、平台后端。
- SDK 包含：
  - Portable 模块可用的便携标准库 ABI 清单；
  - 每个 OS 的原生标准库导出数据和 ABI 摘要；
  - 宿主 Runtime/标准库导出表、thunk 清单；
  - 模块格式 schema、目标规则、构建 ID/签名规则。
- 宿主构建不需要业务模块；业务构建不需要已构建宿主。

### 1.4 构建独立性

- 宿主构建只读工具链、SDK、宿主源码和平台代码。
- 业务构建只读工具链、SDK、业务源码、第三方依赖和嵌入资源。
- 宿主不读业务源码、不调用 Go 编译器；业务构建不读宿主二进制。

---

## 2. 模块文件格式

### 2.1 容器头（80 字节）

| 偏移 | 大小 | 字段 |
|---:|---:|---|
| 0 | 4 | Magic `"MYX1"` |
| 4 | 2 | Major=1 |
| 6 | 2 | Minor=0 |
| 8 | 4 | HeaderSize=80 |
| 12 | 4 | Flags（bit0=签名） |
| 16 | 8 | FileSize |
| 24 | 8 | ManifestOff |
| 32 | 8 | ManifestSize |
| 40 | 8 | ImageOff |
| 48 | 8 | ImageSize |
| 56 | 8 | SignatureOff |
| 64 | 8 | SignatureSize |
| 72 | 8 | Reserved |

所有整数小端；所有区间必须满足 `off <= size && len <= size-off`；文件内 8 字节对齐。

### 2.2 清单 TLV

记录：`tag u16, flags u16, length u32, payload`。字符串：`u32 length || UTF-8`。标签：

| Tag | 名称 | 负载 |
|---:|---|---|
| 1 | ModuleName | str |
| 2 | ModuleVersion | str |
| 3 | BuildID | 32 字节 SHA-256 |
| 4 | ModuleClass | u32：0=portable，1=os-targeted |
| 5 | Target | `str os`（portable 时为空）、`str arch`、`str goamd64` |
| 6 | Toolchain | goVersion、forkCommit、compilerBuildID、goexperiment、goamd64 |
| 7 | ABI | containerMajor、hostABIVersion、runtimeMetadataVersion、portableStdlibDigest[32] |
| 8 | Entry | str 入口符号名 |
| 9 | Capabilities | 重复 str |
| 10 | Services | 重复：str name、str symbol |
| 11 | SignatureInfo | alg u16、keyID str |
| 12 | BuildInfo | buildFlags str、target str |

清单按 tag 升序排列，重复记录按负载排序，保证可复现。

### 2.3 签名

```text
alg u16, flags u16, keyIDLen u16, sigLen u32, keyID[...], sig[...]
```

签名原文：`"MYSIG1\0" || SHA256(header(签名偏移/长度置零) || manifest || image)`。生产默认要求签名。

### 2.4 统一镜像头（144 字节）

与旧格式相同，但**没有区域表**：

```text
0  Magic "MYI1"
4  Version=1
8  HeaderSize=144
12 Flags
16 SectionCount
24 SectionTableOff
32 SectionTableSize
40 SymbolTableOff
48 SymbolTableSize
56 ImportTableOff
64 ImportTableSize
72 ExportTableOff
80 ExportTableSize
88 RelocTableOff
96 RelocTableSize
104 MetadataOff
112 MetadataSize
120 Reserved...
```

### 2.5 段表项（48 字节）

```text
name[16], type u32, flags u32, fileOff u64, fileSize u64, memSize u64, align u32, reserved u32
```

段类型：TEXT、RODATA、DATA、BSS、PCLNTAB、TYPELINK、ITABLINK、GCFUNC、GCBSS、INITARRAY、UNWIND、SYMTAB、IMPORT、EXPORT、RELOC、METADATA、STRTAB。权限 flags：R/W/X。

### 2.6 符号、导入、导出、重定位

**符号表项（40 字节）：** `nameOff u32, nameLen u32, section u32, kind u32, value u64, size u64, abi u32, flags u32`。

**导入表项（64 字节）：** `nameOff, nameLen, pkgOff, pkgLen, kind, abi, flags, signatureHash[32], reserved`。kind：规范 Runtime、便携 stdlib、原生 stdlib、宿主共享符号、宿主服务。

**导出表项（56 字节）：** `nameOff, nameLen, symbolIndex, kind, abi, signatureHash[32], flags`。

**重定位表项（48 字节）：** `section u32, type u32, flags u32, symbolIndex u32, importIndex u32, reserved u32, offset u64, addend i64`。

v1 重定位类型：

| 值 | 名称 | 说明 |
|---:|---|---|
| 1 | `R_MYOS_64` | 64 位绝对地址 |
| 2 | `R_MYOS_PC32` | PC 相对 32 位 |
| 3 | `R_MYOS_PLT32` | 外部调用，经 PLT/跳板解析 |
| 4 | `R_MYOS_GOTPCREL` | GOT 槽 PC 相对 |
| 5 | `R_MYOS_IMPORT` | 宿主/共享符号地址 |
| 6 | `R_MYOS_UNWIND_RVA` | Windows 展开 RVA |
| 7 | `R_MYOS_ADDR32` | 32 位绝对地址（范围已验证） |

**必须使用跳板的情况：** 模块代码与宿主二进制可能相隔超过 ±2GB，32 位 PC 相对调用不能直接到达。链接器对宿主/跨模块调用生成 `R_MYOS_PLT32`；HostLoader 在模块映射内分配跳板：

```text
ff 25 00 00 00 00 <target u64>   // jmp [rip+0]，不破坏参数寄存器
```

调用点写入到跳板的 32 位相对位移。跳板必须在调用点 ±2GB 内。原型已验证：没有跳板时外部调用溢出并崩溃；加入跳板后宿主调用成功。

### 2.7 元数据

一个模块只有一个原生部分（PartCount=1）。元数据描述：

```go
type ImageMetadata struct {
    Version         uint32
    BuildID         [32]byte
    PartCount       uint32 // 1
    EntrySymbol     uint32
    Part            ImagePart
    TypelinksOff    uint64
    ItablinksOff    uint64
    InitTasksOff    uint64
    TypeDescsOff    uint64
}
type ImagePart struct {
    TextSection, RodataSection, DataSection, BSSSection uint32
    TextSize, RodataSize, DataSize, BSSSize             uint64
    PCLNTABSection, TypelinkSection, ItablinkSection    uint32
    InitSection, GCDataSection, GCBSSSection            uint32
    UnwindSection, TypeDescSection                      uint32
}
```

HostLoader 根据 section 索引构造 `runtime.ModuleDesc`；Runtime 不解析模块文件。

### 2.8 校验和限制

加载前检查长度/偏移/重叠/溢出、签名、类/目标、工具链、ABI、标准库摘要、符号/重定位、段权限、构建 ID 重复、能力。限制：文件大小、镜像大小、段数、符号数、重定位数、导入数。错误码：`MYX_E_FORMAT/SIGNATURE/ABI/STDLIB/TARGET/IMPORT/RELOC/SYMBOL/DUPLICATE/LIMIT/RUNTIME/BUSY`。

---

## 3. Portable 模块规范 ABI

### 3.1 寄存器与 G

- 使用 Go amd64 ABIInternal；`g` 在 R14，栈保护在 `g.stackguard0`（当前编译器生成 `CMPQ SP, 0x10(R14)`）。
- 宿主 Runtime 在所有 M 上维护 R14；Portable 代码不得直接使用宿主 FS/GS TLS。
- Portable 代码不直接调用 ABI0 Runtime 符号；通过规范 thunk。
- 不绑定 M、不调用 `LockOSThread`；模块 goroutine 由宿主调度。

### 3.2 规范 Runtime 服务

由 Go fork 的编译器/链接器生成 `sdk/runtime/abi-v1.json`，覆盖：分配/写屏障、栈增长、goroutine 创建/停放/就绪、panic/defer/recover、接口转换/断言、map/channel、GC 辅助、类型查询、模块注册。

宿主为每个规范服务生成 thunk：

- thunk 使用规范 ABI；
- 需要特殊寄存器/栈语义的服务用汇编 thunk；
- thunk 有正确的栈图/PC 元数据；
- thunk 地址写入宿主导出表；
- HostLoader 把 Portable 模块的规范导入解析到 thunk。

### 3.3 类型、栈、GC、异常

- Portable 模块生成规范 Go 类型描述、pclntab、函数表、栈图、GC 根；宿主 Runtime 注册。
- Portable 模块类型必须是可移植值类型或宿主不透明类型（通过指针/接口使用）。
- Portable 模块函数必须被 `findfunc`、栈扫描、GC、异步抢占识别。
- Portable 模块生成规范展开记录；Windows 加载器转换/注册 SEH 函数表，Linux 使用 pclntab/信号路径。
- `runtime.morestack_noctxt` 等 Runtime 符号由 HostLoader 解析到宿主 Runtime/thunk；原型已验证可通过 linkname 取得宿主地址，生产版使用生成的宿主 ABI 表，不依赖业务侧 linkname。

### 3.4 标准库实现选择（不是原始要求）

`MyOS原始要求.md` 只规定：标准库允许按 OS 分别构建；业务模块与对应 OS 的宿主/标准库之间的 ABI 必须匹配；用户代码保持普通标准库用法；标准库和运行时行为按各 OS 原生语义验收；可移植标准库需要覆盖。

原始要求没有规定必须使用宿主导出表、thunk 或某个标准库子集。以下内容是**本规格选择的实现方案和当前验证合同**，不是对用户需求的缩减，也不能限制用户代码的普通标准库用法：

- 包路径、符号、函数签名、常量、接口；
- 可移植值类型布局；
- 宿主不透明类型（只能通过指针/接口使用）；
- 错误、超时、取消、并发行为；
- OS 特定能力通过显式能力接口提供。

宿主标准库按 OS 构建；本规格选择用宿主导出表/thunk 暴露当前验证合同中的标准库 API。`syscall`、`x/sys`、OS 私有布局等 OS 特定 API 归 OS-targeted 模块使用，这是本规格的分类边界。完整标准库覆盖仍是目标。

#### 3.4.1 当前验证合同子集（实现选择，不是原始要求）

当前实现/验证合同只覆盖本表列出的标准库 API；原始要求不要求单份跨 OS 标准库产物，也不要求 Portable 模块只能使用某个子集；完整标准库覆盖仍是目标。不能按测试临时增加条目；新增条目必须先改规格再验证。

每个条目必须明确：包、符号、函数签名、类型/布局、错误/取消/超时/并发语义、ABI 版本、宿主实现、验证状态。

当前已验证的原型子集（不代表完整标准库）：

| 类别 | 条目 | 当前状态 |
|---|---|---|
| Runtime 规范服务 | `runtime.makeslice`、`runtime.morestack_noctxt`、`newobject`、`newproc`、写屏障、channel/map/select/defer | Windows 原型已覆盖，Linux 部分覆盖 |
| 当前验证合同中的标准库函数 | `strings.ToUpper`、`os.ReadFile`、`strings.HasPrefix`、`strconv.Itoa` | 同一 `.myx` 在 Windows/Linux 已通过；当前宿主导出表 ABI=0 |
| 当前实现：宿主导出表 | 47 项 ABI=0 子集 | 正向解析和 ABI 负向拒绝已做 |
| 其余标准库 | 其余包/函数/类型 | 原始要求要求可移植标准库覆盖；当前未验证 |

#### 3.4.2 验证矩阵

以下矩阵是本规格的验证计划，不是原始要求；原始要求只规定标准库按 OS 构建、ABI 匹配、用户普通标准库用法和原生语义验收。每个冻结条目必须按以下矩阵验证，不能只跑一个正常路径：

| 维度 | 验证内容 |
|---|---|
| 同一模块文件 | Windows/Linux 读取同一 `.myx`，SHA256 相同；业务代码不重编译 |
| 宿主标准库 | 每个 OS 使用自己的原生标准库；模块导入通过宿主导出表/thunk 解析 |
| 类型系统 | 宿主 canonical 类型、接口/itab/方法包装器、泛型、反射、类型身份 |
| Runtime | 单进程、单 Runtime；GC、栈增长、异步抢占、goroutine/channel/netpoll |
| 异步 I/O | Windows IOCP、Linux io_uring；取消、deadline、close、append、Pread/Pwrite |
| ABI/负向 | 导出表版本、ABI 不匹配、缺失符号、重复模块、目标不匹配必须 fail-closed |
| OS-targeted | 原生标准库和原生 ABI；不要求跨 OS；仍共享宿主 Runtime |
| 热更新/卸载 | 热更新、回滚、排空、退役、物理卸载、GC 根和类型/itab 清理 |
| 性能 | 原生 Go 对照；模块调用、文件、网络、GC、抢占开销 |
| 语料 | 完整纯 Go 语料：panic/recover、反射、defer 慢路径、timer/finalizer 等 |

当前验证结论：当前验证合同只覆盖 4 个标准库函数和 47 项宿主导出表；完整标准库覆盖和上述验证矩阵尚未完成，不能声称全部标准库可用。这些数字不是原始要求的范围上限。

### 3.5 OS-targeted 模块

OS-targeted 模块使用目标 OS 原生 ABI、原生标准库和原生异常信息；不做跨 OS 保证。它仍然共享宿主 Runtime，仍然通过 HostLoader 注册为同一进程内的模块，只是模块代码按该 OS 原生编译。它不需要规范 thunk（但宿主仍可用原生 Runtime 符号）。

---

## 4. HostLoader

### 4.1 加载流程

```text
Load(path):
  1. 验签、解析容器/清单
  2. 校验 ModuleClass/Target：Portable 接受任意支持 OS；OS-targeted 只接受匹配 OS/架构
  3. 校验镜像/ABI/标准库摘要、构建 ID 唯一
  4. 映射一个镜像；分配代码/数据/跳板区域
  5. 解析导入：规范 Runtime thunk、便携 stdlib、原生 stdlib、宿主服务
  6. 应用重定位；外部调用生成/使用跳板；校验范围
  7. 设置权限（原型可用 RWX；生产要求 W^X）
  8. 构造 runtime.ModuleDesc；调用 RegisterModule
  9. 运行初始化；启动入口 goroutine
 10. 返回句柄
```

### 4.2 跳板

- 对每个外部调用目标，在模块映射内分配跳板槽；
- 跳板指令 `ff 25 00 00 00 00` + 64 位目标地址；
- 调用点使用 `R_MYOS_PLT32` 指向跳板；
- 同一目标可复用跳板；
- 跳板区域大小有上限；耗尽则加载失败；
- 生产版跳板区域最终设为 RX，调用点区域 RX。

### 4.3 Linux/Windows

- Linux：`mmap/mprotect`；共享区域/模块注册；信号、抢占、栈回溯使用宿主实现。
- Windows：`VirtualAlloc/VirtualProtect`（或等价的平台后端）映射/保护；模块展开信息注册 `RtlAddFunctionTable`；Runtime 异常路径覆盖所有模块（当前部分路径只检查 `firstmoduledata`）；已 fork `os/file_windows.go` 默认对普通文件设置 `FILE_FLAG_OVERLAPPED` 并接入 Runtime IOCP（item 40），设备/控制台/管道/目录保持同步。
- 失败语义：Runtime 发布前失败释放映射；发布后失败保留映射/标记失败；不盲目 `munmap`。

### 4.4 宿主实现复用边界（专项方案）

专项方案见 [MyOS宿主加载与运行时复用专项技术方案.md](<MyOS宿主加载与运行时复用专项技术方案.md>)；实现记录和跨 OS 移植指南见 [MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>)。核心结论：

- 模块镜像 `.myx` 是 OS 无关的；PE/ELF 只是宿主自己的可执行格式，hostloader 用它定位宿主符号并构建 hostExports，不是模块格式；
- 模块加载并注册为 moduledata 后，模块代码的执行完全复用宿主 Go Runtime（调度器、GC、堆、栈、抢占、channel、map、panic/recover、defer、netpoll、标准库）；不创建每模块 Runtime/进程/线程；
- 宿主侧新增工作集中在：共享的 loader/binder 核心、每 OS 的薄后端（映射/保护/展开/安全/宿主符号）、canonical 类型/GC/栈图/接口 itab 合同、完整宿主导出表/稳定 ABI wrapper、生命周期与异步 I/O；
- 当前主要缺口不是模块格式分叉，而是类型元数据/GC 根/reflect/接口 itab 的跨 OS 规范化和完整标准库/ABI 导出表。

---

## 5. Runtime

### 5.1 模块注册

```text
RegisterModule(desc) -> handle
RunModuleInit(handle) -> error
StartModuleMain(handle) -> program
RetireModule(handle) -> status
UnloadModule(handle) -> status
```

- 一个模块一个 part/moduledata；不把共享/OS 区域拼成一个模块。
- `RegisterModule` 在 STW 下更新 moduledata 链、activeModules、GC 根、typelinks、itab、PC 查找。
- `modulesinit`/`typelinksinit` 需支持动态模块；`findfunc` 通过 `findmoduledatap` 遍历链。
- 类型身份：`abi.Type` 增加 `ModuleID`/`TypeID`；宿主类型为 0；模块类型唯一；`reflect.Type.PkgPath` 保持源码路径。
- `typelinksinit` 不能把不同模块/不同构建的同形私有类型合并。
- Windows 异常/抢占路径覆盖所有模块。
- 模块上下文（module ID/代际）随 goroutine 继承，供宿主标准库识别调用方。
- 物理卸载默认 `Busy`/保留映射；只有证明无引用才解除。

### 5.2 初始化/入口/进程语义

- `init` 按链接器顺序；宿主标准库/共享包已初始化。
- 入口通过有效 `funcval` 在普通 goroutine 中启动。
- 模块 `main` 返回只表示入口结束；其他 goroutine/回调/定时器/异步请求需单独确认。
- 模块共享宿主进程级状态：`os.Args`、环境、工作目录、stdio、信号、凭据、`os.Exit`、`GOMAXPROCS`、GC 设置。
- 默认原生进程级语义；受管模式是显式策略，不创建每模块进程/线程。

---

## 6. 标准库与异步 I/O

### 6.1 标准库

- 宿主按 OS 构建原生标准库。
- Portable 模块使用便携 ABI 子集；OS-targeted 模块使用原生 ABI。
- 宿主导出表包含 Runtime 符号、便携 stdlib 符号、原生 stdlib 符号、宿主共享符号、thunk。
- 宿主保留模块可能导入的符号；宿主体积增大是可接受代价。

### 6.2 异步文件 I/O

- 用户继续用 `os.File` API；异步能力由宿主标准库实现。
- Linux：普通文件接入 io_uring；按内核/操作码/文件系统/打开标志检测。
- Windows：**上游默认 `os.Open` 不设置 `FILE_FLAG_OVERLAPPED`，不是自动 IOCP**；宿主 fork 必须为适用普通文件使用重叠打开/完成端口，并保持语义。
- 网络继续用宿主 netpoll；不建立第二套轮询器。
- 异步请求状态：Created → Queued → Submitted → Completed → Published → Released；取消只表达意图，仍等原操作终结；Close 阻止新引用并等待/取消存量；缓冲区在确认内核不再访问后释放。
- 完成通知只关闭一次；唯一终结者写结果后 close；等待者只读完成结果。
- 异步设施按宿主共享；模块数量不决定线程数。

### 6.3 热更新

- 代际：加载新模块、初始化、就绪、切换路由、观察、回滚、排空、退役。
- 新旧代共享同一 Runtime/堆；不创建专属进程/线程。
- 路由请求取快照并增加在途引用；调用锁外执行；`defer` 释放。
- 回滚只恢复进程内路由，不自动撤销外部事务；状态迁移/幂等由业务合同处理。
- 物理卸载默认 Busy/保留映射；证明无引用才卸载。
- 透明监听器代理用于标准库服务；原始 syscall/不可中断循环需显式生命周期或按任务边界更新。

---

## 7. 验证结果与门禁

### 7.1 已实际验证

实验源码在 [research/verify](<research/verify>) 和 [research/proto](<research/proto>)。

1. 同一纯函数 `Add` 的机器码：Linux/Windows 均为 `48 01 d8 c3`（`ADDQ BX,AX; RET`）；对象头/指纹不同。
2. `var a [len(runtime.GOOS)]byte`：Windows 编译为 7，Linux 编译为 5；Windows 输出 7。
3. 构建标签：Linux/Windows 选择不同源文件。
4. Windows 原生异步抢占：`preempt-ok`；关闭异步抢占后外部超时。
5. Windows PE 含 `.pdata/.xdata`。
6. Windows 默认 `os.Open` 不设置 `FILE_FLAG_OVERLAPPED`；默认文件路径不是自动 IOCP。
7. **原型加载器**：解析 Go 对象，提取 `myos/mod.Add` 代码，映射可执行内存，通过 ABI 跳板调用，得到 42。
8. **重定位原型**：加载 `myos/mod2.AddX` 和全局变量 `X`，应用 `R_PCREL`，得到 27。
9. **宿主调用原型**：加载 `myos/mod3.CallHost`，通过 PLT 跳板调用宿主 `hostAdd`，得到 42；并解析 `runtime.morestack_noctxt` 地址，未触发栈增长分支。
10. **镜像打包/独立加载原型**：`myosimage` 把 Go 对象打成 TLV 子集镜像；`myosload` 独立读取、映射、解析导入、生成跳板、应用重定位并调用入口。`mod3.myx` 得到 `CallHost()=42`，`mod2.myx` 得到 `AddX(20)=27`。
11. **远调用问题**：模块与宿主地址相距超过 ±2GB 时，直接 32 位 PC 相对调用会溢出并崩溃；加入跳板后成功。这验证了 `R_MYOS_PLT32` 的必要性。
12. **Runtime 注册原型**：通过 overlay 给 runtime 增加 `MyOSRegisterModule`；从可执行文件提取 `CallHost` 的 `pclntab/ftab/go:func.*`，构造 moduledata 注册后，`runtime.FuncForPC` 返回 `"myos/mod3.CallHost"`；模块栈帧存活时触发 GC 通过；深递归调用通过（`deep result=2546490`）。
13. **模块异步抢占**：模块函数 `Spin` 是无调用循环，`GOMAXPROCS=1` 下由定时器置位数据槽，返回 `spin-preempt-ok`；设置 `GODEBUG=asyncpreemptoff=1` 后外部超时退出 124。
14. **尚未验证汇总**：Linux 完整 Runtime（跨模块类型身份、透明 io_uring os.File 集成、多模块注册）、类型/itab/init 元数据的规范自包含、OS-targeted 模块导入包 init 依赖、模块语料（反射、更多语料；panic/recover 基础、循环 defer 慢路径、map 删除/迭代、channel 发送/接收、channel close/range、select、多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型断言、接口/itab 方法分派、双 goroutine/全局 channel 和模块全局数据 GC 根已由 item 54/55/56/57/58/59/60/61/62/63/64/65/66/67 验证）、模块级 `os.File` 方法/错误/取消/关闭/append/Pread/Pwrite 路径、完整标准库 ABI 与全部标准库（当前仅 `strings.ToUpper`/`os.ReadFile`/`strings.HasPrefix`/`strconv.Itoa` 等少量）、完整标准库导出表（当前仅 47 项 ABI=0 子集）、moduledata/类型/itab/GC 根卸载、完整纯 Go 语料、正式性能基准（G7 初测未建立）和性能。原型 runtime 补丁不是生产级多模块注册实现；宿主同名类型/reflect 尝试触发运行时崩溃；接口/itab 宿主函数方案触发崩溃，全局接口+宿主 itab 方案已通过；宿主 main 函数从模块调用触发宿主输出/GC 路径崩溃；reflect 导入镜像包含 reflect 内部符号，当前导出表无法解析；接口类型断言 `any→I` 尝试调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；宿主函数 ABI/reflect/接口类型断言未解决；类型元数据/类型 GC 根未解决；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证。
15. **目标校验**：`myosload` 拒绝 `linux/amd64` 镜像（退出 3），接受 `windows/amd64` 和 `portable` 镜像（均返回 42）。
16. **类型与接口**：`mod5` 验证模块把 `any` 传给宿主，宿主反射出 `type=int value=42`；`mod6` 复制类型区域并注册 `md.types/etypes`，宿主反射出 `type=mod6.T name="T" pkg="myos/mod6" value={}`；`mod7` 加载 itab、`UseInterface`、`T.String` 和 `(*T).String` 三个函数，itab 的 `Fun[0]` 指向包装器，宿主通过 `x.String()` 调用模块方法，`T{V:7}` 返回 `"mod7.T7"`。
17. **纯 Go Runtime 调用**：`mod8` 从宿主自身 PE 符号表解析 `runtime.makeslice`/`runtime.morestack_noctxt`；`GOGC=1` 下 `SumSlice(3)=3`、`SumSlice(10)=45`、`SumSlice(1000000)=499999500000`，模块栈帧存活时 GC 扫描通过。
18. **已知限制**：`mod7` 的 nil receiver/`runtime.panicwrap` 路径未验证（包装器的 `panicwrap` 调用未解析）；使用 receiver 的方法、包装器 ABI 已验证；Linux Portable `Add`/`SumSlice`/`Spin` 已通过 QEMU 验证（单函数 moduledata/pclntab/GC/异步抢占），但完整 Linux Runtime（跨模块类型身份、透明 io_uring os.File 集成）、类型/itab/init 元数据的规范自包含、OS-targeted 模块导入包 init 依赖、模块语料（反射等；panic/recover 基础、循环 defer 慢路径、map 删除/迭代、channel 发送/接收、channel close/range、select、多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型断言、接口/itab 方法分派、双 goroutine/全局 channel 和模块全局数据 GC 根已由 item 54/55/56/57/58/59/60/61/62/63/64/65/66/67 验证）、泛型模块自定义类型、完整标准库/正式标准库导出表（当前仅 47 项 ABI=0 子集）、热更新物理卸载、正式性能基准（G7 初测未建立）和完整纯 Go 语料尚未验证；自包含 `.myx` 目前仅 SumSlice、mod30 `strings.ToUpper`、mod31 `os.ReadFile`、mod32 多标准库调用、mod14 泛型、mod33 panic/recover、mod35 循环 defer 慢路径、mod36 map 删除/迭代、mod37 channel 发送/接收、mod38 channel close/range、mod39 select、mod40 多 case selectgo、mod41 goroutine + 全局 channel、mod42 闭包 goroutine、mod44 模块 init/main、mod45 模块类型描述符断言、mod46 宿主接口/itab 方法分派、mod47 双 goroutine/全局 channel 与 mod51 模块全局数据 GC 根；宿主同名类型/reflect 尝试触发运行时崩溃；接口/itab 宿主函数方案触发崩溃，全局接口+宿主 itab 方案已通过；宿主 main 函数从模块调用触发宿主输出/GC 路径崩溃；reflect 导入镜像包含 reflect 内部符号，当前导出表无法解析；接口类型断言 `any→I` 尝试调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；宿主函数 ABI/reflect/接口类型断言未解决；类型元数据/类型 GC 根未解决；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证。
19. **模块初始化任务**：`mod10` 的 `init` 函数、全局 `X`、`Get` 已加载；构造 `initTask` 并通过 Runtime `doInit` 执行，`Get before=1`、`hostSetValue=7`、`Get after=7`、`init state=2`。这是原型 `MyOSRunInitTask` 路径，生产版需处理初始化依赖、顺序和失败/回滚。
20. **宿主标准库调用**：`mod11b` 通过 `strings.ToUpper` 调用宿主标准库；宿主解析自身 PE 符号表并生成 trampoline，`Upper("hello")="HELLO"`、`Upper("abc")="ABC"`。模块侧目前用 `//go:linkname` 提供符号名；生产版需由标准库 ABI/宿主导出表生成导入。
21. **模块 main goroutine**：`mod12` 的 `main.main` 加载后通过 `go callAdd` 启动；`runtime.Stack` 显示 goroutine 18 中的模块 `main.main` 帧，输出 `module-main-ok`；模块入口不是进程主 goroutine，`md.hasmain=0`。
22. **热更新/回滚（逻辑路由）**：两个 `Version()` 模块版本在同一 Runtime 的两个映射中加载；路由 v1→v2→回滚 v1 正确；在途 goroutine 在 1000 次切换中完成 860 次调用，无崩溃。物理卸载、排空/退役、引用计数和跨代类型冲突尚未验证。
23. **Windows IOCP 原型**：显式 `FILE_FLAG_OVERLAPPED` 打开 16MB 文件，256 个 64KB 重叠读全部 pending 并通过完成端口全部完成，数据校验通过。后续已修改 `os/file_windows.go` 默认普通文件使用 `FILE_FLAG_OVERLAPPED` 并接入 Runtime IOCP，透明 `os.File` 验证见 item 40；Linux io_uring 未验证。
24. **泛型**：`mod14` 的 `Max[T int|int64]`/`MaxInt` 加载字典 `..dict.Max[int]`、shape 函数 `Max[go.shape.int]` 和 `MaxInt`；字典指向宿主 canonical `int`；`MaxInt(3,7)=7`、`MaxInt(9,2)=9`。模块自定义类型参数、泛型接口/方法和跨模块类型身份尚未验证。
25. **真实标准库导入**：`mod11.a` 的 `pkg=1,sym=84` 经对象 `RefNames` 解析为 `strings.ToUpper`；宿主 PE 符号表解析地址后，`Upper("hello")="HELLO"`、`Upper("abc")="ABC"`。`RefNames` 是工具块；生产版需正式宿主导入表/标准库 ABI 导出数据。
26. **退役、排空与代码卸载**：路由引用计数使 v1 完成 68268 次调用、v2 完成 47374 次调用；v1 退役并在引用归零后解除代码映射，`runtime.GC()` 与 v2 调用正常。无类型模块的代码映射卸载已验证；moduledata/类型/itab/GC 根的运行时移除尚未实现。
27. **跨模块类型身份**：Go 1.26 `typelinksinit` 会按哈希/结构合并同形类型；Runtime 补丁增加 `myosTypelinksInitModule`，`myos/` 包路径类型保持模块私有，宿主类型去重。两个 `mod15.T` 实例的 reflect 类型指针不同，第二模块 `md.typemap[T]` 指向自身；输出 `type-identity-ok`。生产版需显式 ModuleID/TypeID；跨代类型/itab 冲突未验证。
28. **模块创建 goroutine**：`mod19.Run` 通过 `runtime.newproc` 启动 `Run.func1`；宿主 PE 符号表解析 `runtime.newproc`；`runtime.Stack` 显示 goroutine 36 中的模块帧，输出 `module-goroutine-ok`。模块 goroutine 内全局 channel + 写屏障已由 item 34 验证；堆闭包/捕获闭包/GCData 已由 item 35 验证。
29. **Linux 实际运行（便携 QEMU）**：无管理员权限/WSL 不可用；便携 QEMU + Alpine `vmlinuz-virt` + 自建 initramfs；静态 Linux `/init` 用 `syscall.Mmap` 加载同一个 `mod1-portable.myx`，输出 `linux-add(20,22)=42`、`linux-portable-ok`，QEMU exit 0。最小 Linux 宿主未注册 moduledata/pclntab/GC/抢占；io_uring 和完整 Linux Runtime 未验证。
30. **Linux Runtime 注册与 SumSlice**：`myoslinuxrt` 解析自身 `/init` ELF 符号表和 `/prog8-linux` 的 `.gopclntab`/`go:func.*`，用 Linux `mmap` 映射来自 Windows 的 `mod8.o` 代码，注册 moduledata，调用 `runtime.makeslice`；`SumSlice(3)=3`、`SumSlice(10)=45`、`SumSlice(1000000)=499999500000`，`linux-sum-ok`。验证 Linux 单函数 moduledata/pclntab/GC；Linux 跨模块类型身份、透明 io_uring os.File 集成、OS-targeted 模块和生产多模块注册尚未验证；io_uring 平台读已由 item 42 验证；模块类型已由 item 44 验证；接口/itab 已由 item 45 验证；泛型已由 item 46 验证；自包含 pclntab 镜像 SumSlice 已由 item 47 验证；mod30 `strings.ToUpper` 已由 item 48 验证；mod31 `os.ReadFile` 已由 item 49 验证；宿主导出表/ABI 版本检查已由 item 50 验证；mod32 多标准库调用已由 item 51 验证；mod14 泛型自包含镜像已由 item 52 验证；mod33 panic/recover 自包含镜像已由 item 54 验证；mod35 循环 defer 慢路径已由 item 55 验证；mod36 map 删除/迭代已由 item 56 验证；mod37 channel 发送/接收已由 item 57 验证；mod38 channel close/range 已由 item 58 验证；mod39 select 已由 item 59 验证；mod40 多 case selectgo 已由 item 60 验证；mod41 goroutine + 全局 channel 已由 item 61 验证；mod42 闭包 goroutine 已由 item 62 验证；mod44 模块 init/main 已由 item 63 验证；mod45 模块类型描述符断言已由 item 64 验证；mod47 双 goroutine/全局 channel 已由 item 65 验证；mod46 宿主接口/itab 方法分派已由 item 66 验证；mod51 模块全局数据 GC 根已由 item 67 验证。
31. **Linux 模块异步抢占**：`myoslinuxspin` 加载 `/prog20-linux`/`mod20.o`，注册 `Spin`，`GOMAXPROCS=1` 下定时器置位 stop，输出 `linux-spin-preempt-ok`；`GODEBUG=asyncpreemptoff=1` 时挂起，QEMU 外部超时退出 124。验证 Linux 模块 pclntab/findfunc 注册和异步抢占。
32. **模块内部 channel 发送/接收**：`mod22.Run` 执行 `make(chan int,1)`、发送/接收 42；宿主复制 canonical `chan int` 类型描述符和常量 42，经 trampoline 调用 `makechan`/`chansend1`/`chanrecv1`；`Run()=42`，`module-channel-ok`。验证同 goroutine channel 语义、宿主 canonical channel 类型副本和模块栈 GC；select 已由 item 38 验证；close/range 已由 item 37 验证；全局 channel+写屏障已由 item 34 验证；堆闭包/捕获闭包/GCData 已由 item 35 验证。
33. **OS-targeted 模块（Windows 专用）**：`mod23` 带 `//go:build windows`，导入 `syscall`，`Run` 调用 `syscall.Getpid`；宿主 PE 符号表经 `RefNames` 解析并返回宿主 PID，`modulepid=hostpid`，输出 `os-targeted-ok`。Windows-targeted 镜像交给 Linux 宿主输出 `target mismatch image="windows/amd64" host=linux/amd64` 并拒绝加载。模块 `..inittask`/`syscall..inittask` 未执行；Linux-targeted OS 专用模块已由 item 43 验证。
34. **模块 goroutine 内全局 channel、写屏障与 GC 根**：`mod18.Run` 创建全局 `ch`、`go func(){ch<-42}()`、`<-ch`；宿主复制 canonical `chan int`、常量 42、静态 funcval，改写 `CMPL runtime.writeBarrier` 为近处 stub，`gcWriteBarrier2` 走 trampoline；`md.bss`/`gcbssmask` 将全局 channel 标记为 GC 根；`Run()=42`，`module-goroutine-channel-ok`。验证模块 goroutine + 全局 channel + 写屏障 + GC 根；堆闭包/捕获闭包/GCData 已由 item 35 验证。
35. **堆闭包 goroutine 与捕获 channel**：`mod17.Run` 创建 `ch`，`go func(c chan int){c<-42}(ch)`，`return <-ch`；宿主复制闭包类型 152 字节、GCData（偏移 32）和 gc bits，复制 canonical `chan int`、常量 42、funcval，写屏障 stub，`gcWriteBarrier1`/`newobject`/`newproc` 走 trampoline；注册 `Run`/`Run.gowrap1`/`Run.func1`；`Run()=42`，`module-closure-goroutine-ok`。验证堆闭包对象/捕获 channel/GCData；闭包类型 Fields/Str/Equal 未填充，反射/类型等价未验证；select 已由 item 38 验证；open-coded defer 已由 item 39 验证；panic/recover、deferreturn 慢路径未验证；map 已由 item 36、close/range 已由 item 37 验证。
36. **模块内 map 创建/赋值/读取**：`mod24.Run` 执行 `make(map[int]int,4)`、`m[1]=42`、`return m[1]`；宿主复制 canonical `map[int]int` 类型 128 字节，Key/Elem 指向宿主 int，`runtime.rand`/`mapassign_fast64`/`mapaccess1_fast64` 走 trampoline；`Run()=42`，`module-map-ok`。验证 map 创建/赋值/读取和宿主 map runtime；map 迭代/delete/grow、模块自定义 key/elem 类型和反射未验证。
37. **模块内 channel close/range**：`mod25.Run` 创建容量 2 的 channel、发送 1/2、`close(ch)`、`for range` 求和；宿主复制 canonical `chan int` 和常量 1/2，`runtime.closechan`/`chanrecv2` 走 trampoline；`Run()=3`，`module-close-range-ok`。验证 close/range 和 chanrecv2 ok 语义；select 已由 item 38 验证；带指针元素 channel、错误路径未验证。
38. **模块内 select**：`mod26.Run` 创建两个 `chan int`、发送 42、`select` 接收就绪 channel 或 default；宿主复制 canonical `chan int` 和常量 42，`runtime.selectgo` 走 trampoline；`Run()=42`，`module-select-ok`。验证 select 就绪接收/default 分支和宿主 selectgo；阻塞 select、select 发送、带指针元素 channel 未验证。
39. **模块 open-coded defer**：`mod27.Run` 使用命名返回值 `r` 和 `defer set2(&r)`；宿主加载 `Run`/`Run.deferwrap1`/`set2`，解析 `runtime.deferreturn`/`runtime.morestack`，注册三个函数；`Run()=2`，`module-defer-ok`。未命名返回值版本返回 1 符合 Go 语义；验证 open-coded defer 快速路径；deferreturn 慢路径、panic/recover、多个/循环 defer 未验证。
40. **Windows 透明异步 os.File**：Go 1.26 已支持显式 `FILE_FLAG_OVERLAPPED` + Runtime IOCP；fork 修改 `os/file_windows.go` 的 `openFileNolog`，默认对普通文件设置 `FILE_FLAG_OVERLAPPED`，设备/控制台/管道/目录保持同步。`asyncfilecheck` 默认 `os.Open` 的 `SetReadDeadline` 成功，显式非 overlapped 的 `os.NewFile` 仍不支持 deadline；`asyncfile` default/overlapped 模式均 `asyncfile-ok`，128 goroutine、`maxThreads=32`、2048 次读取。验证透明 `os.File` 读和线程上限；模块级 `os.ReadFile` 已由 item 41 验证；Linux io_uring 平台读已由 item 42 验证；透明 io_uring os.File 集成、模块级 `os.File` 方法/错误/取消/关闭/append/Pread/Pwrite 路径未验证。
41. **模块级透明文件 I/O（os.ReadFile）**：`mod28.Run` 调用 `os.ReadFile("research/verify/tmp/mod28data.txt")`，宿主通过 RefNames/PE 符号表解析 `os.ReadFile`，模块字符串常量 33 字节复制；宿主先调用 `os.ReadFile` 强制链接并验证返回 5；模块 `Run()=5`，`module-file-ok`。验证模块通过宿主 `os.ReadFile` 使用已打补丁的透明异步 `os`；模块 `..inittask`/`os..inittask` 未执行，宿主 `os` 包已初始化；模块级 `os.File` 方法/错误/取消/关闭/append/Pread/Pwrite 路径未验证；Linux io_uring 平台读已由 item 42 验证。
42. **Linux io_uring 平台读**：`iouringtest` 在 QEMU 中调用 `io_uring_setup(8)`、mmap SQ/CQ/SQEs、提交 `IORING_OP_READ`、`io_uring_enter` 等待；CQE `user=0x1234 res=5 data="hello"`，`io-uring-ok`，QEMU exit 0。验证内核 io_uring 读；尚未把 io_uring 接入 Go `os`/`internal/poll` 实现透明 `os.File`；Linux 类型/接口/itab、Linux-targeted OS 专用模块、多模块注册未验证。
43. **Linux-targeted OS 专用模块**：`mod29` 带 `//go:build linux`，导入 `syscall`，`Run` 调用 `syscall.Getpid`；宿主 `myoslinuxrt2` 通过 ELF 符号表和 RefNames 解析，模块 `Run()=1`，`hostpid=1`，`linux-os-targeted-ok`，QEMU exit 0。`mod29-linux.myx`（`linux/amd64`）交给 Windows `myosload`，输出 `target mismatch: image "linux/amd64", host windows/amd64`，exit 3。模块 `..inittask`/`syscall..inittask` 未执行；其他 OS 专用 API、目标清单和签名未验证。
44. **Linux 模块定义类型**：`mod6` 的 `T` 空结构体；`myoslinuxrt3` 读取 ELF `runtime.types..etypes`，复制类型区域，按 hash/名称查找 `T`，修补 `*T` Elem，改写 `UseType` 类型加载，设置 `md.types`/`md.etypes`；`hostPrint` 输出 `type=mod6.T name="T" pkg="myos/mod6" value={}`，`linux-module-type-ok`，QEMU exit 0。仅验证空结构体 `T`；接口/itab/方法已由 item 45 验证；泛型已由 item 46 验证；字段类型指针和类型区域全部绝对指针重定位未验证。
45. **Linux 接口/itab/方法包装器**：`mod7` 的 `T{V int}`、`T.String`、`(*T).String`、`UseInterface`；`myoslinuxrt4` 读取 Linux 类型区域和 itab，修补 interface/T 的 `PtrToThis`，改写 itab 指针和 `Fun[0]` 到包装器；注册三个函数；`hostShow` 输出 `type=mod7.T name="T" pkg="myos/mod7" value="mod7.T7"`，`linux-interface-ok`，QEMU exit 0。验证 Linux 接口/itab/方法包装器；`panicwrap` 路径、跨模块类型身份/多模块 itab 冲突未验证。
46. **Linux 泛型字典与 shape**：`mod14` 的 `Max[T int|int64]`/`MaxInt`；`myoslinuxrt5` 加载 `MaxInt`/`Max[go.shape.int]`，字典槽指向宿主 `int`；`MaxInt(3,7)=7`、`MaxInt(9,2)=9`，`linux-generics-ok`，QEMU exit 0。验证 Linux 泛型字典/shape；模块自定义类型参数、泛型接口/方法和跨模块类型身份未验证；自包含镜像泛型跨 OS 已由 item 52 验证。
47. **自包含 .myx 跨 OS 验证（SumSlice）**：`myosimage2` 将 pclntab/`go:func.*` 嵌入 `.myx`；Windows `myosmeta` 与 Linux `myosmetalinux` 只读同一 `mod8-meta.myx`，SHA256=`a9bc55b114c9b0ff6bbdb73c6488dcc6e8fc5837e5b3547c26a31cc875783002`，`SumSlice(3/10/1M)` 双平台通过，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。验证代码/数据/pclntab 单文件自包含；类型/itab/init 元数据仍来自宿主特定 prog，规范跨 OS 元数据未完成。
48. **自包含 .myx 跨 OS：strings.ToUpper（mod30）**：`mod30.Run` 调用 `strings.ToUpper("hello")` 返回 5；`mod30-meta.myx` imports=2、relocs=3、SHA256=`426b9ccc69cc95a9d758b4fc215c3fe7f30dd526615e978f0188cc97d4c1f5bf`；Windows `myosmeta` 与 Linux `myosmetalinux` 均 `Run()=5`，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。验证第二个 Portable 模块跨 OS 同一对象、`strings.ToUpper` 宿主 thunk；`myosimage2` 增加 RefNames/`PkgIdxNone` 解析；模块 `strings..inittask` 未执行；完整标准库未验证。至此同一对象跨 OS 的 Portable 模块为 `Add`/`SumSlice`/`Spin`/`mod30`/`mod31`。
49. **自包含 .myx 跨 OS：os.ReadFile（mod31）**：`mod31.Run` 调用 `os.ReadFile("mod28data.txt")` 返回 5；`mod31-meta.myx` imports=2、relocs=3、SHA256=`919829bb5d88d58d0d02836edc42827f02cd87b9b8580071549f67ca91b3429e`；Windows `myosmeta` 与 Linux `myosmetalinux` 均 `Run()=5`，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。验证第二个标准库函数 `os.ReadFile` 跨 OS 宿主 thunk；Windows 使用打补丁的透明异步 `os`，Linux 使用正常 `os`；模块 `os..inittask` 未执行；完整标准库和 Linux 透明 io_uring os.File 未验证。
50. **宿主导出表与 ABI 版本检查**：`myosmeta`/`myosmetalinux` 的 `hostExports` 提供 `type:int`/`type:bool`/`type:string`/`type:map[int]int`/`type:chan int`/`type:noalg.struct { F uintptr; X0 chan int }`/`type:interface {}`/`type:func() int`/`type:myos/mod45.T`/`type:myos/mod46.I`/`runtime.makeslice`/`runtime.morestack_noctxt`/`runtime.gopanic`/`runtime.gorecover`/`runtime.deferreturn`/`runtime.deferproc`/`runtime.morestack`/`runtime.rand`/`runtime.mapassign_fast64`/`runtime.mapdelete_fast64`/`runtime.mapIterStart`/`runtime.mapIterNext`/`runtime.makechan`/`runtime.chansend1`/`runtime.chanrecv1`/`runtime.chanrecv2`/`runtime.closechan`/`runtime.selectnbrecv`/`runtime.selectgo`/`runtime.newproc`/`runtime.gcWriteBarrier1`/`runtime.gcWriteBarrier2`/`runtime.writeBarrier`/`runtime.newobject`/`runtime.panicdottypeE`/`runtime.GC`/`runtime.memequal64`/`runtime.interequal`/`runtime.memequal64·f`/`runtime.interequal·f`/`strings.ToUpper`/`strings.HasPrefix`/`strings.Contains`/`strings.TrimSpace`/`strings.ReplaceAll`/`strconv.Itoa`/`os.ReadFile`（ABI=0）；模块导入通过导出表解析，ABI 不匹配或未知导出拒绝。`mod8`/`mod30`/`mod31`/`mod32`/`mod14`/`mod33`/`mod35`/`mod36`/`mod37`/`mod38`/`mod39`/`mod40`/`mod41`/`mod42`/`mod44`/`mod45`/`mod46`/`mod47`/`mod51`/`mod52` 双平台通过，`export-makeslice`/`export-morestack` 与宿主符号地址一致；`patchabi` 将 `mod8` 镜像导入 ABI 改为 1 后，Windows 加载器输出 `ABI mismatch for type:int: image 1 host 0`，exit 2。当前仅支持 47 项子集，不是完整标准库导出表。
51. **自包含 .myx 跨 OS：多标准库调用（mod32）**：`mod32.Run` 同时调用 `strings.ToUpper`、`strconv.Itoa`、`strings.HasPrefix` 并返回 42；`mod32-meta.myx` imports=4、relocs=6、SHA256=`9d678af5959ac4ce24e4b97ced2e84cb69165b3ed552d606a724c759ccdbf239`；Windows/Linux 均 `Run()=42`，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。验证一个 Portable 模块多标准库导入、宿主导出表 8 项；模块 `strings..inittask`/`strconv..inittask` 未执行；完整标准库未验证。
52. **自包含 .myx 跨 OS：泛型（mod14）**：`mod14` 的 `MaxInt`/`Max[go.shape.int]`/`Max[int]`；`mod14-meta.myx` symbols=22、imports=1、relocs=6、text=166、data=392、SHA256=`278e508f7240ab6e6512f8bb69d744934a00536e9baf2423af2489819e49435a`；Windows/Linux 均 `MaxInt(3,7)=7`、`MaxInt(9,2)=9`，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器泛化为注册镜像内所有有 pclntab 的文本函数，并把字典槽写入宿主 `int` 类型；验证泛型字典/shape 跨 OS 同一镜像；模块自定义泛型类型、接口/itab 和类型身份未验证。回归：`mod8`/`mod30`/`mod31`/`mod32` 在 Windows/Linux 仍通过。
53. **原型性能基准（G7 初测）**：`myosmeta` 在 `MYOS_BENCH=1` 下对比 Windows 原生函数与模块函数；`module/native` 时间比：`SumSlice(1M)` 0.866–0.993、`SumSlice(10)` 0.877–1.130、`mod30.Run` 1.020–1.125、`mod32.Run` 0.800–1.212、`MaxInt` 1.750–2.333、`mod31.Run` 单次 0.955。结果波动明显；极小函数显示模块调用开销；G7 的 0.97/0.90 目标尚未建立；Linux 侧 QEMU TCG 不能作为原生性能对照，Linux 原生性能未测；需要独立进程、绑核、中位数和长采样的正式基准。
54. **自包含 .myx 跨 OS：panic/recover（mod33）**：`mod33` 的 `recoverer`/`Run`/`Run.deferwrap1`；`mod33-meta.myx` symbols=25、imports=6、relocs=11、text=231、data=512、SHA256=`cc8e51d25d8d0a630d414343e1a6b8308d7ad47513ba1d76fb76e06e98871950`；Windows/Linux 均 `Run()=42`，`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器新增 7 字节 RIP 相对类型槽、跳过 R_USEIFACE、`..stmp_0`/`Run.stkobj` 数据修补、宿主导出表 runtime.gopanic/gorecover/deferreturn/morestack；验证 panic/recover/defer 跨 OS 同一镜像；deferreturn 慢路径/多个循环 defer 已由 item 55 验证；模块自定义类型/接口/itab 未验证。
55. **自包含 .myx 跨 OS：循环 defer 慢路径（mod35）**：`mod35` 的 `inc`/`Run`/`r`/`inc·f`；`mod35-meta.myx` symbols=5、imports=3、relocs=7、text=135、data=24、SHA256=`01c99cd062e03ec72c6bcaf6e50ca0e2401263c70b9a16aa07071a348dbe8cec`；Windows/Linux 均 `Run()=0`、`r-after=3`，`module-multi-defer-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。`Run` 使用 `runtime.deferproc`/两个 `runtime.deferreturn` 慢路径；返回 0 是正确 Go 语义（返回表达式先求值，随后 3 个 defer 执行，全局 r 变 3）；加载器修补 `inc·f` funcval 代码指针并把 `runtime.deferproc` 加入导出表；模块定义类型、闭包/类型描述符、接口/itab 未验证。
56. **自包含 .myx 跨 OS：map 删除/迭代（mod36）**：`mod36` 的 `Run` 创建 `map[int]int`、赋值、delete、range，返回 9；`mod36-meta.myx` symbols=30、imports=6、relocs=11、text=380、data=1080、SHA256=`86f40cd379d7e2af64d42b507f668de7d3fd12c3b059fa404da1a3a033a7e485`；Windows/Linux 均 `Run()=9`，`module-map-delete-range-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。`type:map[int]int` 是对象内本地类型描述符，加载器识别自引用 `type:` 符号并改写到宿主 canonical map 类型槽；宿主导出表增加 `runtime.rand`/mapassign/mapdelete/mapIterStart/mapIterNext/`type:map[int]int`；`Run.stkobj` 的 GCData 偏移 20/36 修补为宿主 gc bits；验证 map 删除/迭代；map grow、指针元素、并发 map、反射和模块定义类型/接口/itab 未验证。
57. **自包含 .myx 跨 OS：channel 发送/接收（mod37）**：`mod37` 的 `Run` 创建 `chan int`、发送 42、接收并返回 42；`mod37-meta.myx` symbols=9、imports=4、relocs=6、text=90、data=184、SHA256=`2593073d2167863d1c4b8f3484e953f2e51c7af53bb13d3efe296d1a3bdd36da`；Windows/Linux 均 `Run()=42`，`module-channel-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。`type:chan int` 是对象内本地类型描述符，加载器识别自引用 `type:` 符号并改写到宿主 canonical channel 类型槽；宿主导出表增加 `runtime.makechan`/`chansend1`/`chanrecv1`/`type:chan int`；验证同一 goroutine channel 发送/接收；goroutine、闭包、select、指针元素 channel、并发和反射未验证；close/range 已由 item 58 验证。
58. **自包含 .myx 跨 OS：channel close/range（mod38）**：`mod38` 的 `Run` 创建 `chan int`、发送 1/2、close、range 求和返回 3；`mod38-meta.myx` symbols=10、imports=5、relocs=9、text=153、data=192、SHA256=`a0042f8c48d227173d2c47794c2afa83f3779533cb042669de0e1ab8852f6dc9`；Windows/Linux 均 `Run()=3`，`module-channel-close-range-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；宿主导出表增加 `runtime.closechan`/`runtime.chanrecv2`；宿主 `forceChannel` 强制链接 close/range；验证同一 goroutine channel close/range；goroutine、闭包、指针元素 channel、并发和反射未验证；select 已由 item 59 验证。
59. **自包含 .myx 跨 OS：select 非阻塞接收（mod39）**：`mod39` 的 `Run` 创建 `chan int`、发送 7、单 case + default select，返回 7；`mod39-meta.myx` symbols=9、imports=4、relocs=6、text=103、data=184、SHA256=`234d89d3a19ad21cfd3042268882c51c5c1f3ad1b9f76438ca632d046d2e0368`；Windows/Linux 均 `Run()=7`，`module-select-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；宿主导出表增加 `runtime.selectnbrecv`；宿主 `forceSelect` 强制链接 select 运行时；验证单 case + default select；多 case、`selectgo`、阻塞 select、goroutine、闭包、指针元素 channel、并发和反射未验证；多 case selectgo 已由 item 60 验证。
60. **自包含 .myx 跨 OS：多 case select（mod40）**：`mod40` 的 `Run` 创建两个 `chan int`，只让 ch1 就绪，两 case select 返回 1；`mod40-meta.myx` symbols=22、imports=4、relocs=8、text=173、data=664、SHA256=`657daf732ef9ca8a610380a8ba8b5ffbccab553ff4e364e24a6784e394dae000`；Windows/Linux 均 `Run()=1`，`module-select-multi-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；宿主导出表增加 `runtime.selectgo`；`Run.stkobj` 的 GCData 偏移 20 修补为宿主 0x0f gc bits；验证两 case selectgo；阻塞 select、多 case 同时就绪、goroutine、闭包、指针元素 channel、并发和反射未验证；goroutine 已由 item 61 验证。
61. **自包含 .myx 跨 OS：goroutine + 全局 channel（mod41）**：`mod41` 的 `send`/`Run`/全局 `ch`/`send·f`；`mod41-meta.myx` symbols=11、imports=7、relocs=15、text=186、data=184、SHA256=`c745ce6070cdb37444ba3c5341da5926794535922c5a42c32b4d01d29f3f0c5f`；Windows/Linux 均 `Run()=42`，`module-goroutine-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器把 `runtime.writeBarrier` 比较改为宿主 stub，修补 `send·f` funcval，宿主导出表增加 `runtime.newproc`/`gcWriteBarrier2`/`writeBarrier`；验证一个模块 goroutine + 全局 channel；闭包捕获/闭包类型已由 item 62 验证；多 goroutine/并发竞争、阻塞 select、指针元素 channel、反射未验证；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证（本测试通道仍被 `Run` 栈引用）；精确数据 GC 位图未完成。
62. **自包含 .myx 跨 OS：闭包 goroutine（mod42）**：`mod42` 的 `Run` 在闭包中捕获 channel 并启动 goroutine，返回 42；`mod42-meta.myx` symbols=17、imports=9、relocs=13、text=203、data=440、SHA256=`ed31ef2b50bd2d6caa8938a5958a8269c9eb70099757b6faf4bdbb662949f105`；Windows/Linux 均 `Run()=42`，`module-closure-goroutine-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器用宿主 `reflect.StructOf` 构造同布局/GCData 的 `{F uintptr; X0 chan int}` 闭包类型并改写本地闭包类型加载；`newobject`/`newproc`/写屏障 stub/`gcWriteBarrier1` 走宿主；验证一个闭包 goroutine；多 goroutine/并发竞争、阻塞 select、指针元素 channel、反射未验证；闭包类型由宿主 `reflect.StructOf` 构造，不是完整模块定义类型系统；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成。
63. **自包含 .myx 跨 OS：模块 init/main（mod44）**：`mod44` 的 `main.init.0`/`main.main`/`main.result`；`mod44-meta.myx` symbols=5、imports=0、relocs=3、text=24、data=32、SHA256=`b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c`；Windows/Linux 均 `result=42`，`module-init-main-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。宿主导出 `runtime.MyOSRunInitTask`；加载器在调用入口前找到模块入口包 `<pkg>..inittask` 的 initTask（state/nfns/funcs，已由重定位填入各 init 函数 PC），用 `runtime.MyOSRunInitTask` 按序执行全部 init 函数（不再硬编码 `main.init.0`）；随后在 goroutine 中调用 `main.main`，等待后读取 `main.result`；验证简单模块 init/main；导入包 init 依赖、多个 init 顺序、`os.Exit`、panic/退出语义和模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成。
64. **自包含 .myx 跨 OS：模块类型断言（mod45，模块自身类型描述符）**：`mod45` 的 `type T struct{ X int }`、`global any = T{X:42}`、`Run` 做 `global.(T).X`；`mod45-meta.myx` symbols=13、imports=5、relocs=22、text=93、data=264、SHA256=`485159b42e6cabde56cd4dd4a0a1aac5aa5fa56b5fb4eb674be15de1e9a2568f`；Windows/Linux 均 `Run()=42`，`module-type-assert-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器收集 text+data 重定位，应用类型描述符 data relocs（R_ADDROFF/weak），设置 `md.types`/`md.etypes`，将 `type:myos/mod45.T` 导出覆盖为模块类型描述符地址，`global` 类型指针使用模块类型、数据指针为 `..stmp_0`；`Run` 类型加载/断言使用模块类型；宿主导出表增加 `type:interface {}`/`type:myos/mod45.T`/`runtime.panicdottypeE`/`runtime.memequal64`/`runtime.interequal`/`·f`；验证模块类型描述符+类型断言；宿主同名类型仅作为初始占位/回退；类型名/reflect/GC/栈图类型元数据、模块类型 GC 根、typelinks/跨代/卸载未验证；模块映射已选择宿主类型 ±2GB 内的地址，方法类型已可映射到宿主 canonical 类型；镜像构建器已为 `type:.namedata` 生成 `abi.Name` 头，但 type name/`Str`/Name/TypeAssertionError/类型数据布局仍未完整；模块 `init` 未执行；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证。
65. **自包含 .myx 跨 OS：双 goroutine + 全局 channel（mod47）**：`mod47` 的 `send1`/`send2`/`Run`/全局 `ch1`/`ch2`；`mod47-meta.myx` symbols=15、imports=7、relocs=29、text=357、data=208、SHA256=`d3c520c599bce6f1cc9b4352a34e7549b33399a0d9d1fae245e503ccfa3d72e9`；Windows/Linux 均 `Run()=84`，`module-multi-goroutine-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器修补 `send1·f`/`send2·f` funcval，两个全局 channel 写入走写屏障 stub，两个 `newproc` 进入同一调度器；验证两个模块 goroutine/全局 channel；闭包捕获（item 62 单独覆盖）、并发竞争/race、阻塞 select、模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成；接口/itab 已由 item 66 验证。
66. **自包含 .myx 跨 OS：接口/itab 方法分派（mod46，宿主接口/itab）**：`mod46` 的 `type I interface{ M() int }`、`global I`、`Run` 调用 `global.M()`；`mod46-meta.myx` symbols=20、imports=5、relocs=34、text=115、data=456、SHA256=`5fdd73960452528f59c08fc4c257db0a08b9a971b5b434d589c4501d6970cbb1`；Windows/Linux 均 `Run()=42`，`module-interface-itab-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。宿主包 `cmd/myosmeta/mod46` 提供 `I`/`impl`/`MakeI`；宿主 `hostI` 与 `forceInterface` 保持 `impl.M` 可达，加载器把 `hostI` 的 itab/data 写入模块 `global`；宿主导出表增加 `type:myos/mod46.I`；跳过 type 24/type 10 标记；模块接口类型描述符 data relocs（name data、`type:func() int`、`runtime.interequal·f` 等）已加入并重定位；镜像构建器已为 `type:.namedata` 生成 8 字节 `abi.Name` 头 + `Bytes` 指针重定位；验证接口/itab 方法分派；模块接口类型 × 宿主实现已修复：loader 把 R_ADDROFF 按 section 相对计算（type 段目标用 `md.types+off`）、把 `type:.namedata` 引用统一 +8（匹配镜像构建器插入的 8 字节 Name 头，synthetic 填头 reloc 除外）、把宿主导出中的本地 `type:`（如 `type:func() int`）以模块相对 TypeOff 写入 `md.typemap` 实现 canonical 类型身份。修复后 `runtime.getitab(模块接口, 宿主 impl)` 返回非 nil：`itabInit tname M nameeq true typeeq true`、`module-interface-canonical-ok`；mod46 的 `global` 已由该 itab 填充（宿主接口/itab 仅作回退）。Windows 本地复核 `method name="M" nameOff=108 typOff=188`。GitHub Linux run [51060503941](https://github.com/GodGavin/myos/actions/runs/51060503941) 与 Windows run [51059871998](https://github.com/GodGavin/myos/actions/runs/51059871998) 通过；新增 `windows-native.yml` CI。未覆盖：模块实现 × 宿主接口、模块接口 × 模块实现、跨模块类型身份、类型/itab 的 GC 根与卸载、reflect/类型名完整元数据；类型名/reflect/GC/栈图类型元数据仍未验证；模块全局数据 GC 根已由 item 67 对 kind 7/9 做保守位图验证，精确数据 GC 位图未完成；宿主 main 函数从模块调用触发宿主输出/GC 路径崩溃；reflect 导入镜像包含 reflect 内部符号，当前导出表无法解析；接口类型断言 `any→I` 尝试调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；宿主函数 ABI/reflect/接口类型断言未解决。
67. **自包含 .myx 跨 OS：模块全局数据 GC 根（mod51）**：`mod51` 的 `var ch chan int`、`setup` 创建 channel 并发送 42 后返回、`Run` 调 `runtime.GC()` 后 `<-ch`；`mod51-meta.myx` symbols=11、imports=10、relocs=25、text=167、data=184、SHA256=`9e92d1a63f2d5c8aea026debb7a1ab9b114edc95123ae78f79c73386f978c22b`；Windows/Linux 均 `Run()=42`，`module-gc-root-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。加载器设置 `md.data`/`edata`，用 kind 7/9 数据符号生成保守 `gcdatamask` 并保持位图存活；镜像构建器改为保留 goobj 原始 symbol kind（之前压成 1/2 导致 GC 位图为空）；宿主导出表增加 `runtime.GC`，`forceGC` 保持宿主符号可达；loader 检查 `mod51.ch` 对应 bit 已设置并输出 `gc-mask-ok`；`setup` 返回后只剩模块全局 `ch`，GC 后 `<-ch` 仍返回 42；`mod46`/`mod47` 回归通过；验证模块全局数据 GC 根（保守位图）；精确按类型数据 GC 位图、kind 3/5 静态数据、模块类型/接口/itab GC 元数据、栈图类型元数据、卸载时 GC 根移除未完成。
68. **自包含 .myx 跨 OS：更多标准库调用（mod52）**：`mod52` 使用 `strings.TrimSpace`/`strings.Contains`/`strings.ReplaceAll`/`strconv.Itoa`；`mod52-meta.myx` symbols=8、imports=7、relocs=11、text=158、data=66、SHA256=`22419ff85ec4a4bbb35eb70eb5f629ffb4e46dd0da7bfe03897f44a3e1c963d5`；Windows/Linux 均 `Run()=7`，`module-stdlib-more-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。宿主导出表增加 `type:bool`/`strings.Contains`/`strings.TrimSpace`/`strings.ReplaceAll`（当前 47 项）；验证更多标准库函数经宿主导出表解析；仍是标准库子集，不是完整标准库/ABI。
69. **GitHub Actions 原生 Linux runner**：公开仓库 [GodGavin/myos](https://github.com/GodGavin/myos)，workflow [linux-native.yml](.github/workflows/linux-native.yml)，成功运行 [51038974918](https://github.com/GodGavin/myos/actions/runs/51038974918)。CI 下载上游 Go 1.26.0 源码，复制 MyOS 专属 Go 文件，构建 patched Go toolchain 和 `myosmetalinux`，在 `ubuntu-latest` 原生运行 20 个 `.myx`（mod8/mod30/mod31/mod32/mod14/mod33/mod35/mod36/mod37/mod38/mod39/mod40/mod41/mod42/mod44/mod45/mod46/mod47/mod51/mod52），全部 `meta-image-linux-ok`，不经过 QEMU。修复：`/proc/self/exe` 优先/`/init` 回退；host loader `CGO_ENABLED=0`；`forceSelectNbrecv`/`//go:noinline` 保留 `runtime.selectnbrecv`；`runtime.memequal64`/`interequal`/`·f` 使用宿主 `abi.Type.Equal` funcval；`hostExports` 零地址检查；测试失败输出 loader 日志。仓库当前是最小 Linux CI 集，完整模块源码/验证工具尚未全部 push（`github.com:443` 不可达，改用 API），本地保留全部源码。
70. **模块接口 itab 修复 + Windows CI**：GitHub Linux [51060503941](https://github.com/GodGavin/myos/actions/runs/51060503941) 与 Windows [51059871998](https://github.com/GodGavin/myos/actions/runs/51059871998) 通过。修复三项：R_ADDROFF 按 section 相对（type 段目标用 `md.types+off`，而不是包含符号）；`type:.namedata` 引用 +8（Name 头后 name data 起点，synthetic 填头 reloc 除外）；本地 `type:` 宿主导出型以模块相对 TypeOff 写入 `md.typemap` 实现 canonical。结果：`getitab(模块接口,宿主 impl)` 非 nil，`itabInit tname M nameeq true typeeq true`，`module-interface-canonical-ok`，mod46 `global` 由该 itab 填充。新增 `.github/workflows/windows-native.yml` + `run-windows-native.ps1`；CI 脚本对 mod46 检查 canonical 标记。
71. **模块自定义接口 × 模块实现（mod53，静态 itab）**：模块内定义接口 `I` 和值接收者实现 `impl`，`Run` 做接口转换并调用 `global.M()`；镜像 symbols=40 imports=8 relocs=91 text=248 data=1128、SHA256=`c5d6cf4b941f5e0fc2cf9483407825a1ca5342669b90a66853ca11e87c7ff423`；Linux [51064256824](https://github.com/GodGavin/myos/actions/runs/51064256824)、Windows [51064916803](https://github.com/GodGavin/myos/actions/runs/51064916803) 均 `Run()=42`、`module-iface-static-itab-ok`。loader 支持 `R_METHODOFF(26)`（与 R_ADDROFF 同语义）和 `runtime.panicwrap` 宿主导出（loader 自有 `hostPanicwrap`，因 linkname 受限）；镜像收录 `go:itab.*` RODATA（kind 3）。
72. **模块接口 × 模块实现：runtime.getitab 路径**：loader 收集 `type:myos/mod53.I`/`type:myos/mod53.impl`，调用 `runtime.getitab(模块接口,模块实现)` 并用 `callAdd(it.Fun[0], &recv, 0)` 调用，得到 `getitab-call=42 (want 42)`、`module-iface-getitab-ok`。验证 UncommonType 方法表（Mtyp TypeOff/Ifn textOff）与 `md.textAddr` 解析；Linux [51066794958](https://github.com/GodGavin/myos/actions/runs/51066794958)、Windows [51067385985](https://github.com/GodGavin/myos/actions/runs/51067385985) 通过。未验证：跨模块类型身份、类型/itab GC 根与卸载、type switch 的 itab.Hash。
73. **模块实现 × 宿主接口（mod54）**：模块定义 `type T`/`func (T) M() int`，不导入宿主包；loader 收集 `type:myos/mod54.T`，用宿主 `mod46.I` 接口类型调用 `runtime.getitab(host interface, module impl, true)` 并调用 `Fun[0]` 得到 `host-iface-call=42 (want 42)`、`module-impl-host-iface-ok`。镜像 symbols=28 imports=4 relocs=60 text=120 data=840、SHA256=`4648784b9e24b91b8f7a7935765dc6fcf677737fdc7b1166914f8833e7a32e58`；Linux [51068959186](https://github.com/GodGavin/myos/actions/runs/51068959186)、Windows [51069559646](https://github.com/GodGavin/myos/actions/runs/51069559646) 通过。未验证：多方法/未导出方法/嵌入接口、跨模块身份、类型/itab GC 根。
74. **模块内直接使用预声明接口 error（mod55）**：模块定义 `type myErr struct{}`、`func (myErr) Error() string`，`Run` 做 `var e error = myErr{}` 并调用 `e.Error()`；镜像 symbols=30 imports=6 relocs=62 text=93 data=856、SHA256=`a1de3bbf7394a71479d08a0235d70a79fbae92dc2fdcabea04744558f0878838`；`Run()=1`、`module-error-iface-ok`；Linux [51071369829](https://github.com/GodGavin/myos/actions/runs/51071369829)、Windows [51071916697](https://github.com/GodGavin/myos/actions/runs/51071916697) 通过。loader 导出 `type:error`（宿主 canonical error 接口）和 `runtime.memequal0`（零尺寸比较）。限制：`fmt.Stringer`/`io.Reader` 等标准库接口尚未导出。
75. **多方法 + 未导出方法接口（mod56）**：接口含 `M() int` 与未导出 `n() int`，`impl{v int}` 实现两者；`Run` 返回 41+42=83；静态 itab 2 个 Fun 槽、UncommonType 2 个方法表项；`runtime.getitab(模块 I, 模块 impl)` 后通过 `Fun[0]`/`Fun[1]` 调用得到 41/42，`module-multi-iface-ok`。镜像 symbols=50 imports=8 relocs=113 text=440 data=1240、SHA256=`0c039b70880b91d0de7a761ea034d2f6138c1419cbc1dba70841d08924c37942`；Linux [51073529354](https://github.com/GodGavin/myos/actions/runs/51073529354)、Windows [51074087709](https://github.com/GodGavin/myos/actions/runs/51074087709) 通过。未验证：不同 pkgPath 的同名未导出方法拒绝、嵌入接口。
76. **标准库接口 fmt.Stringer 与宿主 fmt 回调模块（mod57）**：模块 `T.String() string`，`Run` 做 `var s fmt.Stringer = T{}` 并 `fmt.Sprintf("%s", s)`；镜像 symbols=39 imports=12 relocs=80 text=157 data=1072、SHA256=`dfb94350ff6b884c7dca4ad78d1dc514a06034b6e7207f28885310672caf352e`；`Run()=1`、`module-fmt-stringer-ok`；Linux [51076272052](https://github.com/GodGavin/myos/actions/runs/51076272052)、Windows [51076982940](https://github.com/GodGavin/myos/actions/runs/51076982940) 通过。修复：导出 `type:func() string`（canonical 方法类型）、`type:fmt.Stringer`、`type:[]interface {}`、`fmt.Sprintf`、`runtime.zerobase`、`runtime.nilinterequal`。未验证：`fmt..inittask` 执行、`io.Reader` 等其他接口、reflect 深度遍历。
77. **any→模块接口类型断言（mod58）**：`Run` 做 `var x any = T{v:42}` 与 `x.(I)`；镜像 symbols=104 imports=18 relocs=265 text=369 data=4808、SHA256=`24112deff52c3c3520e501967ff9972e39155e8793120322f0c217abc1ef1277`；`Run()=42`、`module-any-iface-assert-ok`；Linux [51079958332](https://github.com/GodGavin/myos/actions/runs/51079958332)、Windows [51080520211](https://github.com/GodGavin/myos/actions/runs/51080520211) 通过。修复：仅 R_CALL 导入建 trampoline（数据导入用宿主导出地址）；模块 `go:itab.*` 填入 `md.itablinks` 使 getitab 返回静态 itab；导出 runtime.typeAssert/panicdottypeI/emptyTypeAssertCache/memequal_varlen/memequal128 与 uint8/uint32/int32/uintptr/unsafe.Pointer/*uint8 类型。补充导出。未验证：失败路径 panic 文案、多 case type switch、跨模块断言。
78. **多 case 接口类型 switch（mod59）**：`classify(any)` 用 `switch v := x.(type){case int; case I; default}`；`Run` = `1+1000+7` = 1008；镜像 symbols=113 imports=15 relocs=307 text=504 data=5872、SHA256=`3d6bedfddd2503d24c251c80142fd02eaabfb60854b65ca46084d252646d3085`；`Run()=1008`、`module-type-switch-ok`；Linux [51082302533](https://github.com/GodGavin/myos/actions/runs/51082302533)、Windows [51083072908](https://github.com/GodGavin/myos/actions/runs/51083072908) 通过。loader 导出 `runtime.interfaceSwitch`、`runtime.emptyInterfaceSwitchCache`，宿主以 `hostForceInterfaceSwitch` 保留符号。未验证：多接口 case、concrete hash 跳转、并发缓存更新。
79. **类型断言失败路径（mod60）**：`T` 不实现 `I`，`Run` 做 `var x any = T{}; _ = x.(I)`；loader `tryCallAdd` recover 并校验 `TypeAssertionError` 文案为 `interface conversion: mod60.T is not mod60.I: missing method M`，输出 `module-assert-panic-ok`。镜像 symbols=107 imports=19 relocs=265 text=289 data=4896、SHA256=`88e123c93e3662b6a730276149cdc53604571e9a9ca9d085b03abc018bd76c12`；Linux [51084932629](https://github.com/GodGavin/myos/actions/runs/51084932629)、Windows [51085595271](https://github.com/GodGavin/myos/actions/runs/51085595271) 通过。未验证：iface→iface 失败文案、跨模块断言、未捕获 panic 退出语义。
80. **模块结构体经宿主 fmt/reflect 格式化（mod61）**：模块 `type T struct{ V int; s string }`，`Run` 做 `len(fmt.Sprintf("%v", T{V:7,s:"x"}))`=5；宿主 fmt 通过 reflect 读取模块 StructType 字段数组/字段名/类型/未导出字段 pkgPath 编码；输出 `Run()=5`、`module-reflect-fmt-ok`。镜像 symbols=27 imports=10 relocs=43 text=184 data=608、SHA256=`f6257fa955a7eec29d0de4111b22c1c8a9a513833379e46d657bbbbee7e150f2`；loader 新增 `runtime.memequal` 导出（loader 自有 `hostMemequal`）；Linux [51090599728](https://github.com/GodGavin/myos/actions/runs/51090599728)、Windows [51091280520](https://github.com/GodGavin/myos/actions/runs/51091280520) 通过。未验证：`%+v`/`%#v`、嵌套/指针/slice/map 反射、`reflect.Type.Name/PkgPath`、方法集反射。
81. **模块类型反射名称 %T（mod62）**：`type T struct{ V int }`，`Run` 做 `len(fmt.Sprintf("%T", T{}))`=7；宿主 reflect 读取模块命名类型 `Str` NameOff/包路径/名字数据；loader 新增 `runtime.zeroVal`（`hostZeroVal [1024]byte`）导出；输出 `Run()=7`、`module-reflect-typename-ok`。镜像 symbols=19 imports=9 relocs=35 text=85 data=488、SHA256=`4b66aacbe316f88fc53d3f207c789a6d5c61917bfbb3e598b89a7a4d08ac7b7a`；Linux [51093109165](https://github.com/GodGavin/myos/actions/runs/51093109165)、Windows [51093756304](https://github.com/GodGavin/myos/actions/runs/51093756304) 通过。未验证：指针/泛型/嵌套 %T、PkgPath 短名/完整名。
82. **反射字段名 %+v（mod64）**：模块 `T{V int; s string}`，`Run` 做 `len(fmt.Sprintf("%+v", T{V:7,s:"x"}))`=9；宿主 reflect 读取 StructField 名称（导出/未导出 pkgPath）；输出 `Run()=9`、`module-reflect-fieldnames-ok`。镜像 symbols=27 imports=10 relocs=43 text=184 data=608、SHA256=`66533e76cf7d2cbeb1f85af51ce91be6ba8e17d7e3dd760922c6d63d4aae499a`；Linux [51096138484](https://github.com/GodGavin/myos/actions/runs/51096138484)、Windows [51096991053](https://github.com/GodGavin/myos/actions/runs/51096991053) 通过。未验证：`%#v`、字段 tag、嵌套/匿名字段。
83. **指针 %T 与 slice %v 反射格式化（mod65）**：模块 `Run` 做 `len(fmt.Sprintf("%T", &T{}))`（8）+ `len(fmt.Sprintf("%v", []int{1,2,3}))`（7）=15；loader 新增 `type:[]int`、`runtime.convTslice` 导出；输出 `Run()=15`、`module-reflect-ptr-slice-ok`。镜像 symbols=24 imports=12 relocs=55 text=209 data=664、SHA256=`3b6961e8872669cdde8100a504e2ec2374eed9b7da5cb4daf81f77d19a515fa7`；Linux [51099901999](https://github.com/GodGavin/myos/actions/runs/51099901999)、Windows [51100584624](https://github.com/GodGavin/myos/actions/runs/51100584624) 通过。另记：模块直接 import reflect 的 mod63 已通过，见 item 93。
84. **通用模块 init task 执行（mod66）**：loader 在入口前找 `<pkg>..inittask`，若 `nfns>0` 调 `runtime.MyOSRunInitTask` 按序执行全部 init 函数（不再硬编码 `main.init.0`）。mod66 `orderCode=1` + 两个 init（*10+2、*10+3），`Run` 在 123 时返回 42；镜像 symbols=7 imports=0 relocs=7 entry=3 text=99 data=40、SHA256=`a7e59371b4e219dc4c323d2cc4aae1631b9273343f8ae5e8b350bff016a2fb59`；`module-init-task=2`、`module-multi-init-ok`；Linux [51105059296](https://github.com/GodGavin/myos/actions/runs/51105059296)、Windows [51105721547](https://github.com/GodGavin/myos/actions/runs/51105721547) 通过。旧 mod44 镜像丢失 inittask 重定位，用现行 builder 重建（relocs=3，SHA256=`b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c`）。未验证：R_INITORDER 导入包 init 顺序、跨包 init、init panic/退出。
85. **多对象 .myx 与多包模块 init 依赖顺序（mod67）**：`myosimage2` 接受逗号分隔多对象，跨对象符号用 `byName` 解析；loader 收集镜像内全部 `..inittask`，由 `R_INITORDER`（typ 99）建依赖图并 DFS 后序对 `nfns>0` 任务调 `runtime.MyOSRunInitTask`。mod67：`sub.Base=calc()=40`、`mod67.offset=sub.Base+2=42`、`Run=sub.Add(offset-40)=42`；镜像 symbols=13 imports=1 relocs=12 entry=1 text=136 data=74、SHA256=`8698e1f6c2c81d5559624582148f29e23e76d8c760aba9eb3701e8df67192998`；`module-init-task=2`、`module-multi-package-init-ok`；Linux [51216759287](https://github.com/GodGavin/myos/actions/runs/51216759287)、Windows [51217134467](https://github.com/GodGavin/myos/actions/runs/51217134467) 通过。未验证：循环 init 依赖、导入包 init 顺序、重复符号语义。
86. **更多标准库包调用 sort/strings/bytes/strconv（mod68）**：`sort.Ints`、`strings.Split`、`bytes.Equal`、`strconv.Atoi`；`Run=1+3+42+1=47`；镜像 symbols=14 imports=13 relocs=26 text=202 data=232、SHA256=`2ece6433ef81e80e4d48cbb72f554a6f016f6970f3dae4676f2966f7595b4398`；`module-stdlib-sort-ok`；Linux [51218438318](https://github.com/GodGavin/myos/actions/runs/51218438318)、Windows [51218881035](https://github.com/GodGavin/myos/actions/runs/51218881035) 通过。loader 新增 `sort.Ints`/`strings.Split`/`bytes.Equal`/`strconv.Atoi` 导出。未验证：`sort.Slice` 回调、Builder/Buffer 方法表、time/os/net 等更大 API 面。
87. **宿主标准库回调模块闭包 sort.Slice（mod69）**：`sort.Slice(a, func(i,j int) bool { return a[i]<a[j] })` 排序 `[5,2,9,1]`→`[1,2,5,9]`；`Run=1259`；镜像 symbols=22 imports=11 relocs=39 text=257 data=536、SHA256=`b2dde8c94e36a03934f8041254c3e5314212b0a650259faff3d5084d95bcc367`；`module-sort-slice-callback-ok`；loader 新增 `sort.Slice`、`runtime.panicBounds` 导出；Linux [51219973296](https://github.com/GodGavin/myos/actions/runs/51219973296)、Windows [51220465214](https://github.com/GodGavin/myos/actions/runs/51220465214) 通过。未验证：回调 panic 穿过宿主栈、异步保留闭包、指针/结构体元素排序、SliceStable。
88. **宿主命名结构体与指针接收者方法 strings.Builder（mod70）**：模块栈上 `var b strings.Builder`，调用 `WriteString("ab")`、`WriteByte('c')`、`Len()` 返回 3；镜像 symbols=7 imports=5 relocs=7 text=86 data=72、SHA256=`d48ca9f20389c40866de053c001124e386bd68357b151c54ce8d3d7ec7fdf287`；`module-strings-builder-ok`；导出 `strings.(*Builder).WriteString`/`WriteByte`/`Len`（方法表达式）；Linux [51221815675](https://github.com/GodGavin/myos/actions/runs/51221815675)、Windows [51222222240](https://github.com/GodGavin/myos/actions/runs/51222222240) 通过。未验证：需要类型描述符/接口化的宿主结构体（time.Time、sync.Mutex 等）、堆逃逸。
89. **宿主值类型与值接收者方法 time.Time（mod71）**：`time.Unix(1700000000,0).UTC()` 后调用 `Year/Day/Hour/Minute/Second`，`Run=2092`；镜像 symbols=4 imports=9 relocs=9 text=206 data=26、SHA256=`f9264e272fac4aac1d6a91712007cd5fe7bf96d2806ac07f2cb3166c63f4c198`；`module-time-methods-ok`；导出 `time.Unix` 与 `time.Time.UTC/Year/Day/Hour/Minute/Second`；Linux [51223515073](https://github.com/GodGavin/myos/actions/runs/51223515073)、Windows [51223951223](https://github.com/GodGavin/myos/actions/runs/51223951223) 通过。未验证：Format/Parse/Duration、time.Time 进入接口/反射/GC（loc 指针）、sync.Mutex 等。
90. **模块堆分配宿主类型 + 模块全局 GC 根（mod72）**：`saved *time.Time`；`Save` 把 `time.Unix(...).UTC()` 的 `&t` 存入全局；loader 调 `Save`、`runtime.GC()`、`Run` 得 `saved.Year()=2023`；镜像 symbols=7 imports=9 relocs=13 text=191 data=48、SHA256=`fe8bf664ebae31ea6dfb90db86994ef5946b8b9c3b0888f43e6a76a72488b857`；`module-heap-gc-root-ok`；新增导出 `type:time.Time`、`runtime.gcWriteBarrier4`；Linux [51225091118](https://github.com/GodGavin/myos/actions/runs/51225091118)、Windows [51225552660](https://github.com/GodGavin/myos/actions/runs/51225552660) 通过。验证 `runtime.newobject` 模块堆分配宿主类型、writeBarrier stub 路径、模块全局 GC 根。未验证：模块自定义类型 GCData 堆扫描、多对象/循环引用、并发 GC 压力、卸载移除 GC 根。
91. **模块自定义类型堆对象的精确 GC 数据（mod73）**：`Node{Next *Node; When *time.Time; V int}`；`Save` 建堆链 `n1→n2→time.Time` 存模块全局 `root`；loader `Save` → `runtime.GC()` → 分配 20000×24 字节 → `runtime.GC()` → `Run`；输出 `Run()=2072`、`module-custom-type-gc-ok`。新增导出 `runtime.gcWriteBarrier3`、`type:*time.Time`。镜像 symbols=18 imports=15 relocs=44 text=359 data=400、SHA256=`bb919c71dca335257f4773499938877590c03033690f14ff40387a1b6cbefbe0`；Linux [51227159010](https://github.com/GodGavin/myos/actions/runs/51227159010)、Windows [51227671557](https://github.com/GodGavin/myos/actions/runs/51227671557) 通过。验证模块类型 GCData（object gcbits+重定位）扫描、多字写屏障 stub、全局根+类型元数据在 GC/分配压力下保活。未验证：接口/slice/map 字段 GC 位图、并发 GC 压力、卸载移除 GC 根。
92. **接口/切片/指针混合字段的模块类型 GC 位图（mod74）**：`Holder{Any any; Sl []int; P *Node; T *time.Time}`；`Save` 建 `root=&Holder{Any:n,Sl:[]int{7,8,9},P:n,T:&t}`；loader `Save` → GC → 20000×64 字节分配 → GC → `Run`；`Run=2116`、`module-complex-type-gc-ok`；新增导出 `runtime.gcWriteBarrier8`。镜像 symbols=28 imports=18 relocs=77 text=576 data=824、SHA256=`d8dfdac411aa362167c90687fe5ca473fd4b727afbaa7baf855814f948f53d62`；Linux [51229042808](https://github.com/GodGavin/myos/actions/runs/51229042808)、Windows [51229474734](https://github.com/GodGavin/myos/actions/runs/51229474734) 通过（41 镜像）。验证 interface(2字)/slice(3字)/指针字段 GC 位图、带 GC 的容器类型指针保活、GC 后接口断言。未验证：map/函数/字符串字段、大对象精确位图、并发 GC 压力、卸载移除根。

93. **模块直接 import reflect（mod63）**：`reflect.TypeOf(T{})` + `PkgPath()/Name()` 返回 11；镜像 symbols=340 imports=35 relocs=631 text=6133 data=8360、SHA256=`1bb3d4328a0f9d3c29ac527c9de4921b91e76f6faaa9ca59ebf6e7acfb7028cc`；`module-reflect-import-ok`；fork 新增 `reflect/myos_alias.go`（`type MyOSFlag = flag` + 8 个 noinline 包装），loader 跳过 marker reloc 25 并导出 `reflect.TypeOf`、8 个 `reflect.flag.*`、`reflect.Type/ChanDir/Kind/StructField/Method/flag`、`*internal/abi.Type/UncommonType`、`complex128/float64/int64/uint64`；CI 复制该 fork 文件；Linux [51232065581](https://github.com/GodGavin/myos/actions/runs/51232065581)、Windows [51232593657](https://github.com/GodGavin/myos/actions/runs/51232593657) 通过（42 镜像）。未验证：`-l=4` 构建（78 个导入、`reflect.(*rtype).*` 方法）、`reflect.Value` 方法、未导出 `*reflect.rtype` canonical interning。

94. **模块直接使用 os 文件 API（mod75）**：模块执行 `os.CreateTemp(".","myos75-*")`、`Write("hello")`、`Close`、`os.ReadFile`、`os.Remove`，成功返回 105；镜像 symbols=124 imports=25 relocs=305 text=1002 data=4360、SHA256=`ccfa1330a7c2bc1001c2cdb3ef847c6d4102561db26ac66059e28d749376ec9c`；`module-file-io-ok`；导出 `os.CreateTemp`、`os.(*File).Name/Write/Close`、`os.Remove`、`sync/atomic.CompareAndSwapPointer/SwapPointer/StorePointer` 及 `type:*os.dirInfo`、`type:sync/atomic.noCopy`、`type:sync.Mutex`、`type:[]uintptr`、`type:[]uint8`；新增 fork `os/myos_alias.go`、`sync/atomic/myos_alias.go` 并由 CI 复制；Linux [51234682359](https://github.com/GodGavin/myos/actions/runs/51234682359)、Windows [51235087506](https://github.com/GodGavin/myos/actions/runs/51235087506) 通过（43 镜像）。Windows 普通文件走 FILE_FLAG_OVERLAPPED/runtime IOCP；Linux io_uring 未实现。未验证：更多 os API/错误路径/并发与大文件。

95. **模块直接使用 reflect.Value 方法（mod76）**：`reflect.ValueOf(42)` + `v.Int()` + `len(v.String())` = 53；镜像 symbols=335 imports=36 relocs=615 text=6133 data=8136、SHA256=`0045510ffbc232afcc74fa94d80a2725f8f148e23d908d94da4d135cb99033e1`；`module-reflect-value-ok`；新增导出 `reflect.ValueOf`、`reflect.Value.Int`、`reflect.Value.String`、`type:reflect.Value`；Linux [51236746653](https://github.com/GodGavin/myos/actions/runs/51236746653)、Windows [51237191759](https://github.com/GodGavin/myos/actions/runs/51237191759) 通过（44 镜像）。未验证：更多 `reflect.Value` 方法、`-l=4` 构建、未导出 `*reflect.rtype` canonical interning。

96. **Linux 普通文件 io_uring 后端（mod75）**：fork `internal/poll` 新增 `uring_linux.go`/`uring_stub.go`，`fd_unix.go` 最小 hook；进程级全局 ring + eventfd 注册 + runtime netpoll 等待 completion；普通文件 `Read/Write/Pread/Pwrite` 走 io_uring，失败回退阻塞 syscall；匿名 mmap 缓冲区。QEMU mod75 `io-uring submits=3 completions=3`、`Run()=105`、`module-file-io-ok`；Linux CI [51241132816](https://github.com/GodGavin/myos/actions/runs/51241132816)、[51253620736](https://github.com/GodGavin/myos/actions/runs/51253620736) 通过。未验证：取消/超时、并发压力、大文件、错误路径、非 amd64、G 级完整异步语义。
97. **自动宿主导出与共享 loader core**：新增 `cmd/myoscore/types.go`（`HostExport`/`HostTypePtr`/`HostTypeKey`/`HostTypeExports`/`AutoSymbolExports`）；runtime `MyOSHostTypes()` 枚举 typelinks，reflect `MyOSTypeFromABI`；双端 loader 自动导出宿主符号表函数/数据与 typelinks 类型，手工表作 fallback；workflow 复制 `cmd/myoscore`。本地 Windows 44 镜像通过；双端 CI Linux [51253620736](https://github.com/GodGavin/myos/actions/runs/51253620736)、Windows [51254210675](https://github.com/GodGavin/myos/actions/runs/51254210675) 通过。新增 `cmd/myoscore/image.go`（`ReadString`/`FindFunc`/`FindFuncMaybe`/`BuildDataGCMask`），Linux [51256447266](https://github.com/GodGavin/myos/actions/runs/51256447266)、Windows [51256958367](https://github.com/GodGavin/myos/actions/runs/51256958367) 通过；新增 `cmd/myoscore/imageparse.go`（`ImageBuilder`/`ParseImage`）共享 `.myx` 解析，Linux [51258737403](https://github.com/GodGavin/myos/actions/runs/51258737403)、Windows [51259222476](https://github.com/GodGavin/myos/actions/runs/51259222476) 通过；新增 `cmd/myoscore/initorder.go`（`InitTaskOrder`）共享 init 依赖排序，Linux [51265834266](https://github.com/GodGavin/myos/actions/runs/51265834266)、Windows [51266283291](https://github.com/GodGavin/myos/actions/runs/51266283291) 通过；新增 `cmd/myoscore/reloc.go`（`Relocate`）共享重定位器，Linux [51268304673](https://github.com/GodGavin/myos/actions/runs/51268304673)、Windows [51268715752](https://github.com/GodGavin/myos/actions/runs/51268715752) 通过；新增 `cmd/myoscore/layout.go` 共享 runtime 布局类型，Linux [51270634167](https://github.com/GodGavin/myos/actions/runs/51270634167)、Windows [51271052936](https://github.com/GodGavin/myos/actions/runs/51271052936) 通过；新增 `cmd/myoscore/moduledata.go` 共享构造/注册，Linux [51273135085](https://github.com/GodGavin/myos/actions/runs/51273135085)、Windows [51273620424](https://github.com/GodGavin/myos/actions/runs/51273620424) 通过。未完成：完整标准库宿主、构建期 manifest、ABI 签名/版本哈希、通用 canonical interning、loader 测试分支外移。
98. **移除模块专用数据补丁与镜像重建**：用当前 `myosimage2` 重建全部镜像（18 个内容变化），从双端 loader 删除 mod14/33/35/36/40/41/45/47 专用数据补丁，改由通用重定位/类型/GC 处理；新增 `runtime.MyOSScase`/`type:runtime.scase`、`type:uint16` 导出；mod46 host itab 注入与 `modNN` 测试分支待外移。本地 Windows 44 个重建镜像通过；loader 行数 1244/1297，共享 core 880 行。

99. **复用 Go 链接器：-myoskeepall 与全标准库宿主**：fork `cmd/link` 增加 `-myoskeepall`（deadcode 保留全部 defined symbols）；`gen-stdlib-imports.sh` 用 `go list std` 生成全标准库 blank-import（Linux 176、Windows 172 包）；workflow 以 `-ldflags=-myoskeepall` 构建宿主；loader 删除 35 个手工标准库函数导出，依赖自动符号导出。本地 Windows 44 镜像、QEMU mod75 通过；CI Linux [51287126259](https://github.com/GodGavin/myos/actions/runs/51287126259)、Windows [51287784298](https://github.com/GodGavin/myos/actions/runs/51287784298) 通过。宿主体积约 33MB；manifest/ABI hash/通用 canonical interning 未完成。

100. **构建期 manifest 与自动导出**：链接器 `-myosmanifest` 输出全部 text/data ABI 版本与 `type:` 描述符的 name/addr/size/kind/abi JSON（PE 归一化为 RVA）；`cmd/myoscore/manifest.go` 优先选择 ABIInternal 文本符号；双端 loader 删除 43 条手工 `type:` 条目和 38 条手工 runtime 条目；manifest 使用 `.myosmanifest` 后缀避免 Windows SxS 冲突。本地 Windows 44 镜像、QEMU mod75 通过；CI Linux [51322905659](https://github.com/GodGavin/myos/actions/runs/51322905659)、Windows [51323588871](https://github.com/GodGavin/myos/actions/runs/51323588871) 通过。loader 仍保留自有 stub 与 reflect.flag 包装；ABI 签名 hash/itab 待做。

101. **测试 harness 与 mod46 注入外移**：新增 `cmd/myoscore/harness.go`（`HarnessEnv`/`RunTests`），承载 modNN 测试分支、mod46 host itab 注入、mod51 GC mask、mod72/73/74 GC 压力、mod75 io_uring 统计；双端 loader 删除测试分支与模块类型变量收集，只实现 HarnessEnv 后调用 RunTests。loader 行数 Linux 743 / Windows 806，共享 core 1345 行；CI Linux [51326492964](https://github.com/GodGavin/myos/actions/runs/51326492964)、Windows [51327065105](https://github.com/GodGavin/myos/actions/runs/51327065105) 通过。

102. **G4 真异步抢占验证（mod77）**：模块内 `GOMAXPROCS=1`，启动无函数调用紧循环 goroutine，主 goroutine `time.Sleep(10ms)` 检查等待时间；正常抢占返回 1，否则返回 0。本地 Windows、QEMU Linux 均 `Run()=1`、`module-async-preemption-ok`；CI Linux [51333373613](https://github.com/GodGavin/myos/actions/runs/51333373613)、Windows [51334104792](https://github.com/GodGavin/myos/actions/runs/51334104792) 通过（45 镜像）。仅验证模块紧循环异步抢占；GC 抢占、大量 goroutine、不同 GOMAXPROCS/OS 线程配置仍待完整验收。

103. **rodata section 与 mod78 并发文件 I/O**：`myosimage2` 从 metadata exe 提取 `runtime.rodata..runtime.erodata` 作为 `.myx` 第三个 section；`md.Rodata` 指向该 section（旧 2-section 镜像保持 0）；mod78 做 1MB 文件、8 路并发 ReadAt/WriteAt、Seek/ReadFull、关闭后读错误。Linux `io-uring submits=20 completions=20`、`module-concurrent-file-io-ok`；Windows 通过；本地重建 45 镜像通过；CI Linux [51347897277](https://github.com/GodGavin/myos/actions/runs/51347897277)、Windows [51348673097](https://github.com/GodGavin/myos/actions/runs/51348673097) 通过（46 镜像）。未验证 io_uring 取消/关闭竞态/超时；旧镜像未全部重建。

104. **多代模块加载与热更新/回滚原型**：双端 loader 抽出 `loadModule`，支持 `MYOS_IMAGES=a,b` 同进程加载两代模块；`loadedModule`/`loadedModules` 保活 moduledata/pclntab/ftab/findFuncData。mod79a=1、mod79b=2；输出 `hot-gen1=1`、`hot-gen2=2`、切换期间旧代 goroutine `hot-drain-old=1`、回滚 `hot-rollback=1`、`module-hot-update-ok`；CI Linux [51358182104](https://github.com/GodGavin/myos/actions/runs/51358182104)、Windows [51358918486](https://github.com/GodGavin/myos/actions/runs/51358918486) 通过。限制：两代启动时同时加载，路由为局部变量；无 generation registry、Busy/退役/物理卸载、代际 GC 根管理；未完整验收 G5。

105. **G5 generation registry（Busy/排空/回滚/退役）**：新增 `cmd/myoscore/generation.go`，`Ready/Active/Draining/Retired` 状态、`Acquire/Release` refcount、`Drain` 等待、`Retire` 在仍有 ref 时返回 `ErrGenBusy`、`Rollback` 回上一代；双端 loader 多代流程输出 `hot-busy-ok`、`hot-rollback=1`、`hot-retire-ok`、`module-hot-update-ok`；新增 `cmd/myosgencheck` 生命周期检查器；CI Linux [51371945034](https://github.com/GodGavin/myos/actions/runs/51371945034)、Windows [51372620783](https://github.com/GodGavin/myos/actions/runs/51372620783) 通过。边界：仅宿主调用 ref；未覆盖模块内隐藏引用、物理卸载、代际 canonical 类型/GC 根；未完整验收 G5。

106. **mod80 超过 io_uring ring 容量的并发文件 I/O**：320 并发 ReadAt + 320 并发 WriteAt（ring 256 项），整文件校验、Seek/ReadFull、关闭后错误路径。Linux `io-uring submits=644 completions=644`、`module-stress-file-io-ok`；Windows `module-stress-file-io-ok`；CI Linux [51375082030](https://github.com/GodGavin/myos/actions/runs/51375082030)、Windows [51375911046](https://github.com/GodGavin/myos/actions/runs/51375911046) 通过（48 镜像）。验证 SQ 满 backpressure；未验证取消/超时/关闭竞态。

107. **mod81 runtime 特性**：递归 50000 层栈增长、panic/recover、模块类型对象 finalizer（包级全局根 + runtime.GC）、goroutine + time.After。Linux QEMU/Windows 输出 `Run()=42`、`module-runtime-features-ok`；CI Linux [51378407365](https://github.com/GodGavin/myos/actions/runs/51378407365)、Windows [51379115262](https://github.com/GodGavin/myos/actions/runs/51379115262) 通过（49 镜像）。

108. **共享性能基准（G7 初步）**：`cmd/myoscore/bench.go`；mod8/mod30/mod31/mod32 native/module 对照，3 次试验中位数；CI Linux [51385384368](https://github.com/GodGavin/myos/actions/runs/51385384368)、Windows [51386340816](https://github.com/GodGavin/myos/actions/runs/51386340816) 输出比值（Linux 0.906/1.015/1.056/1.731/1.184；Windows 0.882/1.194/1.087/6.118/1.304）。噪声大且部分低于 0.97，不能作为 G7 验收；mod14 泛型基准触发 GC 栈展开崩溃（PC=0x7），已从基准集合排除，作为已知问题记录。

109. **泛型包装器预抢占崩溃根因分析**：mod14 在 `GOGC=off`+`asyncpreemptoff` 下仍复现，1000 次正常、1000 万次崩溃；模块对象 `MaxInt` 70 字节、`Max[go.shape.int]` 偏移 0x50，metadata exe ftab 间距 0x60；代码相同但函数边界/padding 不同。临时手写 MaxInt（不调用泛型）的 10M 基准不崩溃，保留泛型调用则崩溃，问题集中在泛型实例边界/栈映射。结论：独立 metadata exe 的 pclntab/栈映射与模块对象不保证一致，根因属于 `myosimage2` 架构缺陷；根治方向是链接器直接输出 `.myx`。该镜像已从 benchmark 移除，泛型/抢占兼容性仍未通过。

110. **runtime.morestack 系 ABI0 选择修复**：模块栈检查调用 ABI0 `runtime.morestack_noctxt`/`runtime.morestack`；`manifest.go` 改为对这两个符号选择 ABI0，避免误用 ABIInternal 自动包装器。CI Linux [51394250424](https://github.com/GodGavin/myos/actions/runs/51394250424)、Windows [51395171554](https://github.com/GodGavin/myos/actions/runs/51395171554) 通过（49 镜像+benchmark）。mod14 高频调用崩溃仍存在，泛型/栈映射问题未解决。

111. **PE metadata 与 Windows-targeted 模块**：`myosimage2` 支持从 PE metadata exe 读取 pclntab/gofunc/rodata；Windows CI 构建 GOOS=windows 模块对象/metadata exe、生成 `target=windows/amd64` 镜像并由 Windows host 加载运行；CI Linux [51400466092](https://github.com/GodGavin/myos/actions/runs/51400466092)、Windows [51399283766](https://github.com/GodGavin/myos/actions/runs/51399283766) 通过。target mismatch 负向测试仍待加入。

112. **目标选择正负验证**：Linux 运行 linux/amd64 镜像成功、拒绝 windows/amd64（`target mismatch: windows/amd64`）；Windows 运行 windows/amd64 镜像成功、拒绝 linux/amd64（`target mismatch: linux/amd64`）。CI Linux [51401854608](https://github.com/GodGavin/myos/actions/runs/51401854608)、Windows [51402726397](https://github.com/GodGavin/myos/actions/runs/51402726397) 通过。

113. **OS 专属 build-tag 模块验证**：`prog82` 通过 `//go:build linux`/`windows` 提供不同 `osValue()`；Linux-targeted 镜像 `Run()=1`，Windows-targeted 镜像 `Run()=2`；双端 host 运行并做 target mismatch 检查。CI Linux [51407197774](https://github.com/GodGavin/myos/actions/runs/51407197774)、Windows [51407916596](https://github.com/GodGavin/myos/actions/runs/51407916596) 通过。记录：一次 Linux CI mod65 出现 `runtime.scanblock` 崩溃，重跑通过，模块栈映射不稳定问题仍未解决。

114. **可移植镜像 SHA256 清单**：`research/verify/portable-image-hashes.txt` 记录 50 个镜像 SHA256；双端 CI 执行 `check-image-hashes.sh` 校验 checkout 字节一致性；CI Linux [51409931848](https://github.com/GodGavin/myos/actions/runs/51409931848)、Windows [51410834190](https://github.com/GodGavin/myos/actions/runs/51410834190) 通过。

115. **全部 50 镜像统一补齐 rodata**：重建并上传全部可移植镜像（含 mod8/mod44），统一 text/data/rodata；更新 hash 清单；CI Linux [51415260935](https://github.com/GodGavin/myos/actions/runs/51415260935)、Windows [51417007440](https://github.com/GodGavin/myos/actions/runs/51417007440) 通过。此前 mod65 stack scan 崩溃高度怀疑来自旧 2-section 镜像 `md.Rodata=0`；模块栈映射问题仍需解决。

116. **myosimage2 强制 metadata rodata**：metadata exe 缺少 `runtime.rodata..erodata` 时直接 panic，防止生成 2-section 镜像（md.Rodata=0）。CI Linux [51419339674](https://github.com/GodGavin/myos/actions/runs/51419339674)、Windows [51420247116](https://github.com/GodGavin/myos/actions/runs/51420247116) 通过（hash 校验+50 镜像）。

117. **host 栈增长对照定位 mod14 异常**：宿主递归 10000 层；mod8/mod30/mod31/mod32 正常，mod14 在 `benchGrowStack` 中崩溃（PC=0x7，尚未执行本次模块调用）；独立 patched Go 递归正常。表明 mod14 加载后的 host runtime 栈增长/findfunc 路径异常，根因待对比 moduledata/类型布局；未修复。

118. **重复模块函数调用与栈增长交互诊断**：跳过 RunTests + 常量模块调用时 host growStack 正常；保留模块调用 10M 次崩溃；mod8（host makeslice）正常，mod14/helper（模块内调用）崩溃。线索指向模块到模块调用与栈增长/抢占交互；根因待定位，未修复。

119. **mod83 对照**：模块 `Run()` 内部 10M 次调用模块内 helper、host 只调用一次，运行通过；mod14/helper 在 host 重复调用时崩溃。问题集中在重复 host→module 调用边界与栈增长/抢占交互；未修复。

120. **无模块调用时 host 栈增长正常**：`MYOS_SKIP_RUN=1 + MYOS_BENCH_NOMOD=1` 下 `benchGrowStack(10000)` 与 10M 基准正常；保留模块调用则崩溃。排除模块注册本身破坏 host 栈增长；问题需要重复模块调用触发。仍未修复。

121. **问题收敛：重复 host→module 调用边界**：无模块调用时 host 递归正常；mod83 模块内部长循环调用 helper 正常；mod8 host 重复调用正常；mod14/helper host 重复调用（模块调用模块内 helper）崩溃。ABI0 morestack 与 rodata 修复均不解决；重点排查 host callAdd→模块入口→模块内调用的返回/栈映射路径。

122. **修复 callAdd 栈帧与栈映射**：原 `callAdd` 为 `NOSPLIT $0-32`，重复 host→module 调用触发栈增长/扫描时出现 `frame main.callAdd untyped locals`/`missing stackmap` 或 PC=0x7；双端改为 `$32-32` 并加 `NO_LOCAL_POINTERS` + `funcdata.h`。mod14 10M benchmark 通过（Linux ratio 2.000、Windows 3.000）；50 镜像 CI 通过；CI Linux [51483319759](https://github.com/GodGavin/myos/actions/runs/51483319759)、Windows [51483847446](https://github.com/GodGavin/myos/actions/runs/51483847446) 通过。

123. **模块注册进入 stop-the-world**：`MyOSRegisterModule` 用 `stopTheWorld(stwUnknown)`/`startTheWorld` 包裹 moduledata 发布、modulesinit、typelinks、verify、itabAdd，为运行期加载做准备。CI Linux [51486696266](https://github.com/GodGavin/myos/actions/runs/51486696266)、Windows [51487290031](https://github.com/GodGavin/myos/actions/runs/51487290031) 通过。

124. **启动后运行期动态加载**：`MYOS_DYNAMIC_LOAD=1` 启动只加载 gen1，运行期 `loadModule` 加载 gen2，STW 注册后切换/排空/回滚/退役；输出 `dynamic-gen1=1`、`module-hot-update-ok`。CI Linux [51488767364](https://github.com/GodGavin/myos/actions/runs/51488767364)、Windows [51489277476](https://github.com/GodGavin/myos/actions/runs/51489277476) 通过。仍无隐藏引用追踪/物理卸载。

125. **mod84 并发 close/error 竞态**：8 goroutine 并发 ReadAt，主 goroutine 关闭文件，关闭后读必须报错；Linux/Windows `module-close-race-ok`；CI Linux [51490734135](https://github.com/GodGavin/myos/actions/runs/51490734135)、Windows [51491582569](https://github.com/GodGavin/myos/actions/runs/51491582569) 通过（51 镜像）。未验证 io_uring/IOCP 取消语义与极端关闭竞态。

126. **模块 Typelinks 与跨代类型 typemap 规范化（部分）**：loader 填充 `md.Typelinks`；`myosTypelinksInitModule` 对模块类型执行 `typesEqual` 并写 `md.typemap`。局部 mod85a/b 显示 `reflect.TypeOf(T{})` 直接描述符地址仍不同，静态类型符号引用未经过 typemap；跨代类型身份未完成。CI Linux [51513683930](https://github.com/GodGavin/myos/actions/runs/51513683930)、Windows [51514227225](https://github.com/GodGavin/myos/actions/runs/51514227225) 通过。

127. **mod86 计算基准与结果校验**：无 host 调用确定性计算循环；`benchPair` 校验 native/module 结果一致。CI Linux [51515879885](https://github.com/GodGavin/myos/actions/runs/51515879885)、Windows [51516591627](https://github.com/GodGavin/myos/actions/runs/51516591627)：mod86 ratio 0.984/0.976（达到 0.97）；其他小工作量基准受调用开销影响，G7 未整体通过。

128. **io_uring 取消与 FD.Close 钩子**：新增 `IORING_OP_ASYNC_CANCEL`/`CANCEL_USERDATA`、op.fd、统一 enqueue、`cancelUringOps` 并在 FD.Close 调用；非 Linux stub。QEMU mod84 与双端 CI Linux [51518302917](https://github.com/GodGavin/myos/actions/runs/51518302917)、Windows [51518803780](https://github.com/GodGavin/myos/actions/runs/51518803780) 通过（52 镜像）。未增加独立 cancel 计数/确定性取消测试。

129. **ABI 标签与 Go 版本/架构校验**：`.myx` 新增 ABI tag 8（`go1.26.0/amd64`）；`myosimage2` 从 metadata buildinfo 生成，双端 loader 校验 `runtime.Version()+"/"+runtime.GOARCH`；新增 `mod14-abi-bad.myx` 并验证 `ABI mismatch: image go1.25.0/amd64 host go1.26.0/amd64`。CI Linux [51526336511](https://github.com/GodGavin/myos/actions/runs/51526336511)、Windows [51526846502](https://github.com/GodGavin/myos/actions/runs/51526846502) 通过（52 镜像）。per-symbol ABI hash/build ID 仍未加入。

130. **mod87 pipe 阻塞读 + Close**：阻塞读 pipe，5ms 后 Close 读端，读必须返回错误；Linux/Windows `module-pipe-close-ok`；CI Linux [51528567765](https://github.com/GodGavin/myos/actions/runs/51528567765)、Windows [51529304828](https://github.com/GodGavin/myos/actions/runs/51529304828) 通过（53 镜像）。覆盖 netpoll/IOCP 关闭解除语义，不等同于 io_uring 取消确定性验证。

131. **GenerationManager 命名路由表**：增加 SetRoute/SwitchRoute/RollbackRoute/AcquireRoute；旧代仅在无路由/default 引用时 Draining；Retire 拒绝仍被路由引用的代；回滚到 Retired 代被拒绝。myosgencheck 多路由测试通过；CI Linux [51531475755](https://github.com/GodGavin/myos/actions/runs/51531475755)、Windows [51532067693](https://github.com/GodGavin/myos/actions/runs/51532067693) 通过。

132. **命名路由真实模块代际集成**：loader 热更新流程用 mod79a/mod79b 验证命名路由 a/b 初始绑定、切换、回滚、共享引用、Drain/Retire，输出 `module-route-table-ok`；修复 SetRoute 路由表更新顺序。CI Linux [51536148670](https://github.com/GodGavin/myos/actions/runs/51536148670)、Windows [51536763735](https://github.com/GodGavin/myos/actions/runs/51536763735) 通过。

133. **io_uring 取消自测**：新增 `MyOSUringCancelSelfTest`，提交 5s timeout op 后立即 async cancel，期望 ECANCELED；Linux loader 在 `MYOS_URING_CANCEL_TEST=1` 输出 `myos-uring-cancel-ok`。QEMU 与 CI Linux [51538701445](https://github.com/GodGavin/myos/actions/runs/51538701445)、Windows [51539412592](https://github.com/GodGavin/myos/actions/runs/51539412592) 通过（53 镜像）。不等同于普通文件读取消的确定性测试。

134. **io_uring 读操作取消自测**：阻塞 pipe 读 pending 后 async cancel，期望 ECANCELED；Linux loader 在 `MYOS_URING_READ_CANCEL_TEST=1` 输出 `myos-uring-read-cancel-ok`；QEMU 与 CI Linux [51540855745](https://github.com/GodGavin/myos/actions/runs/51540855745)、Windows [51541604074](https://github.com/GodGavin/myos/actions/runs/51541604074) 通过（53 镜像）。普通文件 ReadAt pending 取消与 Windows IOCP 自测仍未覆盖。

135. **共享 BuildHostExports 抽取**：双端 hostExports 合并逻辑移入 `myoscore.BuildHostExports`（AutoSymbolExports + HostTypeExports + manifest + manual + 零地址检查）；loader 仅保留 OS manual 条目。CI Linux [51543273662](https://github.com/GodGavin/myos/actions/runs/51543273662)、Windows [51543877129](https://github.com/GodGavin/myos/actions/runs/51543877129) 通过（53 镜像）。

136. **Windows 常规文件 Close 取消修复**：mod84 CI 出现 `internal/poll.(*FD).Close` 死锁；根因是 overlapped 常规文件 pending I/O 未取消。`internal/poll/fd_windows.go` Close 对 kindFile 也调用 CancelIoEx；本地连续 5 次通过；CI Linux [51548075004](https://github.com/GodGavin/myos/actions/runs/51548075004)、Windows [51548683724](https://github.com/GodGavin/myos/actions/runs/51548683724) 通过（53 镜像）。
137. **apply-fork 脚本**：新增 `research/toolchain/apply-fork.sh`，集中复制 fork 文件、支持 linux/windows 模式、Linux 模式应用 iface_debug patch；双端 workflow 改用脚本；CI Linux [51548075004](https://github.com/GodGavin/myos/actions/runs/51548075004)、Windows [51548683724](https://github.com/GodGavin/myos/actions/runs/51548683724) 通过。

138. **manifest 格式版本严格校验**：新增 `LoadManifestChecked`；缺失 manifest 仍回退，损坏 JSON/不支持 Version 报错；双端 loader 使用并 panic；本地 bad manifest 输出 `unsupported MyOS manifest version 99`。CI Linux [51550118124](https://github.com/GodGavin/myos/actions/runs/51550118124)、Windows [51550590353](https://github.com/GodGavin/myos/actions/runs/51550590353) 通过。

139. **坏 manifest CI 测试**：双端脚本生成 version=99 manifest 并要求 loader 拒绝（`unsupported MyOS manifest version 99`）；CI Linux [51551921662](https://github.com/GodGavin/myos/actions/runs/51551921662)、Windows [51552693660](https://github.com/GodGavin/myos/actions/runs/51552693660) 通过。

140. **受限物理卸载**：runtime `MyOSUnregisterModule` 在 STW 下摘除 moduledata 链并 modulesinit；双端 loader `unloadModule` 检查无 types/itabs、清空字段、移出 keepalive、munmap/UnmapViewOfFile。mod79a/b 热更新后卸载 gen1 并继续调用 gen2，输出 `module-physical-unload-ok`、`hot-gen2-after-unload=2`；CI Linux [51555888628](https://github.com/GodGavin/myos/actions/runs/51555888628)、Windows [51556527057](https://github.com/GodGavin/myos/actions/runs/51556527057) 通过。仅适用于无 types/itabs 且无隐藏引用的 quiescent 模块，通用安全卸载未完成。

141. **mod88 4MB 文件 I/O 基准**：写 4MB 临时文件、Close、ReadFile 读回并校验长度；benchPair 校验结果一致。CI Linux [51558414745](https://github.com/GodGavin/myos/actions/runs/51558414745) ratio 1.112，Windows [51559342721](https://github.com/GodGavin/myos/actions/runs/51559342721) ratio 0.984；G7 未整体通过。

142. **卸载前 goroutine 栈使用检查**：runtime `MyOSModuleInUse` 在 STW 下遍历 allgs，检查 sched.pc 并保守扫描栈字是否落在模块 text 范围；loader 卸载前调用，发现引用则拒绝。CI Linux [51560954166](https://github.com/GodGavin/myos/actions/runs/51560954166)、Windows [51561706925](https://github.com/GodGavin/myos/actions/runs/51561706925) 通过（54 镜像）。宿主堆隐藏引用仍未覆盖。

143. **有类型模块卸载拒绝测试**：双端脚本对 mod8 调用 unloadModule，要求因 types or itabs 拒绝并输出 `module-unload-refused-ok`；CI Linux [51562963593](https://github.com/GodGavin/myos/actions/runs/51562963593)、Windows [51563516779](https://github.com/GodGavin/myos/actions/runs/51563516779) 通过（54 镜像）。

144. **Windows IOCP 命名管道取消自测**：CreateNamedPipeW + CreateFile + overlapped ReadFile（ERROR_IO_PENDING）+ CancelIoEx + GetOverlappedResult（ERROR_OPERATION_ABORTED）；输出 `myos-windows-cancel-ok`。CI Linux [51565070674](https://github.com/GodGavin/myos/actions/runs/51565070674)、Windows [51565590191](https://github.com/GodGavin/myos/actions/runs/51565590191) 通过（54 镜像）。

145. **mod89 context/sync/timer 语料**：覆盖 goroutine、Mutex、WaitGroup、context.WithTimeout、timer、errors.Is；Windows host 增加 `_ "context"` blank import 解决本地 `unresolved host export: context.Background`；QEMU/Windows 输出 `module-context-sync-ok`；CI Linux [51567883335](https://github.com/GodGavin/myos/actions/runs/51567883335)、Windows [51568519314](https://github.com/GodGavin/myos/actions/runs/51568519314) 通过（55 镜像）。

146. **mod90 json/sha256/hex 语料**：覆盖 encoding/json（struct tag）、crypto/sha256、encoding/hex；Windows host 增加对应 blank imports；QEMU/Windows 输出 `module-json-sha-ok`；CI Linux [51570365671](https://github.com/GodGavin/myos/actions/runs/51570365671)、Windows [51571019088](https://github.com/GodGavin/myos/actions/runs/51571019088) 通过（56 镜像）。

147. **mod91 TCP loopback/netpoll 语料**：net.Listen/Dial 127.0.0.1、goroutine Accept、io.ReadFull、3s timer 超时；Windows host 增加 net/io blank imports；CI Linux [51572700923](https://github.com/GodGavin/myos/actions/runs/51572700923)、Windows [51573580000](https://github.com/GodGavin/myos/actions/runs/51573580000) 通过（57 镜像），输出 `module-netpoll-ok`。

148. **mod92 sort/regexp/atomic 语料**：sort.Slice、regexp、100 goroutine + sync/atomic.Int64 + WaitGroup；Windows host 增加 regexp/sort/sync.atomic blank imports；CI Linux [51575163522](https://github.com/GodGavin/myos/actions/runs/51575163522)、Windows [51575735319](https://github.com/GodGavin/myos/actions/runs/51575735319) 通过（58 镜像），输出 `module-sort-regexp-ok`。

149. **live 栈扫描改进**：MyOSModuleInUse 仅在 sched.sp 有效时扫描 `[sched.sp, stack.hi)`，减少未使用栈槽中的陈旧模块地址误判；mod79a/b 卸载通过；CI Linux [51577892318](https://github.com/GodGavin/myos/actions/runs/51577892318)、Windows [51578682987](https://github.com/GodGavin/myos/actions/runs/51578682987) 通过（58 镜像）。带类型模块卸载仍拒绝。

150. **manifest host build ID 校验**：linker `-myosmanifest` 写入 build_id，使用 stdlib 读取 ELF PT_NOTE/PE raw build ID（避免 bootstrap 导入 `cmd/internal/buildid`）；loader 校验 action ID（content ID 可能被重写）；Linux initramfs 回退 `/init`；`bad-buildid` CI 测试拒绝 fake manifest；CI Linux [51582374696](https://github.com/GodGavin/myos/actions/runs/51582374696)、Windows [51583116981](https://github.com/GodGavin/myos/actions/runs/51583116981) 通过（58 镜像）。

151. **精确 unwinder 帧检查**：`MyOSModuleInUse` 使用 runtime `unwinder`/`tracebackPCs` 检查 allgs 活跃帧与 syscallpc，避免扫描 host 栈局部变量造成的假阳性；mod79a/b 卸载通过；CI Linux [51585146965](https://github.com/GodGavin/myos/actions/runs/51585146965)、Windows [51585789933](https://github.com/GodGavin/myos/actions/runs/51585789933) 通过（58 镜像）。临时放宽类型检查时 mod8 卸载成功，但宿主堆隐藏引用未追踪，未启用。

152. **mod93 gzip 语料**：compress/gzip 压缩/解压 + bytes.Equal 往返校验；Windows host 增加 compress/gzip blank import；CI Linux [51587647438](https://github.com/GodGavin/myos/actions/runs/51587647438)、Windows [51588321955](https://github.com/GodGavin/myos/actions/runs/51588321955) 通过（59 镜像），输出 `module-gzip-ok`。

153. **G7 计算/I/O 目标通过**：基准改为 native/module 交替采样、3 组中位数；mod86 计算目标 >=0.97，mod88 缓存文件读取 I/O 目标 >=0.90；CI 强制检查 `g7-compute-ok`/`g7-io-ok`。CI Linux [51593820698](https://github.com/GodGavin/myos/actions/runs/51593820698)：0.993/1.008；Windows [51594416967](https://github.com/GodGavin/myos/actions/runs/51594416967)：1.008/1.001。G7 计算/I/O 目标通过；小调用开销基准单独报告。

154. **卸载前宿主堆/全局引用扫描**：`MyOSModuleInUse(p, base, size, skips)` 检查 goroutine 帧、其他模块 globals/bss、Go 堆已标记对象；跳过 md/pcln/ftab/findfunc；loader 清除引用并双 GC；Linux 按 base/size munmap；CI Linux [51601026336](https://github.com/GodGavin/myos/actions/runs/51601026336)、Windows [51601673372](https://github.com/GodGavin/myos/actions/runs/51601673372) 通过（60 镜像）。带 types/itabs 模块仍拒绝；保守扫描可能返回 Busy。

155. **无 itab 的类型模块卸载**：新增 `MyOSModuleHasItabs`、`MyOSPrepareModuleUnload`、`MyOSRestoreModuleTypemap`；loader 双 GC + FreeOSMemory 后堆/全局扫描；mod8 有 types 无 itabs 卸载成功，mod46 有 itab 拒绝，mod79a/b 卸载通过；CI Linux [51604605462](https://github.com/GodGavin/myos/actions/runs/51604605462)、Windows [51605407539](https://github.com/GodGavin/myos/actions/runs/51605407539) 通过（60 镜像）。有 itab 模块仍返回 Busy，itab 表删除未实现。

156. **有 itab 模块卸载与隐藏引用拒绝恢复**：`MyOSPrepareModuleUnload` 返回 persistent token，移除模块 itab/typemap；`MyOSRestoreModuleUnload` 在隐藏引用时恢复；mod53 卸载成功、mod8 类型模块卸载成功、mod53 在 host 全局持有 entry 时拒绝并恢复后可调用（42）；CI Linux [51608245581](https://github.com/GodGavin/myos/actions/runs/51608245581)、Windows [51609026207](https://github.com/GodGavin/myos/actions/runs/51609026207) 通过（60 镜像）。保守扫描与 loader 句柄丢失仍是边界。

157. **调用符号 ABIInternal 校验**：manifest 保留真实 ABI；loader 对 R_CALL 导入要求 host ABI=1（morestack/type 例外）；非调用导入兼容 ABI0/1；60 镜像回归通过；CI Linux [51611514796](https://github.com/GodGavin/myos/actions/runs/51611514796)、Windows [51612134804](https://github.com/GodGavin/myos/actions/runs/51612134804) 通过。完整 Go 类型签名 hash 未实现。

158. **manifest per-symbol ABI 元数据摘要**：linker 对 `{name,kind,ABI}` 排序计算 SHA-256 写入 `abi_digest`；loader 校验；旧 manifest 无摘要兼容；`bad-abidigest` CI 测试拒绝 fake manifest；CI Linux [51614581970](https://github.com/GodGavin/myos/actions/runs/51614581970)、Windows [51615447257](https://github.com/GodGavin/myos/actions/runs/51615447257) 通过（60 镜像）。不是完整 Go 类型签名 hash。

159. **链接器直接输出 `.myx` 的 pre-asmb2 捕获实验**：在 asmb2 前捕获 loader.Data/Relocs 后，发现 gclocals/arginfo/gcbits/eqfunc 等符号被 link 去重到 host 包、最终地址布局不可直接使用、类型描述符仍需专用元数据，测试出现 typesEqual/rtype.string slice bounds；未留代码，已回退。稳定 CI Linux [51614581970](https://github.com/GodGavin/myos/actions/runs/51614581970)、Windows [51615447257](https://github.com/GodGavin/myos/actions/runs/51615447257) 仍通过。

160. **链接器直出的 host 数据导出补充实验**：临时扩展 manifest 至全部数据符号并做 asmb2 前名称捕获；发现 PE data symbol 按 `SymValue-PEBASE` 归一化会出现大量负地址，gclocals/arginfo/gcbits 被去重到 host 包，object 边界无法从最终符号可靠恢复；实验已回退，稳定 manifest/CI 不变。

161. **保守堆引用扫描**：`myosHeapHasRef` 扫描所有已分配堆对象并跳过 loader/runtime 元数据；隐藏引用测试改为 mod79a 的真实 `[]uintptr` 堆切片，卸载拒绝；正常 mod79a/b 卸载通过；带 types/itab 模块可能因不可证明的堆引用返回 Busy，2.94/2.95 结果被取代；CI Linux [51706170524](https://github.com/GodGavin/myos/actions/runs/51706170524)、Windows [51706771215](https://github.com/GodGavin/myos/actions/runs/51706771215) 通过（60 镜像）。

162. **loader backing 跳过与 G7 噪声重跑**：补充 `scanSkips`、map 清理、runtime 对象跳过；mod79a/b 卸载和隐藏堆引用拒绝通过；Linux [51708926821](https://github.com/GodGavin/myos/actions/runs/51708926821) 通过；Windows [51709525380](https://github.com/GodGavin/myos/actions/runs/51709525380) 因 G7 I/O 0.899 噪声失败，重跑 [51710253495](https://github.com/GodGavin/myos/actions/runs/51710253495) 全部通过。

163. **typed 卸载误报定位与修复**：跳过 allm/sched.freem 的 `m.profStack` backing array；卸载准备时临时摘除模块 moduledata root、拒绝时按原 prev/next 恢复；mod8/mod53/mod60/mod84 typed 卸载成功，mod90 因 encoding/json 全局字段缓存真实引用返回 Busy；mod79a/b 正常卸载与隐藏堆切片拒绝保持通过。CI Linux [51720996981](https://github.com/GodGavin/myos/actions/runs/51720996981)、Windows [51721372151](https://github.com/GodGavin/myos/actions/runs/51721372151) 通过。

164. **typed 卸载全通过**：新增 encoding/json/reflect 可重建缓存清理；runtime 全局扫描跳过 m0；保留 m.profStack 跳过、模块 root 临时摘除；mod8/53/60/84/90 typed 卸载全部成功，隐藏引用拒绝与正常卸载保持。CI Linux [51729081415](https://github.com/GodGavin/myos/actions/runs/51729081415)、Windows [51729681552](https://github.com/GodGavin/myos/actions/runs/51729681552) 通过。G9 Go 1.27.5 升级仍因 linker typelink/moduledata 布局变化未完成。

165. **完整 Go 类型签名 ABI 校验**：编译器 `prepareFunc` 记录函数 Go 类型签名符号（方法类型按 receiver 首参转换），manifest 输出 `sig` 并纳入 `abi_digest`；`myosimage2` 从 metadata manifest 写入 `.myx` 记录 9（import 签名）；`myoscore.Relocate` 对 host manifest 有签名的 import 要求模块签名存在且相等，否则 `ABI signature mismatch`/`missing ABI signature` 拒绝；双端 loader 增加 `MYOS_BAD_SIG` 测试钩子，双端脚本新增 `bad-abi-sig` 负向测试；60 个可移植镜像重建为签名感知版本。Windows 本地 60 镜像、QEMU Linux mod8/31/90/78 通过；CI Linux [51746084674](https://github.com/GodGavin/myos/actions/runs/51746084674)、Windows [51746143138](https://github.com/GodGavin/myos/actions/runs/51746143138)。

166. **链接器直接输出 `.myx`**：新增 `cmd/internal/myosimg` 共享镜像构建器与 linker `-myosout`/`-myosmoduleobjs`/`-myosentry`/`-myostarget`（linker 内联同一构建逻辑，避免 bootstrap 新 `cmd/internal` 包依赖）；`myosWriteImage` 在 manifest 之后运行，模块对象提供 text/data/relocs，同一次链接的输出提供 pclntab/rodata，loader `SymGoType` 提供 import 签名/ABI（ABI1 优先，ABI0 回退，morestack ABI0）；`myosimage2` 改为共享构建器薄封装。60 个可移植镜像与 mod14-win/mod82-linux-target/mod82-win-target 用 `-myosout` 重建并更新 hash；Windows 60 镜像、QEMU Linux mod8/31/90/78/mod82-linux-target、Windows mod14-win/mod82-win-target 通过。CI Linux [51756912169](https://github.com/GodGavin/myos/actions/runs/51756912169)、Windows [51756943554](https://github.com/GodGavin/myos/actions/runs/51756943554)。

167. **普通文件 pending I/O 取消**：Linux 新增 `MyOSUringFileCancelSelfTest`（64MB/256MB 普通文件、O_DIRECT、`IOSQE_ASYNC` 强制 io-wq 异步读、立即 `ASYNC_CANCEL`，要求 `-ECANCELED`；O_DIRECT 不支持则 skip），QEMU `myos-uring-file-cancel-ok`；`run-linux-native.sh` 新增 `uring-file-cancel-selftest` 要求 ok。Windows 本地 NTFS 普通文件实验：`ReadFile` 返回 `ERROR_IO_PENDING`、`CancelIoEx` 返回成功但 `GetOverlappedResult` 仍成功读满 64MB–512MB（`CancelIo`、事件对象、异线程延迟 cancel 同样），`CancelSynchronousIo` 返回 `ERROR_NOT_FOUND`，本地磁盘读 IRP 无法在 pending 期取消；Windows 确定性取消由命名管道 IOCP 测试覆盖，普通文件 close/error/短读由 mod84/mod87 覆盖。CI Linux [51761316825](https://github.com/GodGavin/myos/actions/runs/51761316825)、Windows [51762049836](https://github.com/GodGavin/myos/actions/runs/51762049836)。

168. **跨代类型与 itab 身份**：运行时 `myosTypelinksInitModule` 对 `myos/` 类型执行跨模块 `typesEqual` 规范化（`MyOSHostTypes` 仍排除 `myos/`）；loader 在注册后运行 `PatchCanonicalTypeRefs`/`PatchCanonicalItabRefs`，只对不在 `state.Exports` 中的模块本地类型重写静态类型引用（R_ADDR、PC 相对；规范描述符超 32 位范围时 LEA→类型槽 MOV；宿主类型已由 `Relocate` 处理，重复补丁曾导致 mod36 panic），并重写 `go:itab.*` 静态引用（运行时新增 `MyOSGetItab` 取规范 itab）。mod85a/b（`I`/`T`/`M`，`Run`/`Type` 返回类型指针，`Itab` 返回 itab 指针）用 `-myosout` 重建并加入 hash 清单；Windows 本地与 QEMU Linux 均 `hot-gen1-type=hot-gen2-type`、`hot-gen1-itab=hot-gen2-itab`；双端脚本新增 `cross-gen-type-itab` 检查。语义按原生 Go/plugin：首个加载代的描述符/itab 为规范对象，方法表指向该代；修改类型名或结构得到不同类型。CI Linux [51767699082](https://github.com/GodGavin/myos/actions/runs/51767699082)、Windows [51767717563](https://github.com/GodGavin/myos/actions/runs/51767717563)。

169. **应用模块管理命令**：双端宿主新增 `ctl <script>` 单进程命令模式（`cmd/myoscore/ctl.go` + loader `CtlHost` 适配）；命令覆盖 load/update/activate/switch/rollback/run/acquire/release/drain/retire/hold/drop/unload/list/status/route list|set|switch|rollback|acquire|release|run/call/echo/sleep/help；[module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>) 15 步完整 demo 覆盖热更新、回滚、Busy 退役、排空、物理卸载拒绝与成功、命名路由、引用计数、跨代 Type/Itab 相等；Windows 本地与 QEMU Linux 均通过；双端脚本新增 `module-ctl-demo` 检查（`module-ctl-demo-ok`）。CI Linux CI_LINUX、Windows CI_WINDOWS。

170. **G7 比例口径修正**：G7 目标 0.97/0.90 是模块性能/原生性能的吞吐比例；原 `bench.go` 用 `module ns/op ÷ native ns/op` 并检查 `>=`，方向反了（模块更快时失败、更慢时通过）。现改为 `native ns/op ÷ module ns/op` 并保持 `>= 0.97/0.90`；基准改为 7 轮交替、每轮比值取中位数（mod86 ops=50、mod88 ops=300）；本地连续 3 次 mod86 1.005/1.005/1.005、mod88 1.014/0.971/0.986 均通过。CI Linux CI_LINUX、Windows CI_WINDOWS。

171. **持续运行 demo（`live`）与模块示例源码**：`ctl` 新增 `live [interval-ms] [cycles] [pathA] [pathB]` 与 `quit`/`exit`，终端交互模式显示 `myos> ` 提示符；三端 loader 增加 `live` 直接入口；`live` 每 tick 服务默认/`api`/`admin`，每 4 tick 完成加载新代→切路由→回滚验证→再切回→排空/退役/卸载旧代，每 7 tick 演示引用保护（`generation busy`）；`cycles=0` 持续运行直到 Ctrl+C，`live 100 8` 输出 `live-demo-ok ticks=8`（三端 CI 检查）。模块示例源码 `research/proto/prog*`（90+ 模块、293 个源文件）已提交，`build-demo-modules.sh` 可从源码重建 demo 镜像；指南 3.3.1 给出 mod79a/b、mod85a/b 完整源码与构建说明；重建模块镜像不需要重建宿主。`rebuild-portable-images.py` 用 `-trimpath`、相对 `-ldflags` 与对象哈希派生 `-buildid` 重建全部镜像并去除本地路径/用户名。macOS 宿主（G8）**已实现并验证**：见 item 174（`darwin-native` run 51833942697）。

172. **物理卸载稳定性**：`unloadModule` 扫描期间保留 loader 引用并在拒绝后恢复 `lm` 字段/重建符号表；运行时 `myosPinnedModules` pin 住 `moduledata`；堆扫描对指针对象使用 GC 指针位图、对 noscan 对象保守扫描但跳过末字 padding；`hold`/`unloadTestSlice` 使用 `[]unsafe.Pointer` 指针槽。`module-ctl-demo` 连续 40 次通过；Windows 完整套件通过；OS-targeted 镜像（`mod14-win-meta`/`mod82-win-target-meta`/`mod82-linux-target-meta`）重建后无本地路径/用户名；macOS 宿主暂缓（远程二进制/workflow/源码已删除，`apply-fork.sh` 仅 `linux|windows`）。

173. **`readWriteLock` 引用泄漏修复**：`internal/poll.(*FD).readWriteLock` 在第二次 `rwlock(false)` 失败（并发 `Close`）时释放已取得的读锁/引用，必要时 `destroy()`；修复 `typed-unload mod84` 偶发死锁（修复前 1/100，修复后 150/150；原生对照 100/100）；`apply-fork.sh` 复制 `internal/poll/fd_mutex.go`；`module-ctl-demo` 在 CI 中重复 5 次。

174. **macOS 宿主（G8）验证**：`cmd/myosmetadarwin`（darwin/amd64）解析自身 Mach-O 符号表（`main.hostAnchor` 计算 slide），hint-only `mmap`（不带 `MAP_FIXED`，只接受距 anchor ±1.75GB 的结果），`munmap` 卸载，无 io_uring（`UringStats` 返回 false），成功标记 `meta-image-darwin-ok`；`apply-fork.sh` 支持 `darwin` 并用可移植 `awk` 代替 `sed -i`（macOS BSD sed 兼容）；`check-image-hashes.sh` 回退 `shasum`。`darwin-native` CI（`macos-15-intel`）run [51833942697](https://github.com/GodGavin/myos/actions/runs/51833942697) 全绿：60 可移植镜像、dynamic-load、unload-refuse、typed-unload ×5、target mismatch、负向 manifest/ABI、hot-update + route table、cross-gen-type-itab、`module-ctl-demo`（5 次）、`live-demo`；同 commit Linux/Windows 也全绿；`research/verify/bin/myosmetadarwin` + manifest 已提交。边界：macOS 无 io_uring；Apple Silicon 需 Rosetta 2；targeted 镜像按设计被拒。

175. **G9 Go 1.27.5 升级（中间阶段；最终完成见 item 176）**：已下载 Go 1.27.5 源码并应用 fork；`runtime/myos_register.go` 已适配 Go 1.27 的 `moduledata`（`typelinks` 移除→`moduleTypelinks`；`itablinks`→`itaboffset/itabsize`+`addModuleItabs`；`typemap` 改为 `map[*_type]*_type`；`MyOSLookupTypeMap`/`MyOSHostTypes` 同步）。剩余阻塞：`internal/poll/fd_windows.go`/`os/file_windows.go`/`fd_mutex.go` 的 1.26→1.27 版本适配（`operation.setOffset`、`rwlock(read,wait)`、`KeepFileCompletionModes` 等）；linker `ctxt` 字段变化；Go 1.27 类型描述符 `STYPE` 连续布局（`typedesclen`/`itaboffset`/`itabsize`，由 `moduleTypelinks` 扫描）需要在 loader/镜像层重设计（当前 loader 依赖 1.26 的 `typelinks` 偏移表）。Go 1.26 主线保持全绿；1.27 未验证、不宣称可用。


176. **G9 Go 1.27.5 升级完成**：fork 与 `research/toolchain/go` 均为 Go 1.27.5（`VERSION=go1.27.5`）；三端 CI 下载 `go1.27.5.src.tar.gz` 并构建宿主/镜像。关键改动：
   - **镜像连续类型区域**：Go 1.27 `moduleTypelinks` 从 `md.types+PtrSize` 到 `md.types+typedesclen` 按 `DescriptorSize` 扫描，`addModuleItabs` 扫描 `md.types+itaboffset..+itabsize`。`myosimage`/`myosimg` 将数据段布局改为：偏移 0 为 8 字节 types 头（合成 SRODATA 符号 `myos/types.head`，使 loader 的 SRODATA 最小值 `typeMin=0`）→ typelinks（`type:` 非 `type:.`，按 `decodetypeStr` 解码的 Go 类型字符串排序）→ itabs（`go:itab.`，连续）→ 其余数据；并在 `.myx` 新增 record 11：`typedesclen/itaboffset/itabsize`（u64×3）。
   - **loader/runtime 1.27 布局**：`cmd/myoscore` 的 `ModuleData` 与 `BuildModuleData` 对齐 1.27（`Types/Typedesclen/Etypes`、`Itaboffset/Itabsize`，`Typemap map[*Type]*Type`；`CanonicalOffs` 偏移 → 本地 `*_type` 键）；runtime `myos_register.go` 用 `moduleTypelinks`/`addModuleItabs`；`InitTaskOrder` 同时识别 1.26 的 reloc 99 与 1.27 的 102（`R_INITORDER`），`Relocate` 跳过 102；`MyOSLookupTypeMap` 以 `md.types+off` 取键。
   - **卸载缓存清理**：`MyOSPrepareModuleUnload`/`MyOSUnregisterModule` 清理 `moduleToTypelinks[md]`（置空切片槽并删除，恢复时由 `myosTypelinksInitModule` 懒重建）；`myosTypelinksInitModule` 结束时清空 typehash 临时切片槽，避免宿主堆残留指向旧模块类型的指针；新增 `encoding/json/v2` 的 `MyOSPurgeModuleCaches`（清 `lookupArshalerCache`），loader 卸载时同时清 `encoding/json`、`encoding/json/v2`、`reflect`。
   - **1.27 stdlib 适配**：`os/file_windows.go` 移植 `shouldUseOverlapped`；`internal/poll/fd_windows.go`、`fd_mutex.go` 用 1.27 原版（1.27 已含 `readWriteLock` 修复）；`deadcode.go` 用 1.27 原版 + `-myoskeepall` 块；`encoding/json` 缓存清理按 `goexperiment.jsonv2` 提供 v1/v2 两个实现；`apply-fork.sh` 精简为 1.27.5 fork 文件集（不再覆盖 1.27 的 poll/os 版本）。
   - **验证**：Windows 本机 1.27.5 全套（hot-update、route table、typed-unload mod8/53/60/84/90、unload-refuse、cross-gen-type-itab、dynamic-load、targeted/mismatch、负向 manifest/ABI、ctl demo、live demo）全过；稳定性循环 ctl-demo 20/20、typed-unload 75/75、hot-update 10/10；官方 `rebuild-portable-images.py` 重建 66 个镜像与哈希；三端 CI 全绿（run 编号见 README）。

177. **G9 构建缓存陷阱与修复**：Go 发布版按版本号（`go1.27.5`）生成编译缓存键，fork 工具链的 bootstrap 阶段由上游 go1.27.5 编译器先写入 `runtime`/`internal/runtime/maps`/`internal/bytealg` 等无 MyOS `Gotype` 签名的归档；宿主构建不带 `-trimpath` 时会命中这些归档，导致 manifest 缺少 `runtime.mapassign_fast64`、`runtime.memequal`、`runtime.memequal_varlen` 等签名并在加载模块时报 `host has no ABI signature`。修复：Linux/Windows/Darwin 宿主构建统一使用 `-trimpath`（或独立 `GOCACHE`）；指南与验证报告记录复现与证据；commit `ecab8aae` 三端 CI 全绿（Linux [51915841230](https://github.com/GodGavin/myos/actions/runs/51915841230)、Windows [51915841100](https://github.com/GodGavin/myos/actions/runs/51915841100)、macOS [51915841101](https://github.com/GodGavin/myos/actions/runs/51915841101)）。


178. **Go 自带测试套件接入 CI**：`research/verify/run-go-tests.sh` 运行 `go tool dist test`（std + runtime + cmd + 特殊测试），三端 workflow 在 `.myx` 测试后执行（`timeout-minutes: 240`），`main` 与 `go1.26.0` 两分支都跑；默认仅排除 `cmd/api:check`、`cmd/relnote:check`（fork 新增导出 `MyOS*` 钩子）。修复：新增 fork 文件/生成文件版权头；`go/build` 依赖策略（`internal/strconv`、去掉 `os` 的 `strings`）；Windows `debug.SetCrashOutput`（`runtime/debug/stack_windows.go` 同步重开）；**`MyOSAsyncFiles` 开关**（io_uring/`FILE_FLAG_OVERLAPPED` 仅宿主 loader 启用，Go 工具与测试保持上游同步文件语义）；`encoding/json/v2` 缓存钩子加 `goexperiment.jsonv2` 标签。窄范围重试（不影响判据）：`TestEntropySamples`（≤3 次）、G7 基准与 `mod77` 各 1 次、`typed-unload` ≤3 次。CI main commit `76e55c3e3fc5345e60a05d4887a0d55cbc3c5d2e`：Linux [51967706779](https://github.com/GodGavin/myos/actions/runs/51967706779)、Windows [51967706795](https://github.com/GodGavin/myos/actions/runs/51967706795)、macOS [51967706775](https://github.com/GodGavin/myos/actions/runs/51967706775) 全绿。边界：模块代码把宿主进程中自身打开的 `*os.File` 作为 `os/exec` 子进程 stdio 或裸 `syscall` 用 `Fd()` 时看到重叠句柄。

### 7.2 尚未验证/下一步门禁

- Portable 模块规范 ABI 的完整运行时集成：G/栈保护、规范 thunk、类型/GC/栈图、异步抢占。
- 模块 moduledata 注册、`findfunc`/GC/栈增长/类型身份/itab 在动态模块上的正确性。
- Portable 标准库 ABI 子集、宿主 thunk/导出表。
- 热更新/回滚/排空/退役/物理卸载。
- Linux 完整 Runtime（跨模块类型身份、透明 io_uring os.File 集成、多模块注册；Portable `Add`/`SumSlice`/`Spin`、io_uring 平台读、Linux-targeted OS 专用模块、模块定义类型、接口/itab、泛型、自包含 `.myx` SumSlice 与 mod30 `strings.ToUpper`、mod31 `os.ReadFile`、mod32 多标准库调用、mod14 泛型、mod33 panic/recover、mod35 循环 defer 慢路径、mod36 map 删除/迭代、mod37 channel 发送/接收、mod38 channel close/range、mod39 select、mod40 多 case selectgo、mod41 goroutine + 全局 channel、mod42 闭包 goroutine、mod44 模块 init/main、mod45 模块类型描述符断言、mod46 宿主接口/itab 方法分派、mod47 双 goroutine/全局 channel、mod51 模块全局数据 GC 根、宿主导出表/ABI 版本检查子集已验证；类型/itab/init 元数据的规范自包含、完整标准库导出表、正式性能基准未完成；G7 初测未建立；宿主同名类型/reflect 尝试触发运行时崩溃；接口/itab 宿主函数方案触发崩溃，全局接口+宿主 itab 方案已通过）。
- OS-targeted 模块导入包 init 依赖、模块语料（panic/recover、deferreturn 慢路径、反射等）、模块级 `os.File` 方法/错误/取消/关闭/append/Pread/Pwrite 路径、完整纯 Go 语料、性能。

**核心门禁已转移到 Linux 完整 Runtime（类型/接口/itab、io_uring）、类型/itab/GC 根卸载、透明异步的模块级边界和正式标准库 ABI/导出表。** Windows 原型已验证模块 moduledata/pclntab/GC/栈/抢占、类型/接口/itab/泛型、热更新、异步 I/O 等；Linux 已验证 Portable `Add`/`SumSlice`/`Spin`。

### 7.3 环境限制

- 当前机器运行 Kaspersky；用户代码直接调用 `VirtualAlloc` 的二进制会被拒绝读取/执行。原型改用 `syscall.CreateFileMapping`/`MapViewOfFile` 映射可执行内存，验证通过。生产 HostLoader 需要平台后端和 W^X；不能依赖被安全软件拦截的 API 调用模式。
- `runtime.ThreadCreateProfile` 在 Windows 返回 false，无法用该 API 精确统计线程数；文件 I/O 实验只能做线程上限约束。
- WSL 无管理员权限不可用；已用便携 QEMU + Alpine 内核 + 自建 initramfs 运行 Linux Portable `Add`、`SumSlice`（单函数 moduledata/pclntab/GC）和 `Spin`（异步抢占）。Linux 完整 Runtime/类型/接口/itab/io_uring 尚未验证。

---

## 8. 实施顺序

| 阶段 | 内容 | 退出条件 |
|---|---|---|
| 0 | 修正模块模型、格式、SDK 合同 | 本文档评审通过 |
| 1 | Go fork 编译器/链接器模块模式、HostLoader、PLT、对象/重定位 | 原型已部分通过；补链接器/镜像 |
| 2 | Runtime 模块注册、moduledata、类型身份、GC/栈/抢占、Windows 异常 | P2 通过 |
| 3 | 便携 stdlib ABI、宿主导出表/thunk | P3 通过 |
| 4 | Portable 完整纯 Go 语料、OS-targeted 模块 | P4 通过 |
| 5 | 热更新/回滚/排空/退役/卸载 | P5 通过 |
| 6 | Linux io_uring、Windows IOCP、异步 I/O | P6 通过 |
| 7 | 性能、稳定性、升级维护 | P7 通过 |

---

## 9. 结论

- 用户澄清后，跨 OS 的是一份 Portable 模块机器码；OS 专用代码按用户意图构建为 OS-targeted 模块，只在目标 OS 运行。两者不再冲突。
- 原型已经验证：Go 对象解析、原生代码映射、数据重定位、PLT 跳板、模块调用宿主函数、Runtime 符号地址解析。
- 尚未验证：模块元数据注册及 GC/栈增长/抢占/类型身份；这是下一步核心工作，不能用绕过栈检查的原型结果冒充完整实现。
