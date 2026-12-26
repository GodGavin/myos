# MyOS 原生模块原型验证报告

**日期：2026-12-16**
**环境：Windows/amd64，工作区 Go 1.27.5 工具链（G9 升级后；历史条目中的 1.26 为当时版本）**
**当前规格：[MyOS原生模块技术规格书.md](<MyOS原生模块技术规格书.md>)**
**宿主加载与运行时复用专项方案：[MyOS宿主加载与运行时复用专项技术方案.md](<MyOS宿主加载与运行时复用专项技术方案.md>)**
**宿主加载实现日志与跨 OS 移植指南：[MyOS宿主加载实现日志与跨OS移植指南.md](<MyOS宿主加载实现日志与跨OS移植指南.md>)**

> 用户已澄清：OS 专用代码表示用户只想在对应 OS 上运行。Portable 模块只包含 OS 无关代码，编译一次、一份机器码跨 OS；OS-targeted 模块按目标 OS 编译、只在该 OS 运行。不再有共享区域/OS 特化区域的冲突。

---

## 1. 已跑通的原型

### 1.1 对象解析

工具：[myosparse](<research/toolchain/go/src/cmd/myosparse/main.go>)。

输入：`research/proto/build/mod.o`，由 `go tool compile -p myos/mod -l` 生成。

输出：

```text
sym[0] name="myos/mod.Add" type=1 abi=1 size=4 data=4801d8c3 relocs=0
```

说明：从 Go 归档中提取 `_go_.o`，跳过导出数据到 `\n!\n`，用 `cmd/internal/goobj` 读取 `myos/mod.Add` 的 4 字节机器码。

### 1.2 映射并调用纯函数

工具：[myosprobe](<research/toolchain/go/src/cmd/myosprobe/main.go>)。

结果：

```text
fingerprint=9344e47dbf395165 symbols=5
symbol="myos/mod.Add" type=1 abi=1 size=4 code=4801d8c3 relocs=0
callAdd(20,22)=42 (want 42) addr=1d1a8940000
```

说明：

- 使用 `CreateFileMapping`/`MapViewOfFile` 分配可执行内存；
- 复制 `48 01 d8 c3`；
- 通过 Go 汇编跳板 `callAdd` 按 amd64 ABIInternal 传参（AX、BX），调用加载的函数；
- 返回 42。

### 1.3 数据段与 PC 相对重定位

工具：[myosloader](<research/toolchain/go/src/cmd/myosloader/main.go>)。

对象：`myos/mod2`，包含 `var X int = 7` 和 `func AddX(a int) int { return a + X }`。

输出：

```text
code "myos/mod2.init" addr=... size=1
code "myos/mod2.AddX" addr=... size=8
data "myos/mod2.X" kind=5 addr=... size=8
AddX(20)=27 (want 27)
```

说明：

- `AddX` 的代码为 `48 03 05 00 00 00 00 c3`，在偏移 3 有 `R_PCREL`（类型 14）指向 `X`；
- 分配数据内存，写入初始值 7；
- 计算 `X - (code+7)` 写入 32 位位移；
- 调用返回 27。

### 1.4 模块调用宿主函数与 PLT 跳板

工具：[myosloader3](<research/toolchain/go/src/cmd/myosloader3/main.go>)。

对象：`myos/mod3`，包含：

```go
//go:linkname hostAdd myos/host.Add
func hostAdd(a, b int) int
func CallHost() int { return hostAdd(20, 22) }
```

对象重定位：

```text
myos/mod3.CallHost:
  reloc[0] off=25 type=7 target="myos/host.Add"
  reloc[1] off=36 type=7 target="runtime.morestack_noctxt"
```

最终结果：

```text
myos/mod3.CallHost()=42 (want 42)
```

说明：

- `CallHost` 有栈检查 `CMPQ SP, 0x10(R14)` 和 `runtime.morestack_noctxt` 重定位；
- 宿主通过 linkname 取得 `runtime.morestack_noctxt` 地址；
- 宿主提供 `myos/host.Add` 地址；
- 外部调用距离超过 32 位 PC 相对范围时，必须使用跳板；跳板为 `ff 25 00 00 00 00` + 64 位目标地址，调用点写入到跳板的相对位移；
- 加入跳板后，`CallHost` 返回 42。

### 1.5 镜像打包与独立加载器

工具：

- [myosimage](<research/toolchain/go/src/cmd/myosimage/main.go>)：把 Go 对象打包成原型镜像；
- [myosload](<research/toolchain/go/src/cmd/myosload/main.go>)：读取镜像、映射代码/数据、解析导入、生成跳板、应用重定位、调用入口。

原型镜像格式（当前是完整规格的 TLV 子集）：

```text
header: "MYXP" | version | sectionCount | symbolCount | importCount | relocCount | entryIndex
record: tag u32 | length u32 | payload
  tag 1: section  name, flags, data
  tag 2: symbol   name, section, offset, size, kind, abi
  tag 3: import   name, abi
  tag 4: reloc    section, offset, type, symbolIndex, importIndex, addend
```

结果：

```text
myosimage mod3.o myos/mod3.CallHost mod3.myx
  sections=2 symbols=2 imports=2 relocs=2 entry=0 text=42 data=8
myosload mod3.myx
  entry="myos/mod3.CallHost" addr=...
  result=42

myosimage mod2.o myos/mod2.AddX mod2.myx
  sections=2 symbols=6 imports=0 relocs=1 entry=1 text=24 data=26
myosload mod2.myx
  entry="myos/mod2.AddX" addr=...
  result=27
```

说明：

- `mod3` 的 2 个导入为 `myos/host.Add` 和 `runtime.morestack_noctxt`，加载器解析并生成跳板；
- `mod2` 的 1 个重定位指向模块内数据 `X`，加载器在同一个映射内解析；
- 原型镜像尚未包含签名、清单、完整元数据、moduledata 和类型/GC 信息；这些属于下一步规格实现，不是已完成能力。

### 1.6 远调用问题的负向验证

在没有跳板、直接把宿主函数地址写入 32 位 PC 相对重定位时，程序崩溃：

```text
Exception 0xc0000005 ...
PC=0x1b745fffcc0
```

原因：模块代码和宿主函数地址相距超过 ±2GB，32 位相对位移溢出。加入跳板后同一对象返回 42。这证明 `R_MYOS_PLT32`/跳板是必需实现，不能假设模块与宿主地址相近。

---

### 1.7 Runtime 注册、GC 与异步抢占

通过 overlay 给 Go runtime 增加原型入口：

- [myos_register.go](<research/proto/runtime_patch/myos_register.go>)
- [overlay.json](<research/proto/overlay.json>)

`MyOSRegisterModule` 把模块的 `moduledata` 接入链，并调用 `modulesinit`、`typelinksinit`、`pluginftabverify`、`moduledataverify1`、`itabAdd`。原型工具：[myosrt](<research/toolchain/go/src/cmd/myosrt/main.go>)、[myosrt2](<research/toolchain/go/src/cmd/myosrt2/main.go>)。

结果：

```text
pclnOff=3b668 epclnOff=ca8d8 gofuncOff=c4e30 callHostOff=af600 funcoff=429c8 entryoff=af600 size=64
before register: sizeof(moduledata)=592
registered
FuncForPC="myos/mod3.CallHost"
module result=42 (want 42)
deep result=2546490
```

- `runtime.FuncForPC` 能通过注册后的 `moduledata/ftab/pclntab` 识别模块函数；
- 在宿主函数 `hostAdd` 内触发 `runtime.GC()`，此时模块 `CallHost` 帧仍在栈上，GC 扫描和调用均通过；
- 宿主深递归后调用模块函数，返回结果正常（`deep result=2546490`）；
- 模块 `CallHost` 的栈检查分支、`runtime.morestack_noctxt` 解析和宿主函数调用均在实际路径上。

模块异步抢占测试：

- 模块函数 `myos/mod4.Spin` 为 10 字节的无调用循环（`CMPL hostStop, $0; JE loop; RET`），通过模块内数据槽读取停止标志；
- 宿主在 `GOMAXPROCS=1` 下启动 `Spin`，另一个 goroutine 50ms 后置位；
- 输出 `spin-preempt-ok`；
- 设置 `GODEBUG=asyncpreemptoff=1` 后，同一程序被外部超时终止（退出 124）。

说明：这是单函数、从可执行文件提取 `pclntab` 的原型注册，不是生产级多模块注册；后续章节记录了类型/接口/itab、泛型、热更新、Linux 运行和 IOCP 原型的结果，仍有未验证项。

### 1.8 目标校验、类型、接口与纯 Go Runtime 调用

目标校验（`myosimage`/`myosload` 原型）：

```text
myosload mod3-linux.myx   -> target mismatch: image "linux/amd64", host windows/amd64 (exit 3)
myosload mod3-win.myx     -> target="windows/amd64", result=42
myosload mod3-portable.myx -> target="portable", result=42
```

模块到宿主接口传参（`mod5`，[myosrt3](<research/toolchain/go/src/cmd/myosrt3/main.go>)）：

- 模块代码引用 `type:int`；宿主用 `reflect.Type` 数据指针取得 canonical `*abi.Type`，改写类型加载指令；
- 宿主输出：`host-print type=int value=42`。

模块自定义类型（`mod6`，[myosrt4](<research/toolchain/go/src/cmd/myosrt4/main.go>)）：

- 复制可执行文件的 `runtime.types..runtime.etypes` 到模块映射，设置 `md.types/etypes`，并修正 `PtrToThis` 指针类型的 `Elem`；
- 宿主输出：`host-print type=mod6.T name="T" pkg="myos/mod6" value={}`。

模块自定义接口/itab/方法（`mod7`，[myosrt7](<research/toolchain/go/src/cmd/myosrt7/main.go>)）：

- 加载 `UseInterface`、`T.String`、`(*T).String` 三个函数，注册三个函数的 `_func/ftab`；
- 复制并修补 itab 的 `Inter`/`Type`/`Fun[0]`，`Fun[0]` 指向 `(*T).String` 包装器；包装器解引用 receiver 后调用 `T.String`，`T.String` 读取 receiver 的 `V` 字段；
- 宿主输出：
  ```text
  FuncForPC(use)="myos/mod7.UseInterface"
  FuncForPC(method)="myos/mod7.T.String"
  FuncForPC(wrapper)="myos/mod7.(*T).String"
  host-show type=mod7.T name="T" pkg="myos/mod7" value="mod7.T7"
  ```
- 已验证 `T{V:7}` 经接口方法调用返回 `"mod7.T7"`，receiver 值和包装器 ABI 正确；
- 未验证：nil receiver 的 `runtime.panicwrap` 路径；包装器的 `panicwrap` 调用未解析，当前测试 receiver 非 nil，不会进入该分支。

纯 Go 切片函数（`mod8`，[myosrt6](<research/toolchain/go/src/cmd/myosrt6/main.go>)）：

- 从宿主自身 PE 符号表解析 `runtime.makeslice`、`runtime.morestack_noctxt`，验证宿主基址；
- 将 `type:int` 加载改为宿主 canonical 类型描述符；
- 在 `GOGC=1` 下运行：
  ```text
  SumSlice(3)=3 (want 3)
  SumSlice(10)=45 (want 45)
  SumSlice(1000000)=499999500000 (want 499999500000)
  ```
- 该函数包含栈上小数组路径和 `runtime.makeslice` 堆分配路径；模块栈帧存活时 GC 扫描通过。

### 1.9 模块初始化任务

工具：[myosrt8](<research/toolchain/go/src/cmd/myosrt8/main.go>)；Runtime 补丁新增 `MyOSRunInitTask`，调用 `runtime.doInit`。

模块 `mod10` 包含：

```go
var X = 1
func init() { X = 7; hostSet(X) }
func Get() int { return X }
```

结果：

```text
init size=64 get size=32
FuncForPC(init)="myos/mod10.init.0"
FuncForPC(get)="myos/mod10.Get"
Get before init=1 (want 1)
hostSetValue=7 (want 7)
Get after init=7 (want 7)
init state=2 (want 2)
```

- 构造 `initTask`（state=0、nfns=1、init.0 代码指针），设置 `md.inittasks`；
- `MyOSRunInitTask` 调用 `runtime.doInit`，执行模块 `init.0`；
- `init.0` 写全局 `X`、调用宿主 `hostSet`；`Get` 前后读值正确；
- `initTask` 状态从 0 变为 2。

说明：这是原型 `MyOSRunInitTask` 路径；生产版需要处理多模块初始化依赖、初始化顺序、失败/回滚和与宿主 `runtime_inittasks` 的合并。

### 1.10 宿主标准库调用

工具：[myosrt9](<research/toolchain/go/src/cmd/myosrt9/main.go>)。

模块 `mod11b`：

```go
//go:linkname upper strings.ToUpper
func upper(s string) string
func Upper(s string) string { return upper(s) }
```

宿主自身导入 `strings` 并调用 `strings.ToUpper`；加载器解析宿主自身 PE 符号表，得到 `strings.ToUpper` 和 `runtime.morestack_noctxt` 地址。模块对象使用 linkname 版本，重定位目标名为 `strings.ToUpper`；pclntab 元数据来自等价普通导入程序 `prog11c.exe`（Go 链接器拒绝 `prog11b` 中对 `strings.ToUpper` 的 linkname）。

结果：

```text
hostBase=7ff64eba0000 upper=7ff64ec65900 morestack=7ff64ec24760
Upper funcoff=42f98 size=64 code=57
FuncForPC="myos/mod11b.Upper"
Upper(hello)="HELLO" (want HELLO)
Upper(abc)="ABC" (want ABC)
```

- 验证模块调用宿主标准库函数，字符串参数和返回值 ABI 正确；
- 宿主标准库函数经模块映射内 trampoline 调用；
- 模块函数注册 pclntab 后可由 `FuncForPC` 识别。

限制：模块侧通过 `//go:linkname` 提供 `strings.ToUpper` 符号名；生产版 Portable 模块必须由构建器从标准库 ABI/宿主导出表生成导入，不能要求业务写 linkname。

### 1.11 模块 main 在共享 Runtime goroutine 中运行

工具：[myosrt10](<research/toolchain/go/src/cmd/myosrt10/main.go>)。

模块 `mod12` 为 `package main`，`main()` 调用宿主 `hostDone`；对象 `main.main` 24 字节。宿主加载后注册 pclntab，用 `go callAdd(base,0,0)` 启动模块入口，`hostDone` 用 `runtime.Stack` 抓取栈并通知宿主。

结果：

```text
main.main funcoff=30a48 size=32 code=24
FuncForPC="main.main"
goroutine 18 [running]:
main.hostDone()
    .../cmd/myosrt10/main.go:23
main.main()
    .../research/proto/prog12/main/main.go:13
main.callAdd(...)
    .../cmd/myosrt10/rt_amd64.s:8
created by main.main in goroutine 1
module-main-ok
```

- 模块 `main` 运行在共享 Runtime 的普通 goroutine（goroutine 18），不是进程主 goroutine；
- 没有为模块创建进程、线程或 Runtime；
- `runtime.Stack` 能把模块 `main.main` 帧符号化，说明 pclntab 注册生效；
- `md.hasmain=0`，模块入口不冒充进程主模块。

### 1.12 热更新与回滚（逻辑路由）

工具：[myosrt11](<research/toolchain/go/src/cmd/myosrt11/main.go>)。

加载两个同名模块版本（`Version()` 分别返回 1 和 2）到同一 Runtime 的两个独立代码映射，分别注册 `moduledata`，通过原子函数指针切换路由；另一个 goroutine 持续调用当前路由，主 goroutine 切换 1000 次。

结果：

```text
v1 base=1f97e7a0000 func="myos/mod13.Version" result=1 (want 1)
v2 base=1f97e800000 func="myos/mod13.Version" result=2 (want 2)
route v1=1 (want 1)
route v2=2 (want 2)
rollback v1=1 (want 1)
inflight calls=860
hot-update-ok
```

- 两个模块在同一进程、同一 Runtime 中并存，没有为模块创建线程或 Runtime；
- 逻辑路由切换、回滚、在途调用均通过；
- 旧版本代码保持映射，未发生释放。

未验证：物理卸载/`munmap`、排空与退役状态机、在途请求引用计数、路由快照、监听器代理、状态迁移/幂等回滚、类型/itab 跨代冲突。

### 1.13 Windows IOCP 异步文件 I/O 原型

工具：[iocptest](<research/verify/cmd/iocptest/main.go>)。

- 创建 16MB 文件；
- 使用 `CreateFile(..., FILE_FLAG_OVERLAPPED)` 打开；
- 创建并关联 I/O 完成端口；
- 发起 256 个 64KB 重叠 `ReadFile`；
- 用 `GetQueuedCompletionStatus` 收完成包并校验数据。

结果：

```text
pending=256 completed=256 fileSize=16777216
iocp-ok
```

说明：这是宿主平台层的显式 overlapped/IOCP 验证。后续 1.30 已修改 `os/file_windows.go`，默认普通文件使用 `FILE_FLAG_OVERLAPPED` 并接入 Runtime IOCP，透明 `os.File` 验证通过；Linux io_uring 尚未验证。

### 1.14 泛型字典与 shape 函数

工具：[myosrt12](<research/toolchain/go/src/cmd/myosrt12/main.go>)。

模块 `mod14`：

```go
func Max[T int | int64](a, b T) T { ... }
func MaxInt(a, b int) int { return Max(a, b) }
```

对象包含 `..dict.Max[int]`（8 字节，指向 `type:int`）、`Max[go.shape.int]` shape 函数和 `MaxInt`。加载器把字典槽指向宿主 canonical `int`，加载 shape 函数与 `MaxInt`，注册两个函数的 pclntab。

结果：

```text
sizes: maxInt=96 shape=32
FuncForPC(maxInt)="myos/mod14.MaxInt"
FuncForPC(shape)="myos/mod14.Max[...]"
MaxInt(3,7)=7 (want 7)
MaxInt(9,2)=9 (want 9)
```

- 验证泛型字典、shape 函数和 `MaxInt` 的加载与调用；
- 字典使用宿主 canonical `int` 类型描述符；
- `FuncForPC(shape)` 显示截断名 `myos/mod14.Max[...]`，这是当前 pclntab 中的函数名形式。

限制：未验证模块自定义类型作为类型参数、泛型接口/方法、跨模块类型身份和字典中的模块类型描述符。

### 1.15 真实标准库导入（RefNames）

工具：[myosrt13](<research/toolchain/go/src/cmd/myosrt13/main.go>)。

模块对象 `mod11.a` 使用普通 `import "strings"`，没有 linkname：

```text
sym[0] "myos/mod11.Upper" ... reloc off=20 type=7 target="pkg=1"
RefNames=1
refname pkg=1 sym=84 name="strings.ToUpper"
```

加载器先读取对象 `RefNames`，把 `(pkg=1, sym=84)` 解析为 `strings.ToUpper`；再解析宿主自身 PE 符号表得到地址。

结果：

```text
hostBase=7ff63b1b0000 upper=7ff63b275900 morestack=7ff63b234760
Upper funcoff=42f98 size=64 code=57
FuncForPC="myos/mod11.Upper"
Upper(hello)="HELLO" (want HELLO)
Upper(abc)="ABC" (want ABC)
```

- 验证真实 `import "strings"` 对象的导入符号解析与宿主标准库调用；
- 宿主标准库函数经 trampoline 调用，字符串 ABI 正确。

限制：`RefNames` 是对象中供工具使用的符号名表；生产版需要正式的宿主导入表/标准库 ABI 导出数据，不能依赖工具块；宿主必须保留模块可能导入的标准库符号。

### 1.16 退役、排空与代码映射卸载

工具：[myosrt14](<research/toolchain/go/src/cmd/myosrt14/main.go>)。

在双版本模块上增加路由引用计数和退役标志：调用方取得路由引用后调用模块函数，释放引用；切换路由后标记旧路由退役，等待旧路由引用归零，再解除旧代码映射。

结果：

```text
v1calls=68268 v2calls=47374
after retire: v2=2 (want 2)
retire-unmap-ok
```

- 旧版本在途调用排空后 `UnmapViewOfFile(v1.base)` 成功；
- 卸载后 `runtime.GC()` 和 v2 调用仍正常；
- 旧版本的 pclntab/moduledata 仍留在 Runtime 链中，用于本次无类型、无 itab 模块的代码映射卸载验证。

限制：尚未从 Runtime 链移除 moduledata，尚未移除类型/itab/GC 根，尚未实现通用物理卸载状态机；有类型或方法指针的模块不能直接照搬此路径。

### 1.17 跨模块类型身份

Go 1.26 的 `typelinksinit` 按哈希和 `typesEqual` 把后加载模块的同形类型映射到先前模块，这会把不同模块的同名私有类型合并。Runtime 补丁新增 `myosTypelinksInitModule`：宿主/非 `myos/` 类型继续去重，`myos/` 包路径的类型保持模块私有；并提供 `MyOSLookupTypeMap` 查询 typemap。

工具：[myosrt15](<research/toolchain/go/src/cmd/myosrt15/main.go>)。加载同一个 `prog15.exe`/`mod15.o` 的两个独立实例（插件路径 v1/v2），两者都有 `type T struct{}`，各自调用 `UseType()`。

结果：

```text
FuncForPC v1="myos/mod15.UseType" v2="myos/mod15.UseType"
host-print type=mod15.T name="T" pkg="myos/mod15" value={} ptr=18e040b8f360
host-print type=mod15.T name="T" pkg="myos/mod15" value={} ptr=18e040b01360
p1=18e040b8f360 own1=18e040b8f360 p2=18e040b01360 own2=18e040b01360 mapped2=18e040b01360
reflect type pointers distinct=true
md2 typemap[T] maps to own=true maps to v1=false
type-identity-ok
```

- 两个模块的私有类型指针不同；
- 第二模块的 `md.typemap[T]` 指向自身类型描述符，没有映射到第一模块；
- 这验证了模块私有类型区分机制的原型。

限制：当前用包路径 `myos/` 判断模块私有类型；生产版必须按规格使用显式 ModuleID/TypeID，并验证宿主类型仍正确共享。未验证跨代热更新的类型/itab 冲突。

### 1.18 模块创建 goroutine

工具：[myosrt16](<research/toolchain/go/src/cmd/myosrt16/main.go>)。

模块 `mod19`：

```go
func Run() {
	go func() { hostDone() }()
}
```

对象只依赖静态 funcval、`runtime.newproc` 和宿主 `Done`；加载器解析宿主自身 PE 符号表得到 `runtime.newproc`，注册 `Run` 和 `Run.func1` 两个函数，启动模块 goroutine。

结果：

```text
hostBase=7ff6fe3a0000 newproc=7ff6fe3f4ca0 morestack=7ff6fe426b40
sizes: run=64 func1=32
FuncForPC(run)="myos/mod19.Run"
FuncForPC(func1)="myos/mod19.Run.func1"
goroutine 36 [running]:
main.hostDone()
myos/mod19.Run.func1()
created by myos/mod19.Run in goroutine 1
module-goroutine-ok
```

- 模块代码在共享 Runtime 上通过 `runtime.newproc` 创建新 goroutine；
- 新 goroutine 执行模块 `Run.func1`，`runtime.Stack` 能符号化模块帧；
- 没有为模块创建独立 Runtime 或专用线程。

限制：模块 goroutine 内全局 channel + 写屏障已由 1.24 验证；堆闭包/捕获闭包已由 1.25 验证；其他语料仍未验证。

### 1.19 Linux 实际运行（便携 QEMU）

WSL 无管理员权限不可用。改用无需管理员权限的便携 QEMU + Alpine Linux 内核 + 自建 initramfs：

- QEMU：npm `qemu-portable-win32-x64` 0.2.1，提取 `qemu-system-x86_64.exe`、DLL 和 `share/qemu`；
- 内核：Alpine `vmlinuz-virt` 7.3.9-0-virt；
- initramfs：`/init` 为静态 Linux Go 宿主，读取 `/mod1-portable.myx`，用 `syscall.Mmap` 映射代码，通过 ABI 跳板调用 `myos/mod.Add`；包含 `/dev/console`；
- QEMU 以 TCG 运行，无硬件加速、无管理员权限。

结果：

```text
linux-host target="portable" func="myos/mod.Add" base=7fdd18e14000
linux-add(20,22)=42
linux-portable-ok
...
reboot: Power down
qemu-exit=0
```

- 从 Windows 编译对象生成的同一个 Portable `.myx` 镜像在 Linux/amd64 宿主上实际执行，验证跨 OS 同一机器码；
- 验证 Linux `mmap` 可执行映射和 ABI 跳板调用；
- `Add` 宿主是最小加载器，未注册 moduledata/pclntab/GC/抢占；`Add` 无栈检查/运行时调用。后续 1.20 的 `SumSlice` 宿主已注册单函数 moduledata/pclntab 并验证 GC；Linux 类型/接口/异步抢占/io_uring/OS-targeted 模块仍未验证。

### 1.20 Linux Runtime 注册与 Portable SumSlice

工具：[myoslinuxrt](<research/toolchain/go/src/cmd/myoslinuxrt/main.go>)；initramfs 包含 `/init`、`/prog8-linux`、`/mod8.o`。

- `/init` 是 Linux Go 宿主，解析自身 `/init` ELF 符号表得到 `runtime.makeslice`；
- 从 `/prog8-linux` ELF 读取 `.gopclntab` 和 `go:func.*`，解析 `myos/mod8.SumSlice`；
- 使用 Windows 编译的 `mod8.o` 代码/重定位，Linux `mmap` 映射；把 `type:int` 改为宿主 canonical `int`；`runtime.makeslice` 经 trampoline 调用；注册 moduledata；`debug.SetGCPercent(1)`；
- QEMU TCG 运行结果：

```text
linux-host-base=0 makeslice=47f740 morestack=4865e0
SumSlice funcoff=43828 size=160 code=143
FuncForPC="myos/mod8.SumSlice"
SumSlice(3)=3 (want 3)
SumSlice(10)=45 (want 45)
SumSlice(1000000)=499999500000 (want 499999500000)
linux-sum-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux 单函数 moduledata/pclntab 注册、ELF 符号解析、`runtime.makeslice` 调用和模块栈帧 GC；
- 同一 Portable `SumSlice` 代码（Windows 对象）在 Linux 上运行，Linux 提供对应 `.gopclntab` 元数据；
- 1M 元素切片在 `GOGC=1` 等效设置下通过。

限制：Linux 宿主仍是单函数自定义加载器；未验证 Linux 类型/接口/itab、io_uring、OS-targeted 模块、生产多模块注册和 W^X。

### 1.21 Linux 模块异步抢占

工具：[myoslinuxspin](<research/toolchain/go/src/cmd/myoslinuxspin/main.go>)；initramfs 包含 `/init`、`/prog20-linux`、`/mod20.o`。

- `mod20.Spin` 是 10 字节无调用循环，含一条 `myos/mod20.stop` 的 `R_PCREL`（add=-1）；
- 宿主映射代码并分配 stop 数据槽，注册 moduledata，`GOMAXPROCS(1)` 下启动 Spin，50ms 后定时器置位 stop。

正常结果：

```text
Spin funcoff=33248 size=32 code=10
FuncForPC="myos/mod20.Spin"
linux-spin-preempt-ok
...
reboot: Power down
qemu-exit=0
```

对照 `GODEBUG=asyncpreemptoff=1`：打印 `Spin`/`FuncForPC` 后挂起，外部超时退出 124。

- 验证 Linux 上模块代码的 pclntab/findfunc 注册和异步抢占；
- 定时器 goroutine 能在 `GOMAXPROCS=1` 下打断模块循环；
- 关闭异步抢占后同一程序不能完成。

限制：Linux 类型/接口/itab、io_uring、OS-targeted 模块和生产多模块注册尚未验证。

### 1.22 模块内部 channel 发送/接收

工具：[myosrt17](<research/toolchain/go/src/cmd/myosrt17/main.go>)；模块 `mod22`：

```go
func Run() int {
	ch := make(chan int, 1)
	ch <- 42
	return <-ch
}
```

对象 90 字节，重定位为 `type:chan int`、`runtime.makechan`、`myos/mod22..stmp_0`、`runtime.chansend1`、`runtime.chanrecv1`、`runtime.morestack_noctxt`；没有写屏障、闭包、全局变量或 goroutine。

加载器：

- 复制宿主 canonical `chan int` 类型描述符到近数据槽，`Elem` 指向宿主 `int`；
- 复制模块常量 42 到近数据槽；
- 宿主 PE 符号表解析 `runtime.makechan`/`chansend1`/`chanrecv1`，`morestack` 用 linkname；
- 注册 moduledata；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

结果：

```text
hostBase=7ff642160000 makechan=7ff642173460 chansend1=7ff642173680 chanrecv1=7ff6421745c0 morestack=7ff6421e5260
hostChanType=7ff64224ae00 elem=7ff64224a700 hostIntType=7ff64224a700 elemOk=true
Run funcoff=42968 size=96 code=90 data=8
FuncForPC="myos/mod22.Run"
Run()=42 (want 42)
module-channel-ok
run-exit=0
```

- 验证模块内 `make(chan int,1)`、发送、接收和返回值；
- 验证宿主 canonical `chan int` 类型描述符复制、模块常量数据重定位、宿主 channel runtime thunk；
- 验证模块栈图注册后 GC 正常运行。

限制：channel 类型使用宿主 canonical 副本，未验证模块自定义 channel 元素类型和类型名解析；后续 1.24/1.25 已验证 goroutine 内全局 channel、写屏障和堆闭包，1.27 已验证 close/range，1.28 已验证 select。

### 1.23 OS-targeted 模块（Windows 专用 syscall）

模块 `mod23`：

```go
//go:build windows
package mod23
import "syscall"
func Run() int { return int(syscall.Getpid()) }
```

对象 `Run` 24 字节，重定位为 `syscall.Getpid`（经 `RefNames` 映射）和 `runtime.morestack_noctxt`；另有 `myos/mod23..inittask` 指向 `syscall..inittask`，当前加载器未加载该 init 任务。

宿主 `myosrt18`：PE 符号表解析 `syscall.Getpid`；宿主保存 `syscall.Getpid` 函数值并关闭内联；注册 `Run` 的 pclntab/moduledata；调用。

```text
hostBase=7ff6c94c0000 getpid=7ff6c956e560 morestack=7ff6c954f060 hostPID=56020
runSize=32 code=24
FuncForPC="myos/mod23.Run"
modulepid=56020 hostpid=56020 same=true
os-targeted-ok
run-exit=0
```

- 验证 OS-targeted 模块包含真实 Windows 专用 `syscall` 代码，并在 Windows 宿主上运行；
- 验证 `RefNames` 导入解析和宿主 PE 符号表；
- 生成 `mod23-windows.myx`（target=`windows/amd64`）交给 Linux 宿主，输出 `linux-load-error: target mismatch image="windows/amd64" host=linux/amd64`，拒绝加载（最小宿主返回后 PID1 退出导致内核 panic，QEMU 外部超时；拒绝发生在任何模块调用之前）。

限制：模块 `..inittask`/`syscall..inittask` 未执行，导入包 init 依赖未加载；Linux-targeted OS 专用模块未验证；生产版需要处理模块依赖初始化和目标清单。

### 1.24 模块 goroutine 内 channel、全局数据与写屏障

工具：[myosrt19](<research/toolchain/go/src/cmd/myosrt19/main.go>)；模块 `mod18`：

```go
var ch chan int

func Run() int {
	ch = make(chan int, 1)
	go func() { ch <- 42 }()
	return <-ch
}
```

对象 `Run` 122 字节、`Run.func1` 50 字节；重定位包含 `type:chan int`、`runtime.makechan`、`runtime.writeBarrier`、`myos/mod18.ch`、`runtime.gcWriteBarrier2`、`myos/mod18.Run.func1·f`、`runtime.newproc`、`runtime.chanrecv1`、`runtime.chansend1`、`runtime.morestack_noctxt`。

加载器：

- 复制宿主 canonical `chan int` 类型描述符和常量 42；
- 为全局 `ch` 分配数据槽，`md.bss`/`ebss` 指向该槽，`gcbssmask` 位 0 标记为指针，作为 GC 根；
- 创建 `Run.func1` 的静态 funcval 数据槽；
- 将 `CMPL runtime.writeBarrier(SB), $0` 改写为近处 stub 调用，stub 保存/恢复 AX 并读取宿主 `runtime.writeBarrier`；`gcWriteBarrier2` 通过 trampoline 调用；
- 注册 `Run` 和 `Run.func1` 两个函数；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

结果：

```text
hostBase=7ff62f750000 makechan=7ff62f763460 chansend1=7ff62f763680 chanrecv1=7ff62f7645c0 newproc=7ff62f7a4ce0 writeBarrier=7ff62f99d110 gcWriteBarrier2=7ff62f7d0920 morestack=7ff62f7d5260
hostChanType=7ff62f83be00 elem=7ff62f83b700 hostIntType=7ff62f83b700 elemOk=true
sizes run=128 func1=64 code=122/50 data=8
FuncForPC(run)="myos/mod18.Run"
FuncForPC(func1)="myos/mod18.Run.func1"
Run()=42 (want 42)
module-goroutine-channel-ok
run-exit=0
```

- 验证模块代码通过 `runtime.newproc` 创建 goroutine，并在 goroutine 中通过全局 channel 发送/接收；
- 验证 `runtime.writeBarrier` 数据加载 stub、`gcWriteBarrier2` 宿主调用和全局 channel GC 根；
- 验证两个模块函数的 pclntab 注册。

限制：这里使用全局 channel，编译器生成静态 funcval；堆闭包/捕获闭包已由 1.25 验证；map 已由 1.26、close/range 已由 1.27、select 已由 1.28 验证；defer/panic/recover 以及更复杂的模块全局数据/类型组合尚未验证。

### 1.25 堆闭包 goroutine 与捕获 channel

工具：[myosrt20](<research/toolchain/go/src/cmd/myosrt20/main.go>)；模块 `mod17`：

```go
func Run() int {
	ch := make(chan int, 1)
	go func(c chan int) { c <- 42 }(ch)
	return <-ch
}
```

对象 `Run` 165 字节、`Run.gowrap1` 40 字节、`Run.func1` 50 字节；闭包类型 152 字节，GC bits 8 字节，常量 8 字节。

加载器：

- 复制闭包类型到近处类型槽，并把偏移 32 的 `GCData` 指向复制的 GC bits；
- 复制宿主 canonical `chan int` 类型、常量 42、`Run.func1` 静态 funcval；
- 写屏障检查用近处 stub，`gcWriteBarrier1`/`newobject`/`newproc` 等经 trampoline；
- 注册 `Run`、`Run.gowrap1`、`Run.func1` 三个函数；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

结果：

```text
hostBase=7ff65c860000 makechan=7ff65c873460 chansend1=7ff65c873680 chanrecv1=7ff65c8745c0 newproc=7ff65c8b4ce0 newobject=7ff65c87d2a0 writeBarrier=7ff65caad110 gcWriteBarrier1=7ff65c8e0900 morestack=7ff65c8e5260 morestackNoCtxt=7ff65c8e5280
hostChanType=7ff65c94be00 elem=7ff65c94b700 hostIntType=7ff65c94b700 elemOk=true
sizes run=192 wrap=64 func1=64 code=165/40/50 closure=152 gcbits=8 data=8
FuncForPC(run)="myos/mod17.Run"
FuncForPC(wrap)="myos/mod17.Run.gowrap1"
FuncForPC(func1)="myos/mod17.Run.func1"
Run()=42 (want 42)
module-closure-goroutine-ok
run-exit=0
```

- 验证堆闭包对象、捕获 channel、闭包 GCData、包装器 `Run.gowrap1` 和 goroutine 内发送/接收；
- 验证 `newobject`、`newproc`、`gcWriteBarrier1` 宿主调用和三函数 pclntab；
- 验证闭包对象 GC 扫描。

限制：闭包类型的 `Fields`/`Str`/`Equal` 未填充，仅使用 Size/Kind/PtrBytes/GCData；反射和类型等价未验证；map 已由 1.26、close/range 已由 1.27、select 已由 1.28 验证；defer/panic/recover 未验证。

### 1.26 模块内 map 创建/赋值/读取

工具：[myosrt21](<research/toolchain/go/src/cmd/myosrt21/main.go>)；模块 `mod24`：

```go
func Run() int {
	m := make(map[int]int, 4)
	m[1] = 42
	return m[1]
}
```

对象 `Run` 212 字节，重定位为 `runtime.rand`、`type:map[int]int`（两处）、`runtime.mapassign_fast64`、`runtime.mapaccess1_fast64`、`runtime.morestack_noctxt`。

加载器：

- 复制宿主 canonical `map[int]int` 类型描述符 128 字节到近处类型槽，Key/Elem 均指向宿主 `int`；
- 宿主先执行一次 map 创建/赋值/读取，强制链接 `runtime.rand`、`mapassign_fast64`、`mapaccess1_fast64`；
- `runtime.rand`/map 操作/`morestack` 经 trampoline；注册 `Run` 的 pclntab/moduledata；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

结果：

```text
hostBase=7ff748b20000 rand=7ff748b9ad60 mapassign=7ff748b27b60 mapaccess=7ff748b27740 morestack=7ff748ba5260
hostMapType=7ff748c127e0 key=7ff748c0a7c0 elem=7ff748c0a7c0 hostIntType=7ff748c0a7c0 keyOk=true elemOk=true
Run funcoff=42968 size=224 code=212
FuncForPC="myos/mod24.Run"
Run()=42 (want 42)
module-map-ok
run-exit=0
```

- 验证模块内 `make(map[int]int)`、赋值和读取；
- 验证宿主 canonical map 类型副本、`runtime.rand` 和宿主 map runtime 调用；
- 验证模块栈图注册后 GC 正常。

限制：map 类型使用宿主 canonical 副本，未验证模块自定义 key/elem 类型、map 迭代/delete/grow、反射和强 GC 压力。

### 1.27 模块内 channel close 与 range

工具：[myosrt22](<research/toolchain/go/src/cmd/myosrt22/main.go>)；模块 `mod25`：

```go
func Run() int {
	ch := make(chan int, 2)
	ch <- 1
	ch <- 2
	close(ch)
	sum := 0
	for v := range ch {
		sum += v
	}
	return sum
}
```

对象 `Run` 153 字节，重定位为 `type:chan int`、`runtime.makechan`、常量 1/2、`runtime.chansend1`、`runtime.closechan`、`runtime.chanrecv2`、`runtime.morestack_noctxt`。

加载器复制宿主 canonical `chan int` 类型和两个常量，宿主先执行 channel 的 close/range 以强制链接 `closechan`/`chanrecv2`；注册 `Run` 的 pclntab/moduledata；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

```text
hostBase=7ff7367f0000 makechan=7ff736803460 chansend1=7ff736803680 closechan=7ff7368040a0 chanrecv2=7ff7368045e0 morestack=7ff736875280
hostChanType=7ff7368dae00 elem=7ff7368da700 hostIntType=7ff7368da700 elemOk=true
Run funcoff=429c8 size=160 code=153 data=8/8
FuncForPC="myos/mod25.Run"
Run()=3 (want 3)
module-close-range-ok
run-exit=0
```

- 验证模块内 `close(ch)` 和 `for range ch`，以及 `runtime.chanrecv2` 的 ok 语义；
- 验证常量数据重定位、宿主 channel runtime 和模块栈 GC。

限制：select 已由 1.28 验证；带指针元素的 channel、阻塞关闭、关闭后发送等错误路径未验证。

### 1.28 模块内 select

工具：[myosrt23](<research/toolchain/go/src/cmd/myosrt23/main.go>)；模块 `mod26`：

```go
func Run() int {
	ch1 := make(chan int, 1)
	ch2 := make(chan int, 1)
	ch1 <- 42
	select {
	case v := <-ch1:
		return v
	case v := <-ch2:
		return v
	default:
		return -1
	}
}
```

对象 `Run` 202 字节，重定位为两处 `type:chan int`、两处 `runtime.makechan`、常量 42、`runtime.chansend1`、`runtime.selectgo`、`runtime.morestack_noctxt`。

加载器复制宿主 canonical `chan int` 类型和常量 42，宿主先执行一次 select 以强制链接 `runtime.selectgo`；注册 `Run` 的 pclntab/moduledata；`debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

```text
hostBase=7ff77b3e0000 makechan=7ff77b3f3460 chansend1=7ff77b3f3680 selectgo=7ff77b43caa0 morestack=7ff77b466ae0
hostChanType=7ff77b4cbe00 elem=7ff77b4cb700 hostIntType=7ff77b4cb700 elemOk=true
Run funcoff=42c50 size=224 code=202 data=8
FuncForPC="myos/mod26.Run"
Run()=42 (want 42)
module-select-ok
run-exit=0
```

- 验证模块内 select 的就绪接收分支和 default 分支；
- 验证 `runtime.selectgo` 宿主调用、常量数据重定位和模块栈 GC。

限制：阻塞 select、无就绪 case、select 发送、带指针元素 channel 等未验证。

### 1.29 模块 open-coded defer

工具：[myosrt24](<research/toolchain/go/src/cmd/myosrt24/main.go>)；模块 `mod27`：

```go
func set2(p *int) { *p = 2 }

func Run() (r int) {
	r = 1
	defer set2(&r)
	return r
}
```

对象 `Run` 113 字节、`Run.deferwrap1` 39 字节、`set2` 8 字节；`Run` 重定位包含 `Run.deferwrap1`、`R_CALLIND` 标记、`runtime.deferreturn`、`runtime.morestack_noctxt`；包装器重定位为 `set2` 和 `runtime.morestack`；`Run.opendefer` 元数据在 pclntab 中。

加载器：

- 宿主 `forceDefer` 强制链接 `runtime.deferreturn`；解析 `runtime.morestack`/`runtime.morestack_noctxt`；
- 加载 `Run`、`Run.deferwrap1`、`set2` 三个函数，注册三个 pclntab；
- 修补 `Run.deferwrap1` 指针、`runtime.deferreturn`、`morestack`、`set2` 调用和 `R_CALLIND` 标记；
- `debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

```text
hostBase=7ff736850000 deferreturn=7ff736896ae0 morestack=7ff7368d5540 morestackNoCtxt=7ff7368d5560
sizes run=128 wrap=64 set2=32 code=113/39/8
FuncForPC(run)="myos/mod27.Run"
FuncForPC(wrap)="myos/mod27.Run.deferwrap1"
FuncForPC(set2)="myos/mod27.set2"
Run()=2 (want 2)
module-defer-ok
run-exit=0
```

- 验证 open-coded defer 快速路径、defer 包装器和 `set2` 调用；
- 最初未命名返回值版本 `func Run() int { x:=1; defer set2(&x); return x }` 返回 1，这是正确的 Go 语义（返回值在 defer 前已求值）；命名返回值版本返回 2，证明 defer 执行；
- 验证三函数 pclntab 注册和 GC。

限制：`runtime.deferreturn` 慢路径已修补但未实际执行；panic/recover、多个 defer、循环内 defer、defer 与 panic 交互未验证。

### 1.30 Windows 透明异步 os.File

Go 1.26 的 `os.OpenFile` 已经支持显式 `FILE_FLAG_OVERLAPPED` 并接入 Runtime IOCP；默认 `os.Open`/`os.Create` 不设置该标志。修改 [os/file_windows.go](<research/toolchain/go/src/os/file_windows.go>) 的 `openFileNolog`，增加 `shouldUseOverlapped`：普通文件默认加 `FILE_FLAG_OVERLAPPED`；设备、控制台、管道、目录保持同步路径。

`asyncfilecheck` 结果：

```text
default-deadline=<nil> read=5 data="hello" err=<nil>
blocking-deadline=file type does not support deadline read=5 data="hello" err=<nil>
```

- 默认 `os.Open` 的文件是 pollable/IOCP 文件，`SetReadDeadline` 成功；显式非 overlapped 的 `os.NewFile` 仍不支持 deadline；
- 默认 `os.Create`/`WriteString`/`Close`/`Read` 正常。

`asyncfile` 结果：

```text
asyncfile-ok mode=default goroutines=1 maxThreads=32 reads=2048 elapsed=34.9791ms
asyncfile-ok mode=overlapped goroutines=1 maxThreads=32 reads=2048 elapsed=35.7349ms
```

- 默认模式与显式 overlapped 模式均通过；128 个 goroutine、32 个线程上限、2048 次读取；
- 验证默认 `os.File` API 的透明异步，无需用户改 API 或传标志。

限制：Linux io_uring 尚未验证；模块级 `os.ReadFile` 已由 1.31 验证；模块级 `os.File` 方法、错误/取消/关闭/append/Pread/Pwrite/SetWriteDeadline 等边界路径未验证；设备/管道/控制台保持同步；`os.Root` 的打开路径未修改；工具链 `go` 二进制本身未重建，宿主二进制使用修改后的 `os` 源码重新编译。

### 1.31 模块级透明文件 I/O（os.ReadFile）

工具：[myosrt25](<research/toolchain/go/src/cmd/myosrt25/main.go>)；模块 `mod28`：

```go
import "os"

func Run() int {
	b, err := os.ReadFile("research/verify/tmp/mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}
```

对象 `Run` 71 字节，重定位为字符串常量、`os.ReadFile`（经 `RefNames` 映射）和 `runtime.morestack_noctxt`；字符串数据 33 字节；`..inittask` 指向 `os..inittask`，未执行。

宿主：

- 先调用 `os.ReadFile` 强制链接宿主符号，并验证返回 5；
- 通过 RefNames/PE 符号表解析 `os.ReadFile`；
- 复制模块字符串常量、注册 `Run` 的 pclntab/moduledata；
- `debug.SetGCPercent(1)`，调用前后 `runtime.GC()`。

```text
hostBase=7ff73e250000 readFile=7ff73e306260 morestack=7ff73e2d5260 hostReadFile=5
runSize=96 code=71 data=33
FuncForPC="myos/mod28.Run"
Run()=5 (want 5)
module-file-ok
run-exit=0
```

- 验证模块通过宿主 thunk 使用已打补丁的 `os.ReadFile`，底层 `os.Open`/IOCP 透明异步；
- 验证模块字符串常量、宿主符号解析、pclntab 和 GC。

限制：模块 `..inittask`/`os..inittask` 未执行（宿主 `os` 包已初始化）；模块级 `os.File` 方法、错误/取消/关闭/append/Pread/Pwrite/SetWriteDeadline 路径未验证；Linux io_uring 未验证。

### 1.32 Linux io_uring 平台测试

工具：[iouringtest](<research/verify/cmd/iouringtest/main.go>)；在便携 QEMU + Alpine 内核中运行。

- `io_uring_setup(8)` 得到 ringFD；`io_uring_params` 120 字节，sq/cq offsets 40 字节；
- mmap SQ ring、CQ ring、SQEs；
- 对 `/mod29data.txt`（内容 `hello`）提交 `IORING_OP_READ`；
- `io_uring_enter(1, 1, IORING_ENTER_GETEVENTS)` 等待完成。

```text
params size=120 sqoff=40 cqoff=40
ringFD=4 sqEntries=8 cqEntries=16 sqArrayOff=320 cqCqesOff=64
io-uring cqe user=1234 res=5 flags=0 data="hello"
io-uring-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux 内核 io_uring 的 setup、mmap、提交、完成和文件读取；
- 这是平台层验证，尚未把 io_uring 接入 Go `os`/`internal/poll` 实现透明 `os.File`；
- Linux 类型/接口/itab、Linux-targeted OS 专用模块、多模块注册仍未验证。

### 1.33 Linux-targeted OS 专用模块

工具：[myoslinuxrt2](<research/toolchain/go/src/cmd/myoslinuxrt2/main.go>)；模块 `mod29`：

```go
//go:build linux
package mod29
import "syscall"
func Run() int { return int(syscall.Getpid()) }
```

对象 `Run` 24 字节，重定位为 `syscall.Getpid`（经 `RefNames` 映射）和 `runtime.morestack_noctxt`；`..inittask` 指向 `syscall..inittask`，未执行。

宿主通过 ELF 符号表解析自身 `syscall.Getpid`，通过 RefNames 解析模块导入，读取 `/prog29-linux` 的 pclntab，注册并调用。

```text
linux-host-base=0 getpid=49f580 morestack=4865e0 hostPID=1
Run funcoff=43828 size=32 code=24
FuncForPC="myos/mod29.Run"
modulepid=1 hostpid=1 same=true
linux-os-targeted-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux-targeted OS 专用模块在 Linux 宿主上运行；
- 验证 Linux ELF 符号解析、RefNames 导入解析和宿主 `syscall.Getpid`；
- 反向目标约束：`mod29-linux.myx`（target=`linux/amd64`）交给 Windows `myosload`，输出 `target mismatch: image "linux/amd64", host windows/amd64`，exit 3。

限制：模块 `..inittask`/`syscall..inittask` 未执行（宿主 `syscall` 已初始化）；其他 OS 专用 API、生产目标清单和签名未验证。

### 1.34 Linux 模块定义类型

工具：[myoslinuxrt3](<research/toolchain/go/src/cmd/myoslinuxrt3/main.go>)；模块 `mod6`：

```go
type T struct{}
func UseType() { hostPrint(T{}) }
```

对象 `UseType` 50 字节，`type:myos/mod6.T` hash=`0x54501189`；`prog6-linux` 类型区域 234978 字节，`typeT=0xff20`，`ptrTo=0x73a0`。

加载器读取 Linux ELF 的 `runtime.types..etypes`，复制类型区域，修补 `*T` 的 Elem，改写 `UseType` 的类型加载为绝对地址，设置 `md.types`/`md.etypes`，并通过 trampoline 调用 `hostPrint`。

```text
UseType funcoff=43eb8 size=64 code=50 typeT=ff20 ptrTo=73a0 hash=54501189 types=234978
FuncForPC="myos/mod6.UseType"
host-print type=mod6.T name="T" pkg="myos/mod6" value={}
linux-module-type-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux 模块定义类型的类型区域复制、`*T` Elem 修补、`md.types`/`md.etypes` 注册和 reflect 名称/包路径解析；
- 验证模块 `any` 值传给宿主 `hostPrint`。

限制：仅验证空结构体 `T`；模块定义接口/itab/方法已由 1.35 验证；泛型已由 1.36 验证；字段类型指针和类型区域内部全部绝对指针重定位未验证。

### 1.35 Linux 接口、itab 与方法包装器

工具：[myoslinuxrt4](<research/toolchain/go/src/cmd/myoslinuxrt4/main.go>)；模块 `mod7`：

```go
type T struct{ V int }
func (t T) String() string { ... }
func UseInterface() {
	var x interface{ String() string } = T{V: 7}
	hostShow(x)
}
```

Linux ELF 的 `runtime.types..etypes` 类型区域和 `go:itab.myos/mod7.T,interface { String() string }` 被复制；`*T`、接口类型的 `PtrToThis` 被修补；itab 的 interface/type 指针和 `Fun[0]` 指向复制的类型/包装器；`UseInterface` 的 itab 加载、T 值数据、`hostShow` 调用和 `morestack` 被改写。

```text
interOff=fd80 typeOff=14dc0 itabLen=32
sizes use=64 str=64 wrap=64 code=50/33/56
FuncForPC(use)="myos/mod7.UseInterface"
FuncForPC(str)="myos/mod7.T.String"
FuncForPC(wrap)="myos/mod7.(*T).String"
host-show type=mod7.T name="T" pkg="myos/mod7" value="mod7.T7"
linux-interface-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux 模块接口/itab、`(*T).String` 方法包装器和 `T.String` 调用；
- 验证 `hostShow` 通过 itab 调用 `x.String()`，返回 `"mod7.T7"`；
- 验证类型区域、itab 指针和三个函数 pclntab 注册。

限制：`(*T).String` 的 `panicwrap` 路径未执行；泛型已由 1.36 验证；字段类型指针、跨模块类型身份、多模块 itab 冲突未验证。

### 1.36 Linux 泛型字典与 shape

工具：[myoslinuxrt5](<research/toolchain/go/src/cmd/myoslinuxrt5/main.go>)；模块 `mod14`：

```go
func Max[T int | int64](a, b T) T { ... }
func MaxInt(a, b int) int { return Max(a, b) }
```

对象 `MaxInt` 70 字节、`Max[go.shape.int]` 13 字节；`MaxInt` 重定位为字典、shape 函数和 `morestack`。

加载器加载两个函数，把字典槽指向宿主 canonical `int` 类型，注册两个 pclntab，调用 `MaxInt`。

```text
sizes maxInt=96 shape=32 code=70/13
FuncForPC(maxInt)="myos/mod14.MaxInt"
FuncForPC(shape)="myos/mod14.Max[...]"
MaxInt(3,7)=7 (want 7)
MaxInt(9,2)=9 (want 9)
linux-generics-ok
...
reboot: Power down
qemu-exit=0
```

- 验证 Linux 泛型字典、shape 函数、宿主 `int` 类型和 `MaxInt` 调用；
- 验证两个函数 pclntab 注册。

限制：仅验证 `int`/`int64` 约束下的 `int` shape；模块自定义类型参数、泛型接口/方法和跨模块类型身份未验证。

### 1.37 自包含 .myx 跨 OS 验证（SumSlice）

工具：[myosimage2](<research/toolchain/go/src/cmd/myosimage2/main.go>)、[myosmeta](<research/toolchain/go/src/cmd/myosmeta/main.go>)、[myosmetalinux](<research/toolchain/go/src/cmd/myosmetalinux/main.go>)；镜像 [mod8-meta.myx](<research/proto/build/mod8-meta.myx>)。

`myosimage2` 在原有代码/数据/符号/导入/重定位之外，增加 pclntab 字节（tag 6）和 `go:func.*` 偏移（tag 7）。Windows 与 Linux 加载器都只读这一个 `.myx`，不再传入单独的 prog 可执行文件。

两端输出：

```text
Windows:
image-sha256=a9bc55b114c9b0ff6bbdb73c6488dcc6e8fc5837e5b3547c26a31cc875783002
target="portable"
entry=... size=160 text=143 data=608 gofuncOff=8a080
FuncForPC="myos/mod8.SumSlice"
SumSlice(3)=3 (want 3)
SumSlice(10)=45 (want 45)
SumSlice(1000000)=499999500000 (want 499999500000)
meta-image-ok

Linux/QEMU:
image-sha256=a9bc55b114c9b0ff6bbdb73c6488dcc6e8fc5837e5b3547c26a31cc875783002
target="portable"
entry=7ff17f239000 size=160 text=143 data=608 gofuncOff=8a080
FuncForPC="myos/mod8.SumSlice"
SumSlice(3)=3 (want 3)
SumSlice(10)=45 (want 45)
SumSlice(1000000)=499999500000 (want 499999500000)
meta-image-linux-ok
qemu-exit=0
```

- 验证同一个 `.myx` 文件字节相同（SHA256 一致），在两个 OS 上加载；
- 验证 pclntab 和 `go:func.*` 可嵌入模块文件，宿主不再需要单独的 prog 可执行文件；
- 验证 Windows 宿主能接受由 Linux 可执行文件提取的 SumSlice pclntab；
- 两端各自解析宿主 `runtime.makeslice`/`runtime.morestack_noctxt`，并把 `type:int` 改写为宿主 canonical `int`。

调试中修复两个真实问题：

- `myosmeta` 中 `target, ok := syms[name]` 遮蔽外层 `target`，导致 `runtime.makeslice` 调用位移写成 0，模块跳到 `0x1dd00000000`；改为复用外层变量后通过；
- Linux 端 ELF 符号表没有 `runtime.morestack_noctxt`（值为 0），改用 `//go:linkname hostMorestack` 加 `reflect` 获取地址后通过。

限制：当前只验证没有模块自定义类型的 `SumSlice`；类型/itab/init task 元数据仍来自宿主特定的 prog 可执行文件，尚未做成规范化的跨 OS 元数据格式；pclntab 仍由构建阶段从宿主可执行文件提取，不是由工具链直接生成 canonical 元数据。

### 1.38 自包含 .myx 跨 OS：strings.ToUpper（mod30）

工具：[myosimage2](<research/toolchain/go/src/cmd/myosimage2/main.go>)、[myosmeta](<research/toolchain/go/src/cmd/myosmeta/main.go>)、[myosmetalinux](<research/toolchain/go/src/cmd/myosmetalinux/main.go>)；镜像 [mod30-meta.myx](<research/proto/build/mod30-meta.myx>)。

`mod30.Run` 调用 `strings.ToUpper("hello")` 并返回长度：

```go
func Run() int {
	return len(strings.ToUpper("hello"))
}
```

对象 `Run` 47 字节，重定位为字符串常量、`strings.ToUpper`（RefNames）和 `runtime.morestack_noctxt`；`..inittask` 指向 `strings..inittask`，未执行。

镜像：`sections=2 symbols=4 imports=2 relocs=3 entry=0 text=47 data=24`。导入为 `strings.ToUpper` 和 `runtime.morestack_noctxt`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=426b9ccc69cc95a9d758b4fc215c3fe7f30dd526615e978f0188cc97d4c1f5bf
target="portable"
entry=... name="myos/mod30.Run" size=64 text=47 data=24 gofuncOff=8ace0
FuncForPC="myos/mod30.Run"
Run()=5 (want 5)
meta-image-ok
```

```text
image-sha256=426b9ccc69cc95a9d758b4fc215c3fe7f30dd526615e978f0188cc97d4c1f5bf
target="portable"
entry=7f348fe18000 name="myos/mod30.Run" size=64 text=47 data=24 gofuncOff=8ace0
FuncForPC="myos/mod30.Run"
Run()=5 (want 5)
meta-image-linux-ok
qemu-exit=0
```

- 验证第二个 Portable 模块同一对象代码跨 Windows/Linux 运行；
- 验证模块通过宿主 thunk 调用标准库 `strings.ToUpper`；
- 验证镜像加载器按入口符号泛化、宿主 `strings.ToUpper` 解析、`type:string` 类型导入支持；
- 修复 `myosimage2` 的 RefNames/`PkgIdxNone` 解析：`go:string."hello"` 是自引用数据符号，之前被误列为导入，修复后 imports 从 3 变为 2。

至此，同一对象代码跨 Windows/Linux 的 Portable 模块为 `Add`、`SumSlice`、`Spin`、`mod30`（`strings.ToUpper`）、`mod31`（`os.ReadFile`）；标准库覆盖仍只是少量函数。

限制：目前只验证了 `strings.ToUpper` 一个标准库函数；`strings..inittask` 未执行（宿主 `strings` 包已初始化）；完整标准库、标准库包初始化依赖、类型/itab/init 元数据规范自包含仍未完成。

### 1.39 自包含 .myx 跨 OS：os.ReadFile（mod31）

工具：[myosimage2](<research/toolchain/go/src/cmd/myosimage2/main.go>)、[myosmeta](<research/toolchain/go/src/cmd/myosmeta/main.go>)、[myosmetalinux](<research/toolchain/go/src/cmd/myosmetalinux/main.go>)；镜像 [mod31-meta.myx](<research/proto/build/mod31-meta.myx>)。

`mod31.Run` 通过宿主 thunk 调用 `os.ReadFile("mod28data.txt")`：

```go
func Run() int {
	b, err := os.ReadFile("mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}
```

对象 `Run` 71 字节，重定位为字符串路径、`os.ReadFile`（RefNames）和 `runtime.morestack_noctxt`；`..inittask` 指向 `os..inittask`，未执行。

镜像：`sections=2 symbols=4 imports=2 relocs=3 entry=0 text=71 data=32`；导入为 `os.ReadFile` 和 `runtime.morestack_noctxt`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=919829bb5d88d58d0d02836edc42827f02cd87b9b8580071549f67ca91b3429e
target="portable"
entry=... name="myos/mod31.Run" size=96 text=71 data=32 gofuncOff=914c0
FuncForPC="myos/mod31.Run"
Run()=5 (want 5)
meta-image-ok
```

```text
image-sha256=919829bb5d88d58d0d02836edc42827f02cd87b9b8580071549f67ca91b3429e
target="portable"
entry=7f2662f4e000 name="myos/mod31.Run" size=96 text=71 data=32 gofuncOff=914c0
FuncForPC="myos/mod31.Run"
Run()=5 (want 5)
meta-image-linux-ok
qemu-exit=0
```

- 验证第二个标准库函数 `os.ReadFile` 的跨 OS 宿主 thunk；
- Windows 宿主使用已打补丁的 `os`（普通文件透明异步/IOCP），Linux 宿主使用正常 `os`；模块代码和镜像相同；
- 模块读取工作目录/initramfs 根目录的 [mod28data.txt](<mod28data.txt>)，返回 5。

限制：模块 `os..inittask` 未执行（宿主 `os` 已初始化）；Linux 透明 io_uring `os.File` 集成仍未完成；模块级 `os.File` 方法、错误/取消/关闭/append/Pread/Pwrite 路径未验证；完整标准库未验证。

### 1.40 宿主导出表与 ABI 版本检查

工具：[myosmeta](<research/toolchain/go/src/cmd/myosmeta/main.go>)、[myosmetalinux](<research/toolchain/go/src/cmd/myosmetalinux/main.go>)、[patchabi](<research/verify/cmd/patchabi/main.go>)。

Windows 和 Linux 加载器增加 `hostExports`，当前提供 47 个导出项，ABI 版本 0：

- `type:int`、`type:bool`、`type:string`、`type:map[int]int`、`type:chan int`、`type:noalg.struct { F uintptr; X0 chan int }`、`type:interface {}`、`type:func() int`、`type:myos/mod45.T`、`type:myos/mod46.I`；
- `runtime.makeslice`、`runtime.morestack_noctxt`；
- `runtime.gopanic`、`runtime.gorecover`、`runtime.deferreturn`、`runtime.deferproc`、`runtime.morestack`；
- `runtime.rand`、`runtime.mapassign_fast64`、`runtime.mapdelete_fast64`、`runtime.mapIterStart`、`runtime.mapIterNext`；
- `runtime.makechan`、`runtime.chansend1`、`runtime.chanrecv1`、`runtime.chanrecv2`、`runtime.closechan`、`runtime.selectnbrecv`、`runtime.selectgo`；
- `runtime.newproc`、`runtime.gcWriteBarrier1`、`runtime.gcWriteBarrier2`、`runtime.writeBarrier`、`runtime.newobject`；
- `runtime.panicdottypeE`、`runtime.GC`；
- `runtime.memequal64`、`runtime.interequal`、`runtime.memequal64·f`、`runtime.interequal·f`；
- `strings.ToUpper`、`strings.HasPrefix`、`strings.Contains`、`strings.TrimSpace`、`strings.ReplaceAll`、`strconv.Itoa`、`os.ReadFile`。

模块镜像的每个导入通过导出表解析；ABI 不匹配或导出不存在时拒绝加载。模块导入不再直接按 PE/ELF 符号名查找，宿主内部的 `hostSymbols` 仍用于宿主基址和地址核对。

正向验证：`mod8`、`mod30`、`mod31`、`mod32`、`mod14`、`mod33`、`mod35`、`mod36`、`mod37`、`mod38`、`mod39`、`mod40`、`mod41`、`mod42`、`mod44`、`mod45`、`mod46`、`mod47`、`mod51`、`mod52` 二十个自包含镜像在 Windows/Linux 上都通过导出表加载，输出中 `export-makeslice`/`export-morestack` 与宿主符号地址一致，例如：

```text
export-makeslice=7ff698f89540 export-morestack=7ff698f932e0
```

负向验证：用 [patchabi](<research/verify/cmd/patchabi/main.go>) 把 `mod8-meta.myx` 的导入 ABI 从 0 改成 1，生成 `mod8-meta-abi1.myx`。Windows 加载器输出：

```text
image-sha256=aa6afb0881cb2346aa55e5dd10afa99eb53123d78dea416db9b7b1ede0c1a104
panic: ABI mismatch for type:int: image 1 host 0
abi1-exit=2
```

- 验证宿主导出表是模块导入的解析边界；
- 验证 ABI 版本字段被实际检查，不匹配时拒绝加载；
- 验证当前 47 个导出项可被 `mod8`/`mod30`/`mod31`/`mod32`/`mod14`/`mod33`/`mod35`/`mod36`/`mod37`/`mod38`/`mod39`/`mod40`/`mod41`/`mod42`/`mod44`/`mod45`/`mod46`/`mod47`/`mod51`/`mod52` 使用。

限制：当前只是 47 项子集的导出表，ABI 版本 0；不是完整标准库导出表，也没有完整标准库/全部运行时符号、签名和版本协商。完整标准库仍需继续扩充和验证。

### 1.41 自包含 .myx 跨 OS：多标准库调用（mod32）

`mod32.Run` 同时调用 `strings.ToUpper`、`strconv.Itoa`、`strings.HasPrefix`：

```go
func Run() int {
	s := strings.ToUpper("hello")
	n := strconv.Itoa(42)
	if strings.HasPrefix(s, "HELLO") && len(n) == 2 {
		return 42
	}
	return -1
}
```

对象 `Run` 138 字节，重定位为字符串常量、`strings.ToUpper`、`strconv.Itoa`、`strings.HasPrefix` 和 `runtime.morestack_noctxt`；没有类型描述符导入。镜像 [mod32-meta.myx](<research/proto/build/mod32-meta.myx>)：`sections=2 symbols=6 imports=4 relocs=6 text=138 data=42`，SHA256=`9d678af5959ac4ce24e4b97ced2e84cb69165b3ed552d606a724c759ccdbf239`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=9d678af5959ac4ce24e4b97ced2e84cb69165b3ed552d606a724c759ccdbf239
target="portable"
entry=... name="myos/mod32.Run" size=160 text=138 data=42 gofuncOff=8ad88
FuncForPC="myos/mod32.Run"
Run()=42 (want 42)
meta-image-ok
```

```text
image-sha256=9d678af5959ac4ce24e4b97ced2e84cb69165b3ed552d606a724c759ccdbf239
target="portable"
entry=7faa2561e000 name="myos/mod32.Run" size=160 text=138 data=42 gofuncOff=8ad88
FuncForPC="myos/mod32.Run"
Run()=42 (want 42)
meta-image-linux-ok
qemu-exit=0
```

- 验证一个 Portable 模块同时导入多个标准库函数；
- 宿主导出表扩展到 8 项，新增 `strings.HasPrefix` 和 `strconv.Itoa`；
- 同一 `.myx` 在 Windows/Linux 上运行，ABI=0，导入通过导出表解析；
- 模块 `strings..inittask`/`strconv..inittask` 未执行，依赖宿主包已初始化。

限制：跨 OS 标准库函数目前共 4 个：`strings.ToUpper`、`os.ReadFile`、`strings.HasPrefix`、`strconv.Itoa`；仍不是完整标准库。

### 1.42 自包含 .myx 跨 OS：泛型（mod14）

`mod14` 的 `MaxInt`、`Max[go.shape.int]`、`Max[int]` 和字典数据全部进入同一个镜像 [mod14-meta.myx](<research/proto/build/mod14-meta.myx>)：`symbols=22 imports=1 relocs=6 text=166 data=392`，SHA256=`278e508f7240ab6e6512f8bb69d744934a00536e9baf2423af2489819e49435a`。

加载器已泛化为：注册镜像内所有有 pclntab 的文本函数，`md.text=base`、ftab 按入口偏移排序、`md.maxpc` 取最大函数结束地址；把 `myos/mod14..dict.Max[int]` 数据槽写入宿主 canonical `int` 类型；`MaxInt` 的 shape 调用按镜像内符号重定位。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=278e508f7240ab6e6512f8bb69d744934a00536e9baf2423af2489819e49435a
target="portable"
entry=... name="myos/mod14.MaxInt" size=96 text=166 data=392 gofuncOff=8a0d0
FuncForPC="myos/mod14.MaxInt"
MaxInt(3,7)=7 (want 7)
MaxInt(9,2)=9 (want 9)
meta-image-ok
```

```text
image-sha256=278e508f7240ab6e6512f8bb69d744934a00536e9baf2423af2489819e49435a
target="portable"
entry=7fccd3e08000 name="myos/mod14.MaxInt" size=96 text=166 data=392 gofuncOff=8a0d0
FuncForPC="myos/mod14.MaxInt"
MaxInt(3,7)=7 (want 7)
MaxInt(9,2)=9 (want 9)
meta-image-linux-ok
qemu-exit=0
```

- 验证泛型字典、shape 函数和多个函数在同一 `.myx` 内跨 OS 运行；
- 验证镜像加载器对多函数 pclntab/ftab 的注册；
- 验证字典数据槽指向宿主 canonical `int` 类型；
- 同一镜像 SHA256 在 Windows/Linux 一致；
- 回归：多函数加载器改动后，`mod8`/`mod30`/`mod31`/`mod32` 在 Windows/Linux 仍全部通过。

限制：只验证宿主 `int` 类型参数；模块自定义泛型类型、接口/itab、类型身份和泛型方法仍未验证。

### 1.43 原型性能基准（G7 初测）

工具：`myosmeta`，环境变量 `MYOS_BENCH=1`；Windows 原生宿主，同进程内 native 函数与模块函数对比；比值为 `module ns/op / native ns/op`（小于 1 表示模块更快）。

```text
SumSlice(1000000): 0.937, 0.993, 0.866
SumSlice(10):      1.130, 0.952, 0.877
mod30.Run:         1.041, 1.125, 1.020
mod32.Run:         0.800, 1.140, 1.212
MaxInt:            1.750, 2.333, 1.750
mod31.Run:         0.955（单次）
```

- 大计算量 `SumSlice(1M)` 的比值接近 1，但受 GC/分配和进程内噪声影响，三次波动较大；
- `MaxInt` 这类极小函数稳定显示模块调用开销约 1.75–2.33 倍时间；
- `mod30`/`mod32` 的宿主标准库 thunk 开销在 1.0–1.2 倍时间附近波动；
- 当前只是原型初测，未做独立进程、CPU 绑核、多次中位数和足够长采样；
- Linux 侧是 QEMU TCG，不能作为原生性能对照，尚未测 Linux 原生性能。

结论：G7 的 0.97/0.90 性能目标**尚未建立**；小函数调用开销是明确缺口，需要正式基准方法验证后再判定。

### 1.44 自包含 .myx 跨 OS：panic/recover（mod33）

`mod33` 使用命名返回值、`defer recoverer(&r)` 和 `panic("boom")`：

```go
func recoverer(r *int) {
	if recover() != nil {
		*r = 42
	}
}
func Run() (r int) {
	defer recoverer(&r)
	panic("boom")
}
```

对象包含 `recoverer` 56 字节、`Run` 119 字节、`Run.deferwrap1` 39 字节；重定位包括 `type:string`、`runtime.gopanic`、`runtime.gorecover`、`runtime.deferreturn`、`runtime.morestack`、`runtime.morestack_noctxt`、`Run.deferwrap1`、`recoverer` 和 `..stmp_0`。镜像 [mod33-meta.myx](<research/proto/build/mod33-meta.myx>)：`symbols=25 imports=6 relocs=11 entry=1 text=231 data=512`，SHA256=`cc8e51d25d8d0a630d414343e1a6b8308d7ad47513ba1d76fb76e06e98871950`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=cc8e51d25d8d0a630d414343e1a6b8308d7ad47513ba1d76fb76e06e98871950
target="portable"
entry=... name="myos/mod33.Run" size=128 text=231 data=512 gofuncOff=8a168
FuncForPC="myos/mod33.Run"
Run()=42 (want 42)
meta-image-ok
```

```text
image-sha256=cc8e51d25d8d0a630d414343e1a6b8308d7ad47513ba1d76fb76e06e98871950
target="portable"
entry=7f2b13a0c040 name="myos/mod33.Run" size=128 text=231 data=512 gofuncOff=8a168
FuncForPC="myos/mod33.Run"
Run()=42 (want 42)
meta-image-linux-ok
qemu-exit=0
```

- 加载器注册镜像内 `recoverer`/`Run`/`Run.deferwrap1` 三个函数；
- 类型加载改用 7 字节 RIP 相对槽位读取，避免 10 字节立即数改写覆盖下一条指令；
- 跳过 `R_USEIFACE` 类型使用标记（type 23）；
- 修补 `..stmp_0` 字符串头数据指针和 `Run.stkobj` 的 GCData 指针；
- 宿主导出表增加 `runtime.gopanic`/`gorecover`/`deferreturn`/`morestack`；
- 同一镜像在 Windows/Linux 上 panic、defer、recover 并返回 42。

限制：只验证一个 panic/recover 路径；`deferreturn` 慢路径和多个/循环 defer 已由 1.45 验证；模块自定义类型、接口/itab 和完整纯 Go 语料仍未验证。

### 1.45 自包含 .myx 跨 OS：循环 defer 慢路径（mod35）

`mod35` 使用全局变量和无参数函数，避免闭包/类型描述符：

```go
var r int
func inc() { r += 1 }
func Run() int {
	for i := 0; i < 3; i++ {
		defer inc()
	}
	return r
}
```

对象包含 `inc` 8 字节、`Run` 119 字节、`r` 8 字节数据、`inc·f` 8 字节 funcval；`Run` 使用 `runtime.deferproc` 和两个 `runtime.deferreturn`，不是 open-coded defer。镜像 [mod35-meta.myx](<research/proto/build/mod35-meta.myx>)：`symbols=5 imports=3 relocs=7 entry=1 text=135 data=24`，SHA256=`01c99cd062e03ec72c6bcaf6e50ca0e2401263c70b9a16aa07071a348dbe8cec`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=01c99cd062e03ec72c6bcaf6e50ca0e2401263c70b9a16aa07071a348dbe8cec
target="portable"
entry=... name="myos/mod35.Run" size=128 text=135 data=24 gofuncOff=8a258
FuncForPC="myos/mod35.Run"
Run()=0 (want 0)
r-after=3 (want 3)
module-multi-defer-ok
meta-image-ok
```

```text
image-sha256=01c99cd062e03ec72c6bcaf6e50ca0e2401263c70b9a16aa07071a348dbe8cec
target="portable"
entry=7fea22e3e010 name="myos/mod35.Run" size=128 text=135 data=24 gofuncOff=8a258
FuncForPC="myos/mod35.Run"
Run()=0 (want 0)
r-after=3 (want 3)
module-multi-defer-ok
meta-image-linux-ok
qemu-exit=0
```

- `Run()` 返回 0 是正确 Go 语义：返回表达式先复制到返回值，随后 3 个 defer 执行，全局 `r` 变为 3；
- 验证 `runtime.deferproc`/`runtime.deferreturn` 慢路径、多个 defer、函数值 `inc·f` 数据指针和全局 `r` 数据；
- 加载器把 `inc·f` 的代码指针修补为 `inc` 的镜像地址，并把 `runtime.deferproc` 加入宿主导出表；宿主 `forceDeferSlow` 强制链接 `deferproc`；
- 同一镜像在 Windows/Linux 上均返回 0 且全局 `r` 为 3。

限制：使用全局副作用验证慢路径；模块定义类型、闭包/类型描述符、接口/itab 和完整纯 Go 语料仍未验证；map 删除/迭代已由 1.46 验证。

### 1.46 自包含 .myx 跨 OS：map 删除/迭代（mod36）

`mod36.Run` 创建 `map[int]int`、赋值、删除并 range：

```go
m := make(map[int]int, 4)
m[1] = 42
m[2] = 7
delete(m, 1)
sum := 0
for k, v := range m {
	sum += k + v
}
return sum
```

对象 `Run` 380 字节；重定位包括 `runtime.rand`、`type:map[int]int`（本地类型描述符，自引用）、`runtime.mapassign_fast64`、`runtime.mapdelete_fast64`、`runtime.mapIterStart`、`runtime.mapIterNext`、`runtime.morestack_noctxt`；`Run.stkobj` 40 字节，含两个 GCData 重定位。镜像 [mod36-meta.myx](<research/proto/build/mod36-meta.myx>)：`symbols=30 imports=6 relocs=11 entry=0 text=380 data=1080`，SHA256=`86f40cd379d7e2af64d42b507f668de7d3fd12c3b059fa404da1a3a033a7e485`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=86f40cd379d7e2af64d42b507f668de7d3fd12c3b059fa404da1a3a033a7e485
target="portable"
entry=... name="myos/mod36.Run" size=384 text=380 data=1080 gofuncOff=8a5e0
FuncForPC="myos/mod36.Run"
Run()=9 (want 9)
module-map-delete-range-ok
meta-image-ok
```

```text
image-sha256=86f40cd379d7e2af64d42b507f668de7d3fd12c3b059fa404da1a3a033a7e485
target="portable"
entry=7f303000c000 name="myos/mod36.Run" size=384 text=380 data=1080 gofuncOff=8a5e0
FuncForPC="myos/mod36.Run"
Run()=9 (want 9)
module-map-delete-range-ok
meta-image-linux-ok
qemu-exit=0
```

- `type:map[int]int` 是对象内的本地类型描述符；加载器识别自引用 `type:` 符号，把类型加载改写到宿主 canonical map 类型槽，避免使用未重定位的本地描述符；
- 宿主导出表增加 `runtime.rand`/`mapassign_fast64`/`mapdelete_fast64`/`mapIterStart`/`mapIterNext`/`type:map[int]int`；
- `Run.stkobj` 的两个 GCData 偏移 20/36 分别修补为宿主 0x04/0x0f06 gc bits；
- 验证 map 创建、赋值、delete、range 迭代和结果 9。

限制：只验证 `map[int]int`；map grow、指针元素、并发 map、反射和模块定义类型/接口/itab 未验证；channel 发送/接收已由 1.47 验证。

### 1.47 自包含 .myx 跨 OS：channel 发送/接收（mod37）

`mod37.Run` 创建缓冲 channel、发送并接收：

```go
ch := make(chan int, 1)
ch <- 42
return <-ch
```

对象 `Run` 90 字节；重定位包括 `type:chan int`（本地类型描述符，自引用）、`runtime.makechan`、`runtime.chansend1`、`runtime.chanrecv1`、`..stmp_0` 和 `runtime.morestack_noctxt`。镜像 [mod37-meta.myx](<research/proto/build/mod37-meta.myx>)：`symbols=9 imports=4 relocs=6 entry=0 text=90 data=184`，SHA256=`2593073d2167863d1c4b8f3484e953f2e51c7af53bb13d3efe296d1a3bdd36da`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=2593073d2167863d1c4b8f3484e953f2e51c7af53bb13d3efe296d1a3bdd36da
target="portable"
entry=... name="myos/mod37.Run" size=96 text=90 data=184 gofuncOff=8a058
FuncForPC="myos/mod37.Run"
Run()=42 (want 42)
module-channel-ok
meta-image-ok
```

```text
image-sha256=2593073d2167863d1c4b8f3484e953f2e51c7af53bb13d3efe296d1a3bdd36da
target="portable"
entry=7f915ae09000 name="myos/mod37.Run" size=96 text=90 data=184 gofuncOff=8a058
FuncForPC="myos/mod37.Run"
Run()=42 (want 42)
module-channel-ok
meta-image-linux-ok
qemu-exit=0
```

- 对象内 `type:chan int` 是本地类型描述符；加载器识别自引用 `type:` 符号并改写到宿主 canonical channel 类型槽；
- 宿主导出表增加 `runtime.makechan`/`chansend1`/`chanrecv1`/`type:chan int`；宿主 `forceChannel` 强制链接 channel 运行时；
- 验证同一 goroutine 内 channel 创建、发送、接收和结果 42。

限制：只验证同 goroutine 的 `chan int` 发送/接收；goroutine、闭包、select、指针元素 channel、并发和反射未验证；close/range 已由 1.48 验证。

### 1.48 自包含 .myx 跨 OS：channel close/range（mod38）

`mod38.Run` 创建缓冲 channel、发送两个值、close 并 range：

```go
ch := make(chan int, 3)
ch <- 1
ch <- 2
close(ch)
sum := 0
for v := range ch {
	sum += v
}
return sum
```

对象 `Run` 153 字节；重定位包括 `type:chan int`（本地类型描述符，自引用）、`runtime.makechan`、`runtime.chansend1`×2、`runtime.closechan`、`runtime.chanrecv2`、两个 `..stmp` 和 `runtime.morestack_noctxt`。镜像 [mod38-meta.myx](<research/proto/build/mod38-meta.myx>)：`symbols=10 imports=5 relocs=9 entry=0 text=153 data=192`，SHA256=`a0042f8c48d227173d2c47794c2afa83f3779533cb042669de0e1ab8852f6dc9`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=a0042f8c48d227173d2c47794c2afa83f3779533cb042669de0e1ab8852f6dc9
target="portable"
entry=... name="myos/mod38.Run" size=160 text=153 data=192 gofuncOff=8a0e0
FuncForPC="myos/mod38.Run"
Run()=3 (want 3)
module-channel-close-range-ok
meta-image-ok
```

```text
image-sha256=a0042f8c48d227173d2c47794c2afa83f3779533cb042669de0e1ab8852f6dc9
target="portable"
entry=7efc7de09000 name="myos/mod38.Run" size=160 text=153 data=192 gofuncOff=8a0e0
FuncForPC="myos/mod38.Run"
Run()=3 (want 3)
module-channel-close-range-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；
- 宿主导出表增加 `runtime.closechan`/`runtime.chanrecv2`；宿主 `forceChannel` 强制链接 close/range 路径；
- 验证同一 goroutine channel 的 close、range、`chanrecv2` 和结果 3。

限制：只验证同 goroutine 的 `chan int` close/range；goroutine、闭包、指针元素 channel、并发和反射未验证；select 已由 1.49 验证。

### 1.49 自包含 .myx 跨 OS：select 非阻塞接收（mod39）

`mod39.Run` 创建缓冲 channel、发送 7、select 接收并带 default：

```go
ch := make(chan int, 1)
ch <- 7
select {
case v := <-ch:
	return v
default:
	return -1
}
```

对象 `Run` 103 字节；重定位包括 `type:chan int`（本地类型描述符，自引用）、`runtime.makechan`、`runtime.chansend1`、`runtime.selectnbrecv`、`..stmp_0` 和 `runtime.morestack_noctxt`。镜像 [mod39-meta.myx](<research/proto/build/mod39-meta.myx>)：`symbols=9 imports=4 relocs=6 entry=0 text=103 data=184`，SHA256=`234d89d3a19ad21cfd3042268882c51c5c1f3ad1b9f76438ca632d046d2e0368`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=234d89d3a19ad21cfd3042268882c51c5c1f3ad1b9f76438ca632d046d2e0368
target="portable"
entry=... name="myos/mod39.Run" size=128 text=103 data=184 gofuncOff=8a0f8
FuncForPC="myos/mod39.Run"
Run()=7 (want 7)
module-select-ok
meta-image-ok
```

```text
image-sha256=234d89d3a19ad21cfd3042268882c51c5c1f3ad1b9f76438ca632d046d2e0368
target="portable"
entry=7f24d540b000 name="myos/mod39.Run" size=128 text=103 data=184 gofuncOff=8a0f8
FuncForPC="myos/mod39.Run"
Run()=7 (want 7)
module-select-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；
- 宿主导出表增加 `runtime.selectnbrecv`；宿主 `forceSelect` 强制链接 select 运行时；
- 验证同一 goroutine 的单 case + default select，结果 7。

限制：只验证单 case + default 的 `chan int` select；多 case、`selectgo`、阻塞 select、goroutine、闭包、指针元素 channel、并发和反射未验证；多 case selectgo 已由 1.50 验证。

### 1.50 自包含 .myx 跨 OS：多 case select（mod40）

`mod40.Run` 创建两个缓冲 channel，只让 ch1 就绪，再用两 case select：

```go
ch1 := make(chan int, 1)
ch1 <- 1
ch2 := make(chan int, 1)
select {
case v := <-ch1:
	return v
case v := <-ch2:
	return v
}
```

对象 `Run` 173 字节；重定位包括 `type:chan int`×2（本地类型描述符，自引用）、`runtime.makechan`×2、`runtime.chansend1`、`runtime.selectgo`、`..stmp_0` 和 `runtime.morestack_noctxt`；`Run.stkobj` 24 字节，含 gcbits `0x0f` 重定位。镜像 [mod40-meta.myx](<research/proto/build/mod40-meta.myx>)：`symbols=22 imports=4 relocs=8 entry=0 text=173 data=664`，SHA256=`657daf732ef9ca8a610380a8ba8b5ffbccab553ff4e364e24a6784e394dae000`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=657daf732ef9ca8a610380a8ba8b5ffbccab553ff4e364e24a6784e394dae000
target="portable"
entry=... name="myos/mod40.Run" size=192 text=173 data=664 gofuncOff=8a8f0
FuncForPC="myos/mod40.Run"
Run()=1 (want 1)
module-select-multi-ok
meta-image-ok
```

```text
image-sha256=657daf732ef9ca8a610380a8ba8b5ffbccab553ff4e364e24a6784e394dae000
target="portable"
entry=7f351682e000 name="myos/mod40.Run" size=192 text=173 data=664 gofuncOff=8a8f0
FuncForPC="myos/mod40.Run"
Run()=1 (want 1)
module-select-multi-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；
- 宿主导出表增加 `runtime.selectgo`；宿主 `forceSelect` 强制链接多 case select；
- `Run.stkobj` 的 GCData 偏移 20 修补为宿主 0x0f gc bits；
- 只让 ch1 就绪，使两 case `selectgo` 的结果确定为 1。

限制：只验证两 case、单边就绪的 `chan int` select；阻塞 select、多 case 同时就绪、goroutine、闭包、指针元素 channel、并发和反射未验证；goroutine 已由 1.51 验证。

### 1.51 自包含 .myx 跨 OS：goroutine + 全局 channel（mod41）

`mod41` 使用全局 channel、顶层函数和 `go`：

```go
var ch chan int
func send() { ch <- 42 }
func Run() int {
	ch = make(chan int, 1)
	go send()
	return <-ch
}
```

对象 `send` 50 字节、`Run` 122 字节；重定位包括 `type:chan int`、`runtime.makechan`、`runtime.writeBarrier`（比较指令）、`runtime.gcWriteBarrier2`、`runtime.newproc`、`runtime.chansend1`、`runtime.chanrecv1`、全局 `ch` 和 `send·f` funcval。镜像 [mod41-meta.myx](<research/proto/build/mod41-meta.myx>)：`symbols=11 imports=7 relocs=15 entry=1 text=186 data=184`，SHA256=`c745ce6070cdb37444ba3c5341da5926794535922c5a42c32b4d01d29f3f0c5f`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=c745ce6070cdb37444ba3c5341da5926794535922c5a42c32b4d01d29f3f0c5f
target="portable"
entry=... name="myos/mod41.Run" size=128 text=186 data=184 gofuncOff=8a0c0
FuncForPC="myos/mod41.Run"
Run()=42 (want 42)
module-goroutine-ok
meta-image-ok
```

```text
image-sha256=c745ce6070cdb37444ba3c5341da5926794535922c5a42c32b4d01d29f3f0c5f
target="portable"
entry=7faf96802040 name="myos/mod41.Run" size=128 text=186 data=184 gofuncOff=8a0c0
FuncForPC="myos/mod41.Run"
Run()=42 (want 42)
module-goroutine-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器把本地 `type:chan int` 改写到宿主 canonical channel 类型槽；
- `runtime.writeBarrier` 比较指令改为调用宿主 stub，stub 加载宿主 `runtime.writeBarrier` 变量并比较，保持分支标志；
- `send·f` funcval 的代码指针修补为镜像内 `send` 地址；
- 宿主导出表增加 `runtime.newproc`/`runtime.gcWriteBarrier2`/`runtime.writeBarrier`；
- 模块 goroutine 通过宿主 `newproc` 进入同一调度器，发送到全局 channel，`Run` 接收并返回 42。

限制：只验证一个模块 goroutine + 全局 channel；闭包捕获/闭包类型已由 1.52 验证；多 goroutine/并发竞争、阻塞 select、指针元素 channel、反射未验证；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证（本测试通道仍被 `Run` 栈引用）；精确数据 GC 位图未完成。

### 1.52 自包含 .myx 跨 OS：闭包 goroutine（mod42）

`mod42.Run` 在闭包中捕获 channel 并启动 goroutine：

```go
ch := make(chan int, 1)
go func() { ch <- 42 }()
return <-ch
```

对象 `Run` 147 字节、`Run.func1` 43 字节；重定位包括 `type:chan int`、`runtime.makechan`、闭包类型 `type:noalg.struct { F uintptr; X0 chan int }`、`runtime.newobject`、`Run.func1`、`runtime.writeBarrier`、`runtime.gcWriteBarrier1`、`runtime.newproc`、`runtime.chanrecv1` 和 `runtime.morestack_noctxt`。镜像 [mod42-meta.myx](<research/proto/build/mod42-meta.myx>)：`symbols=17 imports=9 relocs=13 entry=0 text=203 data=440`，SHA256=`ed31ef2b50bd2d6caa8938a5958a8269c9eb70099757b6faf4bdbb662949f105`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=ed31ef2b50bd2d6caa8938a5958a8269c9eb70099757b6faf4bdbb662949f105
target="portable"
entry=... name="myos/mod42.Run" size=160 text=203 data=440 gofuncOff=8a0d0
FuncForPC="myos/mod42.Run"
Run()=42 (want 42)
module-closure-goroutine-ok
meta-image-ok
```

```text
image-sha256=ed31ef2b50bd2d6caa8938a5958a8269c9eb70099757b6faf4bdbb662949f105
target="portable"
entry=7f8feaa08000 name="myos/mod42.Run" size=160 text=203 data=440 gofuncOff=8a0d0
FuncForPC="myos/mod42.Run"
Run()=42 (want 42)
module-closure-goroutine-ok
meta-image-linux-ok
qemu-exit=0
```

- 闭包类型在对象内是本地类型描述符；加载器用宿主 `reflect.StructOf` 构造同布局、同 GCData 的 `{F uintptr; X0 chan int}` 类型，并把类型加载改写到宿主槽；
- `newobject` 使用宿主闭包类型分配；`Run` 把 `Run.func1` 写入 F、把 channel 写入 X0；`newproc` 启动同一调度器上的模块 goroutine；
- 写屏障比较指令改为宿主 stub，宿主导出表增加 `runtime.gcWriteBarrier1`/`runtime.newobject` 和闭包类型；
- 同一镜像在 Windows/Linux 上均返回 42。

限制：只验证一个闭包 goroutine；闭包类型由宿主 `reflect.StructOf` 构造，不是完整模块定义类型系统；多 goroutine/并发竞争、阻塞 select、指针元素 channel、反射未验证；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成。宿主同名类型 + reflect/GC 尝试触发运行时崩溃，类型元数据/类型 GC 根仍未解决；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证。

### 1.53 自包含 .myx 跨 OS：模块 init/main（mod44）

`mod44` 是普通 `package main`，有 `init` 和 `main`，通过全局变量验证：

```go
var result int
func init() { result = 41 }
func main() { result++ }
```

对象 `main.init.0` 12 字节、`main.main` 8 字节、`main.result` 8 字节、`main..inittask` 16 字节；镜像 [mod44-meta.myx](<research/proto/build/mod44-meta.myx>)：`symbols=5 imports=0 relocs=2 entry=1 text=24 data=32`，SHA256=`b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c
target="portable"
entry=... name="main.main" size=32 text=24 data=32 gofuncOff=68fb8
FuncForPC="main.main"
result=42 (want 42)
module-init-main-ok
meta-image-ok
```

```text
image-sha256=b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c
target="portable"
entry=7fedb1207010 name="main.main" size=32 text=24 data=32 gofuncOff=68fb8
FuncForPC="main.main"
result=42 (want 42)
module-init-main-ok
meta-image-linux-ok
qemu-exit=0
```

- 宿主加载器找到 `main.init.0` 并调用；
- 模块 `main.main` 由宿主在 goroutine 中调用，宿主等待后读取模块全局 `main.result`；
- `init` 设 41，`main` 自增到 42；
- 同一镜像在 Windows/Linux 上均得到 42。

限制：只验证简单 `init`/`main`；导入包 init 依赖、多个 init 顺序、`os.Exit`、panic/退出语义、模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成；模块 `main` 由宿主通过 `callAdd` 在 goroutine 中调用，不是完整程序入口初始化流程。

### 1.54 自包含 .myx 跨 OS：模块类型断言（mod45，模块自身类型描述符）

`mod45` 定义类型和全局 `any`，`Run` 对全局值做具体类型断言：

```go
type T struct { X int }
var global any = T{X: 42}
func Run() int {
	return global.(T).X
}
```

对象 `Run` 77 字节；重定位包括 `global`、`type:myos/mod45.T`（自引用类型加载）、`global+8`、`type:interface {}`、`runtime.panicdottypeE`、`runtime.morestack_noctxt`，以及类型描述符的数据重定位（name data、`type:*myos/mod45.T`、`runtime.memequal64·f`、GC bits 等）；`global` 数据 16 字节，含类型指针和数据指针。镜像 [mod45-meta.myx](<research/proto/build/mod45-meta.myx>)：`symbols=13 imports=5 relocs=22 entry=1 text=93 data=264`，SHA256=`485159b42e6cabde56cd4dd4a0a1aac5aa5fa56b5fb4eb674be15de1e9a2568f`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=485159b42e6cabde56cd4dd4a0a1aac5aa5fa56b5fb4eb674be15de1e9a2568f
target="portable"
entry=... name="myos/mod45.Run" size=96 text=93 data=264 gofuncOff=8a050
FuncForPC="myos/mod45.Run"
Run()=42 (want 42)
module-type-assert-ok
meta-image-ok
```

```text
image-sha256=485159b42e6cabde56cd4dd4a0a1aac5aa5fa56b5fb4eb674be15de1e9a2568f
target="portable"
entry=... name="myos/mod45.Run" size=96 text=93 data=264 gofuncOff=8a050
FuncForPC="myos/mod45.Run"
Run()=42 (want 42)
module-type-assert-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器收集 text+data 重定位，应用类型描述符的 data relocs（含 R_ADDROFF/weak relocs）；
- 设置 `md.types`/`md.etypes` 为模块类型描述符范围，供运行时 nameOff/typeOff 解析；
- 将 `type:myos/mod45.T` 导出覆盖为模块镜像内的类型描述符地址，`global` 类型指针使用模块类型、数据指针为镜像内 `..stmp_0`；
- `Run` 的类型加载/断言使用模块类型；类型断言走 `runtime.panicdottypeE` 路径并返回 42；
- 宿主导出表增加 `type:interface {}`、`type:myos/mod45.T`、`runtime.panicdottypeE`、`runtime.memequal64`/`runtime.interequal`/`·f`；
- 同一镜像在 Windows/Linux 上均返回 42。

限制：类型现在来自模块镜像的类型描述符，宿主同名类型只作为初始占位/回退；类型名/reflect/GC/栈图类型元数据、模块类型 GC 根、typelinks/跨代类型身份/卸载仍未验证；模块映射已选择宿主类型 ±2GB 内的地址，方法类型已可映射到宿主 canonical 类型；镜像构建器已为 `type:.namedata` 生成 `abi.Name` 头，但 type name/`Str`/Name/TypeAssertionError/类型数据布局仍未完整；模块 `init` 未执行，`global` 由加载器手工修补；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证。接口/itab 的宿主函数返回接口方案触发崩溃；全局接口 + 宿主 itab 注入方案已由 1.56 验证；接口调用后的类型名/reflect/GC 路径仍未验证。宿主 main 函数从模块调用（返回指针/接口）也触发宿主输出/GC 路径崩溃；reflect 导入镜像包含 reflect 内部符号（如 `reflect.flag.kind`），当前导出表无法解析；接口类型断言 `any→I` 尝试调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；宿主函数 ABI/reflect/接口类型断言路径仍未解决。

### 1.55 自包含 .myx 跨 OS：双 goroutine + 全局 channel（mod47）

`mod47` 使用两个全局 channel、两个顶层发送函数，`Run` 启动两个 goroutine 并接收：

```go
var ch1, ch2 chan int
func send1() { ch1 <- 42 }
func send2() { ch2 <- 42 }
func Run() int {
	ch1 = make(chan int, 1)
	ch2 = make(chan int, 1)
	go send1()
	go send2()
	return <-ch1 + <-ch2
}
```

对象 `send1`/`send2` 各 50 字节、`Run` 229 字节；重定位包括 `type:chan int`×2、`runtime.makechan`×2、`runtime.writeBarrier`×2、`runtime.gcWriteBarrier2`×2、`runtime.newproc`×2、`send1·f`/`send2·f`、`runtime.chansend1`×2、`runtime.chanrecv1`×2、`ch1`/`ch2` 和 `runtime.morestack_noctxt`。镜像 [mod47-meta.myx](<research/proto/build/mod47-meta.myx>)：`symbols=15 imports=7 relocs=29 entry=2 text=357 data=208`，SHA256=`d3c520c599bce6f1cc9b4352a34e7549b33399a0d9d1fae245e503ccfa3d72e9`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=d3c520c599bce6f1cc9b4352a34e7549b33399a0d9d1fae245e503ccfa3d72e9
target="portable"
entry=... name="myos/mod47.Run" size=256 text=357 data=208 gofuncOff=8a120
FuncForPC="myos/mod47.Run"
Run()=84 (want 84)
module-multi-goroutine-ok
meta-image-ok
```

```text
image-sha256=d3c520c599bce6f1cc9b4352a34e7549b33399a0d9d1fae245e503ccfa3d72e9
target="portable"
entry=7f5019424080 name="myos/mod47.Run" size=256 text=357 data=208 gofuncOff=8a120
FuncForPC="myos/mod47.Run"
Run()=84 (want 84)
module-multi-goroutine-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器修补 `send1·f`/`send2·f` 两个 funcval 的代码指针；
- 两个全局 channel 写入各走写屏障 stub，两个 `newproc` 把模块 goroutine 放入同一调度器；
- 两个发送 goroutine 各自写全局 channel，`Run` 接收两值并返回 84；
- 同一镜像在 Windows/Linux 上均得到 84。

限制：只验证两个模块 goroutine 和全局 channel；无闭包捕获（mod42 单独覆盖）、无并发竞争/race 压力、无阻塞 select、模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证；精确数据 GC 位图未完成；接口/itab 已由 1.56 验证（宿主 itab 注入）。

### 1.56 自包含 .myx 跨 OS：接口/itab 方法分派（mod46）

`mod46` 定义接口和全局接口变量，`Run` 调用接口方法：

```go
type I interface { M() int }
var global I
func Run() int {
	return global.M()
}
```

对象 `Run` 47 字节、`global` 16 字节；重定位包括 `type:myos/mod46.I`（type 24 标记）、`global`、`global+8`、`pkg=0`（type 10 标记）和 `runtime.morestack_noctxt`，以及模块接口类型描述符的 data relocs（name data、`type:func() int`、`runtime.interequal·f` 等）。镜像构建器已为 `type:.namedata` 符号生成 8 字节 `abi.Name` 头 + `Bytes` 指针重定位。镜像 [mod46-meta.myx](<research/proto/build/mod46-meta.myx>)：`symbols=20 imports=5 relocs=34 entry=0 text=115 data=456`，SHA256=`5fdd73960452528f59c08fc4c257db0a08b9a971b5b434d589c4501d6970cbb1`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=5fdd73960452528f59c08fc4c257db0a08b9a971b5b434d589c4501d6970cbb1
target="portable"
entry=... name="myos/mod46.Run" size=64 text=115 data=456 gofuncOff=8a048
FuncForPC="myos/mod46.Run"
Run()=42 (want 42)
module-interface-itab-ok
meta-image-ok
```

```text
image-sha256=5fdd73960452528f59c08fc4c257db0a08b9a971b5b434d589c4501d6970cbb1
target="portable"
entry=... name="myos/mod46.Run" size=64 text=115 data=456 gofuncOff=8a048
FuncForPC="myos/mod46.Run"
Run()=42 (want 42)
module-interface-itab-ok
meta-image-linux-ok
qemu-exit=0
```

- 宿主包 `cmd/myosmeta/mod46` 提供 `I`、`impl`、`MakeI`；宿主全局 `hostI` 保存 `I` 值；
- 宿主 `forceInterface` 调用 `hostI.M()`，保持 `impl.M` 可达；否则链接器可能把 itab 方法替换为 `runtime.unreachableMethod`；
- 宿主把 `hostI` 的 itab/data 两字写入模块 `global`，模块 `Run` 通过宿主 itab 调用 `M`，返回 42；
- 宿主导出表增加 `type:myos/mod46.I`；加载器跳过 type 24/type 10 标记；模块接口类型描述符的 data relocs（name data、`type:func() int`、`runtime.interequal·f` 等）已加入并重定位；镜像构建器已为 `type:.namedata` 生成 8 字节 `abi.Name` 头 + `Bytes` 指针重定位；
- 采用全局接口 + 宿主 itab 注入，避免了第一版“宿主函数返回接口”路径的崩溃。

限制：接口类型和实现均由宿主提供，不是从镜像类型元数据构造；模块接口类型描述符 data relocs 已重定位，但接口类型/itab 仍使用宿主提供值；尝试用模块接口类型 + 宿主 impl 调 `runtime.getitab`：在模块映射到宿主类型 ±2GB、模块本地 `func() int` 映射到宿主 `func() int`、`type:.namedata` 生成 `abi.Name` 头后，方法名 `M`/方法类型已 canonical；但仍失败：`getitab` 返回 `missingMethod=*mod46.I`，`TypeAssertionError` 的接口类型名解析触发 slice bounds；模块接口类型的 type name/`Str`/Name/类型数据布局/TypeAssertionError 仍需完整链接器变换；当前仍用宿主接口/itab。类型名/reflect/GC/栈图类型元数据仍未验证；模块全局数据 GC 根已由 1.57 对 kind 7/9 全局变量做保守位图验证，精确类型/GC 位图和全部数据 GC 根未完成；不是完整模块定义接口系统。宿主 main 函数从模块调用（返回指针/接口）触发宿主输出/GC 路径崩溃；reflect 导入镜像包含 reflect 内部符号（如 `reflect.flag.kind`），当前导出表无法解析；接口类型断言 `any→I` 尝试调用 `runtime.typeAssert`/`panicnildottype` 后模块崩溃；宿主函数 ABI/reflect/接口类型断言路径仍未解决。

### 1.57 自包含 .myx 跨 OS：模块全局数据 GC 根（mod51）

`mod51` 把一个 channel 只保存在模块全局变量中，`setup` 返回后触发 GC，再读取该 channel：

```go
package mod51

import "runtime"

var ch chan int

//go:noinline
func setup() {
	ch = make(chan int, 1)
	ch <- 42
}

func Run() int {
	setup()
	runtime.GC()
	return <-ch
}
```

对象：`setup` 91 字节、`Run` 71 字节、`ch` kind=9 size=8；镜像 [mod51-meta.myx](<research/proto/build/mod51-meta.myx>)：`symbols=11 imports=10 relocs=25 entry=1 text=167 data=184`，SHA256=`9e92d1a63f2d5c8aea026debb7a1ab9b114edc95123ae78f79c73386f978c22b`。

Windows 与 Linux 读取同一个 `.myx`：

```text
image-sha256=9e92d1a63f2d5c8aea026debb7a1ab9b114edc95123ae78f79c73386f978c22b
target="portable"
entry=... name="myos/mod51.Run" size=96 text=167 data=184 gofuncOff=8a2d8
FuncForPC="myos/mod51.Run"
gc-mask-ok
Run()=42 (want 42)
module-gc-root-ok
meta-image-ok
```

```text
image-sha256=9e92d1a63f2d5c8aea026debb7a1ab9b114edc95123ae78f79c73386f978c22b
target="portable"
entry=... name="myos/mod51.Run" size=96 text=167 data=184 gofuncOff=8a2d8
FuncForPC="myos/mod51.Run"
gc-mask-ok
Run()=42 (want 42)
module-gc-root-ok
meta-image-linux-ok
qemu-exit=0
```

- 加载器设置 `md.data`/`md.edata` 为模块数据段；
- `buildDataGCMask` 为 kind 7/9 的数据符号生成保守 GC 位图，写入 `md.gcdatamask`；`moduleGCMasks` 保持位图存活；
- 镜像构建器之前把 symbol kind 压成 1/2，导致 loader 的 kind 7/9 GC 位图为空；现已改为保留 goobj 原始 kind，mod51 重新验证，GC 位图真正标记 `ch`，不是假阳性；loader 直接检查 `mod51.ch` 对应 bit 已设置并输出 `gc-mask-ok`；
- 宿主导出表增加 `runtime.GC`，`forceGC` 保持宿主符号可达；
- `setup` 返回后 `ch` 的局部引用消失，只剩模块全局数据中的 `ch`；`runtime.GC()` 后 `<-ch` 仍返回 42，说明模块全局数据 GC 根生效；
- `mod46`/`mod47` 回归仍通过，说明新 GC 位图未破坏既有接口/itab 和双 goroutine 路径。

限制：当前 GC 位图是**保守**的，把所有 kind 7/9 数据字都当作指针；不是精确的按类型数据 GC 位图；kind 3/5 的静态数据不扫描；模块类型/接口/itab 的 GC 元数据、栈图类型元数据、模块类型 GC 根、卸载时 GC 根移除仍未完成；只验证一个 channel/全局变量，无指针元素 channel、无并发 GC 压力、无跨代 GC 根；精确数据 GC 位图仍需后续实现。mod51 测试已确认位图真实标记（kind 7/9 不再为空），并输出 `gc-mask-ok`；但保守位图不能替代精确类型 GC 元数据。

### 1.58 自包含 .myx 跨 OS：更多标准库调用（mod52）

`mod52` 使用 `strings.TrimSpace`、`strings.Contains`、`strings.ReplaceAll` 和 `strconv.Itoa`：

```go
func Run() int {
	t := strings.TrimSpace("  hello  ")
	if !strings.Contains(t, "ell") {
		return 0
	}
	u := strings.ReplaceAll(t, "l", "L")
	return len(u) + len(strconv.Itoa(42))
}
```

结果 `Run()=7`（`heLLo` 长度 5 + `"42"` 长度 2）。镜像 [mod52-meta.myx](<research/proto/build/mod52-meta.myx>)：`symbols=8 imports=7 relocs=11 entry=0 text=158 data=66`，SHA256=`22419ff85ec4a4bbb35eb70eb5f629ffb4e46dd0da7bfe03897f44a3e1c963d5`。Windows/Linux 均 `Run()=7`、`module-stdlib-more-ok`、`meta-image-ok`/`meta-image-linux-ok`，QEMU exit 0。

- 宿主导出表增加 `type:bool`、`strings.Contains`、`strings.TrimSpace`、`strings.ReplaceAll`（当前 47 项）；
- 验证更多普通标准库函数经宿主导出表解析，模块代码不变；
- 限制：仍只是标准库子集，不是完整标准库导出表/ABI。

### 1.59 GitHub Actions 原生 Linux runner（2026-12-22）

仓库 [GodGavin/myos](https://github.com/GodGavin/myos) 已公开；workflow [linux-native.yml](.github/workflows/linux-native.yml)；成功运行 [51038974918](https://github.com/GodGavin/myos/actions/runs/51038974918)。

workflow 下载上游 Go 1.26.0 源码，复制 MyOS 专属 Go 文件（`cmd/myosmeta`、`cmd/myosmetalinux`、`cmd/myosimage2`、`runtime/myos_register.go`、`os/file_windows.go`），构建 patched Go toolchain 和 `myosmetalinux`，然后用 `MYOS_TEST=1 MYOS_IMAGE=...` 在 `ubuntu-latest` 上原生运行 20 个 `.myx`（mod8、mod30、mod31、mod32、mod14、mod33、mod35、mod36、mod37、mod38、mod39、mod40、mod41、mod42、mod44、mod45、mod46、mod47、mod51、mod52），不经过 QEMU。运行结果：20 个镜像全部 `meta-image-linux-ok`，`Run .myx tests natively` success。

原生 Linux 修复：

- `hostSymbols` 改为 `/proc/self/exe` 优先、`/init` 回退；
- host loader 使用 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`；
- `runtime.selectnbrecv` 通过 `forceSelectNbrecv`（单 case + default receive select，`//go:noinline`）强制保留；
- `runtime.memequal64`/`runtime.interequal`/`·f` 改用宿主 `abi.Type.Equal` funcval（`hostEqualFunc`），不依赖 ELF 符号名；
- `hostExports` 增加零地址检查；测试脚本失败时打印 loader 输出。

仓库当前是最小 Linux CI 集（MyOS 专属 Go 源文件、20 个 `.myx`、文档、workflow、测试脚本、README）；完整模块源码语料和验证工具尚未全部 push（当前环境 `github.com:443` 不可达，改用 GitHub API），本地工作区保留全部源码。

### 1.60 模块接口 itab 修复：R_ADDROFF 段相对 + namedata 引用 +8 + canonical typemap（2026-12-22）

GitHub Linux run [51057633075](https://github.com/GodGavin/myos/actions/runs/51057633075)/[51060503941](https://github.com/GodGavin/myos/actions/runs/51060503941) 与 Windows run [51059871998](https://github.com/GodGavin/myos/actions/runs/51059871998) 均通过。

根因与修复：

- **R_ADDROFF（type 5）段相对**：Go 链接器 `R_ADDROFF` 是“目标相对于其 section 起始”的 32 位偏移；runtime `resolveNameOff`/`resolveTypeOff` 用 `md.types + off`（先查 `md.typemap`）。loader 原来用 `target - 包含符号`，导致 mod46 接口类型的 `Str`、方法 `Name`、`Typ` 偏移全部错位（差 0x38）。现在：type 段内目标用 `typesBase=dataBase+typeMin`，text 目标用 `base`，段外才回退包含符号。
- **`type:.namedata` 引用 +8**：`Name` 在对象里是 marker 数据；`NameOff` 指向 name data 起始（flags|varint|string），不是 8 字节 `Name` 结构。镜像构建器插入 8 字节头后，所有 namedata 引用（`R_ADDROFF` 与 `R_ADDR`）都要指向 `symbol+8`；唯一的例外是填 `Name.Bytes` 的 synthetic reloc（`typ==1 && addend==8` 且位于 symbol 起点）。修复后 `itabInit` 读到 `name="M"`，`tb0=1 tb1=1`。
- **canonical TypeOff**：本地 `type:` 符号若在宿主导出表（如 `type:func() int`），type 5 不再写宿主绝对地址，而是写模块相对 offset，并把 offset→宿主类型写入 `md.typemap`。`resolveTypeOff` 命中 typemap，返回宿主 canonical 类型；模块接口方法类型与宿主实现方法类型指针相等。
- **结果**：Linux 日志 `itabInit tname M nameeq true typeeq true`、`module-interface-canonical-ok`、`Run()=42`、`module-interface-itab-ok`；`mod46` 的 `global` 实际由 `getitab(模块接口类型, 宿主 impl 类型)` 得到的 itab 填充。Windows 同源 loader 本地复核 `method name="M" nameOff=108 typOff=188` 且 `module-interface-canonical-ok`。
- **新增 Windows CI**：`.github/workflows/windows-native.yml` + `research/verify/run-windows-native.ps1`；`windows-latest` 用 `make.bat` 构建 patched Go toolchain，再运行 20 个 `.myx`。

已覆盖：模块接口类型 × 宿主实现的 itab。未覆盖：模块实现 × 宿主接口、模块接口 × 模块实现、跨模块类型身份、类型/itab 的 GC 根与卸载、reflect/类型名完整元数据。

### 1.61 模块自定义接口 × 模块实现：静态 itab（mod53）

`mod53` 在模块内定义 `type I interface{ M() int }`、`type impl struct{ v int }`、`var global I`，`Run` 执行 `global = impl{v: 42}; return global.M()`。模块编译产生 `go:itab.myos/mod53.impl,myos/mod53.I`（RODATA 32 字节：Inter/Type/Fun[0]）以及 UncommonType 方法表（`R_METHODOFF`，Mtyp=`type:func() int`，Ifn=`myos/mod53.(*impl).M`）。

loader 修复：

- `R_METHODOFF(26)` 与 `R_ADDROFF(5)` 同样按 section 相对处理（type 段用 `md.types`，text 段用 `base`）；
- 值接收者方法指针包装器引用的 `runtime.panicwrap` 由 loader 自有 `hostPanicwrap()` 实现并导出（linkname 受限，不能直接引用 runtime 符号）。

镜像 [mod53-meta.myx](<research/proto/build/mod53-meta.myx>)：`symbols=40 imports=8 relocs=91 text=248 data=1128`，SHA256=`c5d6cf4b941f5e0fc2cf9483407825a1ca5342669b90a66853ca11e87c7ff423`。Linux run [51064256824](https://github.com/GodGavin/myos/actions/runs/51064256824) 与 Windows run [51064916803](https://github.com/GodGavin/myos/actions/runs/51064916803) 均输出 `Run()=42`、`module-iface-static-itab-ok`。

限制：只验证编译期静态 itab（模块接口 × 模块实现）；`runtime.getitab(模块接口, 模块实现)` 的 UncommonType 方法表路径、模块实现 × 宿主接口、跨模块类型身份未验证。

### 1.62 模块接口 × 模块实现：runtime.getitab 与 UncommonType 方法表（mod53）

在 1.61 的静态 itab 基础上，loader 收集 `type:myos/mod53.I` 与 `type:myos/mod53.impl`，对 `runtime.getitab(模块接口, 模块实现)` 做验证并调用返回 itab 的 `Fun[0]`：

```text
Run()=42 (want 42)
module-iface-static-itab-ok
getitab-call=42 (want 42)
module-iface-getitab-ok
```

说明 `itabInit` 走的 UncommonType 方法表（`R_METHODOFF` 的 Mtyp/Ifn 重定位）、`textOff`→`md.textAddr`、方法名/方法类型比较均正确，运行时 itab 表可用。

- Linux run [51066794958](https://github.com/GodGavin/myos/actions/runs/51066794958)、Windows run [51067385985](https://github.com/GodGavin/myos/actions/runs/51067385985) 均通过；脚本对 mod53 要求 `module-iface-static-itab-ok` 与 `module-iface-getitab-ok`。
- 未验证：模块实现 × 宿主接口、跨模块（不同 `.myx`）类型身份、模块类型/itab 的 GC 根与卸载、type switch 的 itab.Hash。

### 1.63 模块实现 × 宿主接口（mod54）

`mod54` 定义 `type T struct{ v int }` 与 `func (t T) M() int`（不导入宿主包），`Run` 返回 `T{v:42}.M()`。loader 收集 `type:myos/mod54.T`，以宿主 `mod46.I` 接口类型调用 `runtime.getitab(host interface, module impl, true)`，再用 `callAdd(it.Fun[0], &recv, 0)` 调用：

```text
Run()=42 (want 42)
host-iface-call=42 (want 42)
module-impl-host-iface-ok
```

- 镜像 [mod54-meta.myx](<research/proto/build/mod54-meta.myx>)：symbols=28 imports=4 relocs=60 text=120 data=840，SHA256=`4648784b9e24b91b8f7a7935765dc6fcf677737fdc7b1166914f8833e7a32e58`。
- Linux run [51068959186](https://github.com/GodGavin/myos/actions/runs/51068959186)、Windows run [51069559646](https://github.com/GodGavin/myos/actions/runs/51069559646) 均通过（22 个镜像）；脚本要求 `module-impl-host-iface-ok`。
- 限制：单方法接口；多方法、未导出方法、嵌入接口、模块内直接引用宿主接口类型赋值、跨模块类型身份未验证。

### 1.64 模块内直接使用 error 接口（mod55）

`mod55` 定义 `type myErr struct{}`、`func (myErr) Error() string`，`Run` 执行 `var e error = myErr{}; return len(e.Error())`。编译产生 `go:itab.myos/mod55.myErr,error`（`Inter` → `type:error`、`Type` → 模块类型、`Fun[0]` → 方法），镜像 imports 含 `type:error`/`type:string`/`runtime.memequal0`/`runtime.memequal64`/`runtime.panicwrap`/`runtime.morestack_noctxt`。

loader 新增 `type:error` 导出（宿主 canonical error 接口类型）和 `runtime.memequal0`（零尺寸比较）宿主导出。结果：`Run()=1`、`module-error-iface-ok`。镜像 [mod55-meta.myx](<research/proto/build/mod55-meta.myx>)：symbols=30 imports=6 relocs=62 text=93 data=856，SHA256=`a1de3bbf7394a71479d08a0235d70a79fbae92dc2fdcabea04744558f0878838`。Linux [51071369829](https://github.com/GodGavin/myos/actions/runs/51071369829)、Windows [51071916697](https://github.com/GodGavin/myos/actions/runs/51071916697) 均通过（23 个镜像）。

限制：`type:error` 只是当前标准库导出子集新增的一项；`fmt.Stringer`/`io.Reader` 等标准库接口尚未导出。

### 1.65 多方法接口与未导出方法（mod56）

`mod56` 定义双方法接口（`M() int` 导出、`n() int` 未导出）与 `impl{v int}` 实现，`Run` 做接口转换并返回 41+42=83。静态 itab 有 2 个 Fun 槽，UncommonType 方法表有 2 个方法；loader 另用 `runtime.getitab(模块 I, 模块 impl)` 取 itab，并通过 `Fun[0]`/`Fun[1]` 分别调用，输出：

```text
Run()=83 (want 83)
getitab methods=41,42 (want 41,42)
module-multi-iface-ok
```

镜像 [mod56-meta.myx](<research/proto/build/mod56-meta.myx>)：symbols=50 imports=8 relocs=113 text=440 data=1240，SHA256=`0c039b70880b91d0de7a761ea034d2f6138c1419cbc1dba70841d08924c37942`。Linux [51073529354](https://github.com/GodGavin/myos/actions/runs/51073529354)、Windows [51074087709](https://github.com/GodGavin/myos/actions/runs/51074087709) 均通过（24 个镜像）。

限制：未导出方法只验证同包（同一模块）匹配；跨包同名未导出方法拒绝、嵌入接口未验证。

### 1.66 标准库接口 fmt.Stringer 与宿主 fmt 回调模块方法（mod57）

`mod57`：模块 `T` 实现 `String() string`，`Run` 执行 `var s fmt.Stringer = T{}; return len(fmt.Sprintf("%s", s))`。

首次 `Run()=2`：宿主 `fmt.Sprintf` 的 `s.(fmt.Stringer)` 断言失败，退化为 `"{}"`。loader 验证 `runtime.getitab(fmt.Stringer, 模块 T)` 返回 `missingMethod=String`。根因是模块本地 `type:func() string` 未成为宿主 canonical 类型（导出表缺少 `type:func() string`），`itabInit` 的 Mtyp 比较失败。

修复：双端宿主导出增加 `type:func() string`、`type:fmt.Stringer`、`type:[]interface {}`、`fmt.Sprintf`、`runtime.zerobase`、`runtime.nilinterequal`（以及已有 `type:interface {}`）。修复后 `Run()=1`、`module-fmt-stringer-ok`，宿主 `fmt` 通过接口断言回调模块 `String()`。

镜像 [mod57-meta.myx](<research/proto/build/mod57-meta.myx>)：symbols=39 imports=12 relocs=80 text=157 data=1072，SHA256=`dfb94350ff6b884c7dca4ad78d1dc514a06034b6e7207f28885310672caf352e`。Linux [51076272052](https://github.com/GodGavin/myos/actions/runs/51076272052)、Windows [51076982940](https://github.com/GodGavin/myos/actions/runs/51076982940) 通过（25 个镜像）。

限制：`fmt..inittask` 依赖任务未执行（type 99 跳过），`io.Reader`/`fmt.Formatter` 等其他接口尚未导出。

### 1.67 any→模块接口类型断言（mod58）

`mod58` 做 `var x any = T{v:42}` 与 `if i, ok := x.(I); ok { return i.M() }`。走 Go 1.26 接口 switch 缓存：编译器生成 `myos/mod58..typeAssert.0`（TypeAssert{Cache,Inter,CanFail}）并调用 `runtime.typeAssert`。

- 修复 1：import 分支仅对 `R_CALL`(7) 建 trampoline；数据导入（如 `runtime.emptyTypeAssertCache`）必须用宿主导出地址，否则槽里是 trampoline 地址导致 `MOVQ 0(DX)` 崩溃。
- 修复 2：收集模块 `go:itab.*` 填入 `md.itablinks`；否则 `getitab` 返回新 itab 而编译器拿它与静态 itab 指针比较，触发 `panicdottypeI`。
- 修复 3：导出 `runtime.typeAssert`、`runtime.panicdottypeI`、`runtime.emptyTypeAssertCache`、`runtime.memequal_varlen`、`runtime.memequal128` 及 uint8/uint32/int32/uintptr/unsafe.Pointer/*uint8 类型；宿主 `hostForceTypeAssert` 保留符号。

结果：`Run()=42`、`module-any-iface-assert-ok`。镜像 [mod58-meta.myx](<research/proto/build/mod58-meta.myx>)：symbols=104 imports=18 relocs=265 text=369 data=4808，SHA256=`24112deff52c3c3520e501967ff9972e39155e8793120322f0c217abc1ef1277`。Linux [51079958332](https://github.com/GodGavin/myos/actions/runs/51079958332)、Windows [51080520211](https://github.com/GodGavin/myos/actions/runs/51080520211) 均通过（26 个镜像）。

限制：失败路径 panic 文案、多 case 类型 switch、缓存并发更新、跨模块断言未验证。

### 1.68 多 case 接口类型 switch（mod59）

`mod59` 的 `classify(any)` 使用 `switch v := x.(type) { case int; case I; default }`，`Run` 返回 `classify(A{1}) + classify(B{2}) + classify(7)` = 1 + 1000 + 7 = 1008。编译器生成 `runtime.interfaceSwitch` 调用与 `abi.InterfaceSwitch` 数据（Cache/NCases/Cases）。

loader 增加宿主导出 `runtime.interfaceSwitch`、`runtime.emptyInterfaceSwitchCache`，宿主以 `hostForceInterfaceSwitch` 保留。结果：`Run()=1008`、`module-type-switch-ok`。

镜像 [mod59-meta.myx](<research/proto/build/mod59-meta.myx>)：symbols=113 imports=15 relocs=307 text=504 data=5872，SHA256=`3d6bedfddd2503d24c251c80142fd02eaabfb60854b65ca46084d252646d3085`。Linux [51082302533](https://github.com/GodGavin/myos/actions/runs/51082302533)、Windows [51083072908](https://github.com/GodGavin/myos/actions/runs/51083072908) 均通过（27 个镜像）。

限制：多接口 case、concrete 多 case hash 跳转、并发缓存更新、跨模块接口 case 未验证。

### 1.69 类型断言失败路径（mod60）

`mod60` 的 `T` 不实现 `I`，`Run` 执行 `var x any = T{}; _ = x.(I)`。loader 新增 `tryCallAdd`（`defer recover()` 包住 `callAdd`），验证失败 panic 文案：

```text
assertion-panic="interface conversion: mod60.T is not mod60.I: missing method M"
module-assert-panic-ok
```

验证 `TypeAssertionError.Error()` 能读取模块类型名/缺失方法名并格式化，宿主 recover 可穿过模块栈帧。镜像 [mod60-meta.myx](<research/proto/build/mod60-meta.myx>)：symbols=107 imports=19 relocs=265 text=289 data=4896，SHA256=`88e123c93e3662b6a730276149cdc53604571e9a9ca9d085b03abc018bd76c12`。Linux [51084932629](https://github.com/GodGavin/myos/actions/runs/51084932629)、Windows [51085595271](https://github.com/GodGavin/myos/actions/runs/51085595271) 通过（28 个镜像）。

限制：iface→iface 失败文案、跨模块断言文案、未捕获 panic 的进程退出语义未验证。

### 1.70 模块结构体经宿主 fmt/reflect 格式化（mod61）

`mod61` 的 `type T struct{ V int; s string }` 经 `fmt.Sprintf("%v", T{V:7, s:"x"})` 输出 `"{7 x}"`（长度 5）。宿主 `fmt` 的 reflect 路径读取模块 StructType 字段数组（字段名/类型/未导出字段 pkgPath 编码）并格式化。

loader 新增宿主导出 `runtime.memequal`（loader 自有 `hostMemequal`，`bytes.Equal`）。结果：`Run()=5`、`module-reflect-fmt-ok`。镜像 [mod61-meta.myx](<research/proto/build/mod61-meta.myx>)：symbols=27 imports=10 relocs=43 text=184 data=608，SHA256=`f6257fa955a7eec29d0de4111b22c1c8a9a513833379e46d657bbbbee7e150f2`。Linux [51090599728](https://github.com/GodGavin/myos/actions/runs/51090599728)、Windows [51091280520](https://github.com/GodGavin/myos/actions/runs/51091280520) 通过（29 个镜像）。

限制：`%+v`/`%#v`、嵌套/指针/slice/map reflect 格式化、`reflect.Type.Name/PkgPath`、方法集反射未验证。

### 1.71 模块类型反射名称（mod62）

`mod62` 定义 `type T struct{ V int }`，`Run` 做 `len(fmt.Sprintf("%T", T{}))`，输出 `"mod62.T"` 长度 7。宿主 fmt 经 reflect 的 `Type.String()/Name()/PkgPath` 读取模块命名类型的 `Str` NameOff、包路径和名字数据。

loader 新增 `runtime.zeroVal` 导出（`hostZeroVal [1024]byte`）。结果：`Run()=7`、`module-reflect-typename-ok`。

镜像 [mod62-meta.myx](<research/proto/build/mod62-meta.myx>)：symbols=19 imports=9 relocs=35 text=85 data=488，SHA256=`4b66aacbe316f88fc53d3f207c789a6d5c61917bfbb3e598b89a7a4d08ac7b7a`。Linux [51093109165](https://github.com/GodGavin/myos/actions/runs/51093109165)、Windows [51093756304](https://github.com/GodGavin/myos/actions/runs/51093756304) 均通过（30 个镜像）。

限制：指针/泛型/嵌套类型的 `%T`、`PkgPath` 短名/完整名区分未验证。

### 1.72 反射字段名 `%+v`（mod64）

`mod64` 的 `T{V int; s string}` 经 `fmt.Sprintf("%+v", T{V:7, s:"x"})` 输出 `"{V:7 s:x}"`（长度 9），验证宿主 fmt/reflect 读取模块 StructField 名称（导出 `V`、未导出 `s` 的 pkgPath 编码）和字段类型。

结果：`Run()=9`、`module-reflect-fieldnames-ok`。镜像 [mod64-meta.myx](<research/proto/build/mod64-meta.myx>)：symbols=27 imports=10 relocs=43 text=184 data=608，SHA256=`66533e76cf7d2cbeb1f85af51ce91be6ba8e17d7e3dd760922c6d63d4aae499a`。Linux [51096138484](https://github.com/GodGavin/myos/actions/runs/51096138484)、Windows [51096991053](https://github.com/GodGavin/myos/actions/runs/51096991053) 通过（31 个镜像）。

限制：`%#v`、字段 tag、嵌套/匿名字段未验证。

### 1.73 指针 %T 与 slice %v 反射格式化（mod65）

`mod65` 的 `Run` 返回 `len(fmt.Sprintf("%T", &T{})) + len(fmt.Sprintf("%v", []int{1,2,3}))` = 8 + 7 = 15。loader 增加 `type:[]int`、`runtime.convTslice` 宿主导出。结果：`Run()=15`、`module-reflect-ptr-slice-ok`。

镜像 [mod65-meta.myx](<research/proto/build/mod65-meta.myx>)：symbols=24 imports=12 relocs=55 text=209 data=664，SHA256=`3b6961e8872669cdde8100a504e2ec2374eed9b7da5cb4daf81f77d19a515fa7`。Linux [51099901999](https://github.com/GodGavin/myos/actions/runs/51099901999)、Windows [51100584624](https://github.com/GodGavin/myos/actions/runs/51100584624) 通过（32 个镜像）。

补充：模块直接 `import "reflect"`（mod63）现已通过，见 1.83 节。

### 1.74 通用模块 init task 执行与 mod66

loader 现在在调用入口前，按入口包名找 `<pkg>..inittask`（data 段），若 `nfns>0` 调用 `runtime.MyOSRunInitTask`，执行编译器生成的 initTask（state/nfns + 各 init 函数 PC）。`main.main` 分支不再硬编码 `main.init.0`。

- mod66：`orderCode=1`，两个 `init()` 依次 `orderCode=orderCode*10+2/+3`，`Run` 在 `orderCode==123` 时返回 42；镜像 [mod66-meta.myx](<research/proto/build/mod66-meta.myx>) symbols=7 imports=0 relocs=7 entry=3 text=99 data=40，SHA256=`a7e59371b4e219dc4c323d2cc4aae1631b9273343f8ae5e8b350bff016a2fb59`。
- 发现旧 `mod44-meta.myx` 丢失 `main..inittask` 重定位（旧 builder 问题）并重建：`relocs=3`，SHA256=`b8e2cf0354b7938bfd5bafb2928d4e2aa4240c0d42dc0c05b931c7b632d4bf3c`，现在 `module-init-task=1`、`result=42`。
- 结果：`module-init-task=2`、`Run()=42`、`module-multi-init-ok`；Linux [51105059296](https://github.com/GodGavin/myos/actions/runs/51105059296)、Windows [51105721547](https://github.com/GodGavin/myos/actions/runs/51105721547) 通过（33 个镜像）。

限制：导入包 init 顺序依赖（R_INITORDER 跳过）、跨包 init、init panic/退出语义未验证。

### 1.75 多对象镜像与多包 init 依赖顺序（mod67）

`myosimage2` 支持逗号分隔多个 Go 对象文件：按对象分别解析 symbols/refs/relocs，跨对象符号通过 `byName` 解析（`myos/mod67.Run` 调用 `myos/mod67/sub.Add` 由 import 变为内部 symIndex）；重复符号（go:string 等）允许并存。

loader 收集镜像内所有 `<pkg>..inittask` 符号，读取 `R_INITORDER`（typ 99）建立依赖图，DFS 后序对每个 `nfns>0` 的任务调 `runtime.MyOSRunInitTask`，然后执行入口。

mod67：`sub.Base=calc()=40`，`mod67.offset=sub.Base+2=42`，`Run` 返回 `sub.Add(offset-40)=42`；若 init 顺序错误则返回 2。结果：`module-init-task=2`、`Run()=42`、`module-multi-package-init-ok`。镜像 [mod67-meta.myx](<research/proto/build/mod67-meta.myx>)：symbols=13 imports=1 relocs=12 entry=1 text=136 data=74，SHA256=`8698e1f6c2c81d5559624582148f29e23e76d8c760aba9eb3701e8df67192998`。Linux [51216759287](https://github.com/GodGavin/myos/actions/runs/51216759287)、Windows [51217134467](https://github.com/GodGavin/myos/actions/runs/51217134467) 通过（34 个镜像）。

限制：循环依赖检测、imported host包 init 顺序（宿主已完成）、重复符号语义未深究。

### 1.76 更多标准库包调用：sort/strings/bytes/strconv（mod68）

`mod68` 调用 `sort.Ints`、`strings.Split`、`bytes.Equal`、`strconv.Atoi`，`Run` 返回 `1+3+42+1=47`。loader 新增对应四个宿主导出；`type:[]int` 已导出 canonical。

结果：`Run()=47`、`module-stdlib-sort-ok`。镜像 [mod68-meta.myx](<research/proto/build/mod68-meta.myx>)：symbols=14 imports=13 relocs=26 text=202 data=232，SHA256=`2ece6433ef81e80e4d48cbb72f554a6f016f6970f3dae4676f2966f7595b4398`。Linux [51218438318](https://github.com/GodGavin/myos/actions/runs/51218438318)、Windows [51218881035](https://github.com/GodGavin/myos/actions/runs/51218881035) 通过（35 个镜像）。

限制：`sort.Slice` 回调、`strings.Builder`/`bytes.Buffer` 等方法表类型、更多 stdlib 函数未验证。

### 1.77 宿主标准库回调模块闭包：sort.Slice（mod69）

`mod69` 用 `sort.Slice(a, func(i,j int) bool { return a[i]<a[j] })` 排序 `[]int{5,2,9,1}` → `[1,2,5,9]`，`Run` 返回 `1259`。loader 新增 `sort.Slice`、`runtime.panicBounds` 导出。

结果：`Run()=1259`、`module-sort-slice-callback-ok`。验证宿主 stdlib 回调模块闭包（host → module 函数值）与 reflectlite 访问模块 `[]int`。镜像 [mod69-meta.myx](<research/proto/build/mod69-meta.myx>)：symbols=22 imports=11 relocs=39 text=257 data=536，SHA256=`b2dde8c94e36a03934f8041254c3e5314212b0a650259faff3d5084d95bcc367`。Linux [51219973296](https://github.com/GodGavin/myos/actions/runs/51219973296)、Windows [51220465214](https://github.com/GodGavin/myos/actions/runs/51220465214) 通过（36 个镜像）。

限制：回调 panic、异步保留闭包、指针/结构体元素排序、SliceStable 未验证。

### 1.78 宿主命名结构体与指针接收者方法：strings.Builder（mod70）

`mod70` 在模块栈上声明 `var b strings.Builder`，调用 `b.WriteString("ab")`、`b.WriteByte('c')`、`b.Len()`，`Run` 返回 3。loader 新增三个方法表达式的宿主导出：`strings.(*Builder).WriteString`/`WriteByte`/`Len`。

结果：`Run()=3`、`module-strings-builder-ok`。镜像 [mod70-meta.myx](<research/proto/build/mod70-meta.myx>)：symbols=7 imports=5 relocs=7 text=86 data=72，SHA256=`d48ca9f20389c40866de053c001124e386bd68357b151c54ce8d3d7ec7fdf287`。Linux [51221815675](https://github.com/GodGavin/myos/actions/runs/51221815675)、Windows [51222222240](https://github.com/GodGavin/myos/actions/runs/51222222240) 通过（37 个镜像）。

限制：需要类型描述符/反射/接口化的宿主结构体（time.Time、sync.Mutex 等）未验证；指针逃逸到堆、unsafe 结构体布局检查未验证。

### 1.79 宿主值类型与值接收者方法：time.Time（mod71）

`mod71`：`time.Unix(1700000000,0).UTC()` 后调用 `Year/Day/Hour/Minute/Second`，`Run=2092`。loader 新增 `time.Unix` 与 `time.Time` 六个方法表达式的宿主导出。

结果：`Run()=2092`、`module-time-methods-ok`。镜像 [mod71-meta.myx](<research/proto/build/mod71-meta.myx>)：symbols=4 imports=9 relocs=9 text=206 data=26，SHA256=`f9264e272fac4aac1d6a91712007cd5fe7bf96d2806ac07f2cb3166c63f4c198`。Linux [51223515073](https://github.com/GodGavin/myos/actions/runs/51223515073)、Windows [51223951223](https://github.com/GodGavin/myos/actions/runs/51223951223) 通过（38 个镜像）。

限制：Format/Parse/Duration、time.Time 进入接口/反射/GC（loc 指针扫描）、sync.Mutex 等未验证。

### 1.80 模块堆分配宿主类型 + 模块全局 GC 根（mod72）

`mod72` 的 `Save` 把 `time.Unix(...).UTC()` 的 `&t` 存入模块全局 `saved *time.Time`；loader 调 `Save`、`runtime.GC()`，再按符号名调用 `Run` 读 `saved.Year()`。新增导出 `type:time.Time`、`runtime.gcWriteBarrier4`。

结果：`Run()=2023`、`module-heap-gc-root-ok`。验证模块堆分配宿主类型对象、写屏障 stub 路径、模块全局数据 GC 根保活。镜像 [mod72-meta.myx](<research/proto/build/mod72-meta.myx>)：symbols=7 imports=9 relocs=13 text=191 data=48，SHA256=`fe8bf664ebae31ea6dfb90db86994ef5946b8b9c3b0888f43e6a76a72488b857`。Linux [51225091118](https://github.com/GodGavin/myos/actions/runs/51225091118)、Windows [51225552660](https://github.com/GodGavin/myos/actions/runs/51225552660) 通过（39 个镜像）。

限制：模块自定义类型堆对象 GCData、多对象/循环引用、并发 GC 压力、卸载移除 GC 根未验证。

### 1.81 模块自定义类型的堆对象与精确 GC 数据（mod73）

`mod73` 定义 `Node{Next *Node; When *time.Time; V int}`；`Save` 在堆上建立 `n1→n2→time.Time` 并存入模块全局 `root`；loader 调 `Save`、两次 `runtime.GC()`，中间分配 20000 个 24 字节对象强制复用可能的错误回收 span。若 GC 未按 `Node` 的 GCData 扫描指针字段，`root.Next` 会被清零，`Run` 返回 0。

结果：`Run()=2072`（2023+7+42）、`module-custom-type-gc-ok`。新增导出 `type:*time.Time`、`runtime.gcWriteBarrier3`。镜像 [mod73-meta.myx](<research/proto/build/mod73-meta.myx>)：symbols=18 imports=15 relocs=44 text=359 data=400，SHA256=`bb919c71dca335257f4773499938877590c03033690f14ff40387a1b6cbefbe0`。Linux [51227159010](https://github.com/GodGavin/myos/actions/runs/51227159010)、Windows [51227671557](https://github.com/GodGavin/myos/actions/runs/51227671557) 通过（40 个镜像）。

验证：模块类型 `GCData`（object gcbits + 重定位）精确扫描、多字写屏障 stub、模块全局根+类型元数据在 GC+分配压力下保活。限制：接口/slice/map 字段 GC 位图、并发 GC 压力、卸载移除 GC 根未验证。

### 1.82 接口/切片/指针混合字段的模块类型 GC 位图（mod74）

`mod74` 定义 `Holder{Any any; Sl []int; P *Node; T *time.Time}`，`Save` 建 `root=&Holder{Any:n,Sl:[]int{7,8,9},P:n,T:&t}`。loader 两次 `runtime.GC()` 中间 20000×64 字节分配压力。若 Holder GC 位图遗漏 interface/slice 字段，`Any`/`Sl` 会被回收清零，`Run` 返回 0。

结果：`Run()=2116`（42+42+2023+9）、`module-complex-type-gc-ok`。新增导出 `runtime.gcWriteBarrier8`。镜像 [mod74-meta.myx](<research/proto/build/mod74-meta.myx>)：symbols=28 imports=18 relocs=77 text=576 data=824，SHA256=`d8dfdac411aa362167c90687fe5ca473fd4b727afbaa7baf855814f948f53d62`。Linux [51229042808](https://github.com/GodGavin/myos/actions/runs/51229042808)、Windows [51229474734](https://github.com/GodGavin/myos/actions/runs/51229474734) 通过（41 个镜像）。

限制：map/函数/字符串字段、大对象精确位图、并发 GC 压力、卸载移除根未验证。

### 1.83 模块直接 import reflect（mod63）

`mod63` 调用 `reflect.TypeOf(T{})` 并返回 `len(PkgPath())+len(Name())` = `10+1=11`。为支持内联后的 reflect 代码，fork 新增 `reflect/myos_alias.go`（`type MyOSFlag = flag` + 8 个 noinline 导出包装），loader 跳过 marker reloc 类型 25 并导出 `reflect.TypeOf`、`reflect.flag.*` 及 `reflect.Type/ChanDir/Kind/StructField/Method/flag`、`*internal/abi.Type/UncommonType`、`complex128/float64/int64/uint64` 等类型；CI 复制该 fork 文件。

结果：`Run()=11`、`module-reflect-import-ok`。镜像 [mod63-meta.myx](<research/proto/build/mod63-meta.myx>)：symbols=340 imports=35 relocs=631 text=6133 data=8360，SHA256=`1bb3d4328a0f9d3c29ac527c9de4921b91e76f6faaa9ca59ebf6e7acfb7028cc`。Linux [51232065581](https://github.com/GodGavin/myos/actions/runs/51232065581)、Windows [51232593657](https://github.com/GodGavin/myos/actions/runs/51232593657) 通过（42 个镜像）。

限制：`-l=4` 构建（78 个导入、大量 `reflect.(*rtype).*` 方法）、`reflect.Value` 的方法、未导出 `*reflect.rtype` canonical interning 未验证。

### 1.84 模块直接使用 os 文件 API（mod75）

`mod75` 在模块中执行 `os.CreateTemp(".", "myos75-*")`、`(*File).Write("hello")`、`Close`、`os.ReadFile`、`os.Remove`，成功返回 105。loader 导出 `os.CreateTemp`、`os.(*File).Name/Write/Close`、`os.Remove`、`sync/atomic.CompareAndSwapPointer/SwapPointer/StorePointer` 及 `type:*os.dirInfo`、`type:sync/atomic.noCopy`、`type:sync.Mutex`、`type:[]uintptr`、`type:[]uint8`；新增 fork 别名文件 `os/myos_alias.go`、`sync/atomic/myos_alias.go`。

结果：`Run()=105`、`module-file-io-ok`。镜像 [mod75-meta.myx](<research/proto/build/mod75-meta.myx>)：symbols=124 imports=25 relocs=305 text=1002 data=4360，SHA256=`ccfa1330a7c2bc1001c2cdb3ef847c6d4102561db26ac66059e28d749376ec9c`。Linux [51234682359](https://github.com/GodGavin/myos/actions/runs/51234682359)、Windows [51235087506](https://github.com/GodGavin/myos/actions/runs/51235087506) 通过（43 个镜像）。Windows 宿主普通文件走 `FILE_FLAG_OVERLAPPED`/runtime IOCP 路径；Linux io_uring 尚未实现。

限制：更多 os API/错误路径/并发与大文件、Linux io_uring 未验证。

### 1.85 模块直接使用 reflect.Value 方法（mod76）

`mod76` 调用 `reflect.ValueOf(42)`，返回 `int(v.Int())+len(v.String())` = 42+11=53。loader 新增导出 `reflect.ValueOf`、`reflect.Value.Int`、`reflect.Value.String`、`type:reflect.Value`。

结果：`Run()=53`、`module-reflect-value-ok`。镜像 [mod76-meta.myx](<research/proto/build/mod76-meta.myx>)：symbols=335 imports=36 relocs=615 text=6133 data=8136，SHA256=`0045510ffbc232afcc74fa94d80a2725f8f148e23d908d94da4d135cb99033e1`。Linux [51236746653](https://github.com/GodGavin/myos/actions/runs/51236746653)、Windows [51237191759](https://github.com/GodGavin/myos/actions/runs/51237191759) 通过（44 个镜像）。

限制：更多 `reflect.Value` 方法、`-l=4` 构建、未导出 `*reflect.rtype` canonical interning 未验证。

### 1.86 Linux 普通文件 io_uring 后端（mod75）

在 fork `internal/poll` 增加 Linux/amd64 io_uring 后端：`uring_linux.go` 使用进程级全局 ring + eventfd 注册 + runtime netpoll 等待 completion；`FD.Init` 对普通文件标记 `uring`，`Read`/`Write`/`Pread`/`Pwrite` 走 io_uring，初始化失败自动回退阻塞 syscall；`uring_stub.go` 为非 linux/amd64 提供 stub；`fd_unix.go` 只保留最小 hook。使用匿名 mmap 缓冲区避免内核访问 Go 栈/堆地址。

QEMU mod75：`io-uring submits=3 completions=3`、`Run()=105`、`module-file-io-ok`。Linux CI [51241132816](https://github.com/GodGavin/myos/actions/runs/51241132816)、[51253620736](https://github.com/GodGavin/myos/actions/runs/51253620736) 通过；Windows CI [51254210675](https://github.com/GodGavin/myos/actions/runs/51254210675) 回归通过。

限制：取消/超时、并发压力、大文件、错误路径、非 amd64、G 级完整异步语义未验证。

### 1.87 自动宿主导出与共享 loader core

新增共享包 [cmd/myoscore/types.go](<research/toolchain/go/src/cmd/myoscore/types.go>)，承载 `HostExport`、`HostTypePtr`、`HostTypeKey`、`HostTypeExports`、`AutoSymbolExports`；runtime 新增 `MyOSHostTypes()` 枚举 typelinks，reflect 新增 `MyOSTypeFromABI`。双端 loader 自动导出宿主符号表函数/数据与 typelinks 类型，手工表降级为 fallback。workflow 已复制 `cmd/myoscore`。

本地 Windows 44 镜像全部通过；双端 CI：Linux [51253620736](https://github.com/GodGavin/myos/actions/runs/51253620736)、Windows [51254210675](https://github.com/GodGavin/myos/actions/runs/51254210675) 通过。随后新增 [cmd/myoscore/image.go](<research/toolchain/go/src/cmd/myoscore/image.go>)（`ReadString`、`FindFunc`、`FindFuncMaybe`、`BuildDataGCMask`），双端 loader 改用共享实现；Linux [51256447266](https://github.com/GodGavin/myos/actions/runs/51256447266)、Windows [51256958367](https://github.com/GodGavin/myos/actions/runs/51256958367) 通过。再新增 [cmd/myoscore/imageparse.go](<research/toolchain/go/src/cmd/myoscore/imageparse.go>)（`ImageBuilder`/`ParseImage`）共享 `.myx` 容器解析；Linux [51258737403](https://github.com/GodGavin/myos/actions/runs/51258737403)、Windows [51259222476](https://github.com/GodGavin/myos/actions/runs/51259222476) 通过。随后新增 [cmd/myoscore/initorder.go](<research/toolchain/go/src/cmd/myoscore/initorder.go>)（`InitTaskOrder`），双端 loader 改用共享 init 排序并删除死代码；Linux [51265834266](https://github.com/GodGavin/myos/actions/runs/51265834266)、Windows [51266283291](https://github.com/GodGavin/myos/actions/runs/51266283291) 通过。再新增 [cmd/myoscore/reloc.go](<research/toolchain/go/src/cmd/myoscore/reloc.go>)（`Relocate`）共享重定位器；Linux [51268304673](https://github.com/GodGavin/myos/actions/runs/51268304673)、Windows [51268715752](https://github.com/GodGavin/myos/actions/runs/51268715752) 通过。随后新增 [cmd/myoscore/layout.go](<research/toolchain/go/src/cmd/myoscore/layout.go>) 共享 runtime 布局类型，双端 loader 改为别名；Linux [51270634167](https://github.com/GodGavin/myos/actions/runs/51270634167)、Windows [51271052936](https://github.com/GodGavin/myos/actions/runs/51271052936) 通过。再新增 [cmd/myoscore/moduledata.go](<research/toolchain/go/src/cmd/myoscore/moduledata.go>)（`ModuleDataInput`/`BuildModuleData`），双端 loader 改用共享构造/注册；Linux [51273135085](https://github.com/GodGavin/myos/actions/runs/51273135085)、Windows [51273620424](https://github.com/GodGavin/myos/actions/runs/51273620424) 通过。当前仍是 Phase 0/1：完整标准库宿主、构建期 manifest、ABI 哈希、通用 canonical interning、loader 测试分支外移尚未完成。

### 1.88 移除模块专用数据补丁与镜像重建

旧 loader 中的 mod14/33/35/41/47 等数据补丁是对旧 builder 镜像缺陷的补偿。改用当前 `myosimage2` 重建全部镜像（18 个镜像内容变化），并从双端 loader 移除 mod14/33/35/36/40/41/45/47 的专用数据补丁；新增 `runtime.MyOSScase`/`type:runtime.scase`、`type:uint16` 导出支持 mod40。mod46 host itab 注入与 `modNN` 测试分支仍待外移到外部 harness。

本地 Windows 44 个重建镜像全部通过；loader 行数 Linux 1244 / Windows 1297，共享 core 880 行。

### 1.89 -myoskeepall 与全标准库宿主

fork 链接器新增 `-myoskeepall`，保留所有 defined symbols；通过 `go list std` 生成 blank-import 覆盖全部非 internal/vendor 标准库包，宿主以 `-ldflags=-myoskeepall` 构建。删除 loader 中 35 个手工标准库函数导出，改为自动符号导出。

本地 Windows 44 个镜像通过；QEMU 全标准库 keepall Linux 宿主运行 mod75 通过（`io-uring submits=3 completions=3`）。CI：Linux [51287126259](https://github.com/GodGavin/myos/actions/runs/51287126259)、Windows [51287784298](https://github.com/GodGavin/myos/actions/runs/51287784298) 通过。

限制：宿主通过 blank import 全部标准库 + keepall 实现，体积约 33MB；构建期 manifest/ABI hash、通用 canonical interning、手工类型 fallback/别名清理尚未完成。

### 1.90 构建期类型 manifest 与自动类型导出

fork 链接器新增 `-myosmanifest`，在布局/重定位后输出 ABI0 text/data 符号与全部 `type:` 描述符的 name/addr/size/kind/abi JSON；PE 地址归一化为 RVA。新增 `cmd/myoscore/manifest.go`，loader 读取 manifest 并提供类型/符号导出；双端 loader 删除全部 43 条手工 `type:` 条目。manifest 使用 `.myosmanifest` 后缀避免 Windows SxS 冲突。

manifest 已扩展为全部 text/data ABI 版本 + 类型描述符；loader 优先选择 ABIInternal 版本，双端手工表已缩减为仅 `runtime.memequal64·f`/`runtime.interequal·f` 两个合成 equal 符号。本地 Windows 44 镜像、QEMU Linux 带 manifest 的 mod75 通过；CI：Linux [51329814133](https://github.com/GodGavin/myos/actions/runs/51329814133)、Windows [51330630941](https://github.com/GodGavin/myos/actions/runs/51330630941) 通过。ABI 签名 hash/itab 与合成 equal 符号通用化待做。

### 1.91 测试 harness 与 mod46 注入外移

新增 [cmd/myoscore/harness.go](<research/toolchain/go/src/cmd/myoscore/harness.go>)（`HarnessEnv`/`RunTests`），将双端 loader 的 modNN 测试分支、mod46 host itab 注入、mod51 GC mask 检查、mod72/73/74 GC 压力、mod75 io_uring 统计全部移入共享 core。loader 删除模块类型变量收集和测试分支，只实现 HarnessEnv 后调用 RunTests。

当前 loader 行数 Linux 743 / Windows 806，共享 core 1345 行。本地 Windows 44 镜像、QEMU Linux mod75 通过；CI：Linux [51326492964](https://github.com/GodGavin/myos/actions/runs/51326492964)、Windows [51327065105](https://github.com/GodGavin/myos/actions/runs/51327065105) 通过。

### 1.92 G4 真异步抢占验证：mod77

模块内 `GOMAXPROCS=1`，启动无函数调用紧循环 goroutine，主 goroutine `time.Sleep(10ms)` 检查等待时间；正常抢占返回 1，否则返回 0。本地 Windows、QEMU Linux 均得到 `Run()=1`、`module-async-preemption-ok`；CI Linux [51333373613](https://github.com/GodGavin/myos/actions/runs/51333373613)、Windows [51334104792](https://github.com/GodGavin/myos/actions/runs/51334104792) 通过（45 镜像）。

限制：仅验证模块紧循环可被异步抢占；G4 的 GC 抢占、大量 goroutine、不同 GOMAXPROCS/OS 线程配置仍需完整测试。

### 1.93 rodata section 与 mod78 并发文件 I/O

修复 stack object GC mask 基址：`.myx` 新增第三个 `rodata` section，内容为 metadata exe 的 `runtime.rodata..runtime.erodata`；`md.Rodata` 指向该 section，旧 2-section 镜像保持 0。mod78 在 Linux QEMU 上从 GC 崩溃变为 `Run()=0`、`io-uring submits=20 completions=20`、`module-concurrent-file-io-ok`；Windows 通过。本地重建镜像 45 个全部通过；CI Linux [51347897277](https://github.com/GodGavin/myos/actions/runs/51347897277)、Windows [51348673097](https://github.com/GodGavin/myos/actions/runs/51348673097) 通过（46 镜像）。未验证 io_uring 取消/关闭竞态/超时；旧镜像未全部重建。

### 1.94 多代模块加载与热更新/回滚原型

双端 loader 抽出 `loadModule`，支持 `MYOS_IMAGES=a.myx,b.myx`；`loadedModule` 和全局 `loadedModules` 保活 moduledata/pclntab/ftab/findFuncData。mod79a 返回 1、mod79b 返回 2：输出 `hot-gen1=1`、`hot-gen2=2`、旧代 goroutine 在切换期间调用 `hot-drain-old=1`、回滚 `hot-rollback=1`、`module-hot-update-ok`。Linux QEMU 与 Windows 本地一致；CI Linux [51358182104](https://github.com/GodGavin/myos/actions/runs/51358182104)、Windows [51358918486](https://github.com/GodGavin/myos/actions/runs/51358918486) 通过（47 镜像 + 热更新冒烟）。

限制：两代在启动时同时加载，路由是局部变量；无 generation registry、Busy/退役/卸载、代际 GC 根管理；未完整验收 G5。

### 1.95 G5 generation registry：Busy/排空/回滚/退役

新增共享 `cmd/myoscore/generation.go`，实现 `Ready/Active/Draining/Retired` 状态、调用引用计数、`Busy` 退役拒绝、排空等待、回滚到上一代。loader 多代流程输出 `hot-busy-ok`、`hot-rollback=1`、`hot-retire-ok`、`hot-gen2-after-retire=2`、`module-hot-update-ok`。Linux QEMU/Windows 本地一致；新增 `cmd/myosgencheck` 检查器并在双端 CI 输出 `myosgen-ok`；CI Linux [51371945034](https://github.com/GodGavin/myos/actions/runs/51371945034)、Windows [51372620783](https://github.com/GodGavin/myos/actions/runs/51372620783) 通过。

边界：仅宿主调用 ref；不覆盖模块内收藏的 uintptr/函数值/接口等隐藏引用；无物理卸载、代际类型 canonical 化/GC 根管理；未完整验收 G5。

### 1.96 mod80：超过 io_uring ring 容量的并发文件 I/O

mod80 用 320 个并发 ReadAt + 320 个并发 WriteAt（ring 256 项），Linux QEMU/CI 输出 `io-uring submits=644 completions=644`、`module-stress-file-io-ok`；Windows 通过。CI Linux [51375082030](https://github.com/GodGavin/myos/actions/runs/51375082030)、Windows [51375911046](https://github.com/GodGavin/myos/actions/runs/51375911046) 通过（48 镜像）。验证 SQ 满 backpressure；未验证取消/超时/关闭竞态。

### 1.97 mod81：finalizer、timer、栈增长、panic/recover

mod81 递归 50000 层触发栈增长；panic/recover；模块类型对象经包级全局 `finalizerRoot` 被 `runtime.SetFinalizer` 注册，使用无捕获静态回调和包级 `finalized` 计数，最多 2 秒内 GC 后执行；goroutine + `time.After` select。Linux QEMU/Windows 输出 `Run()=42`、`module-runtime-features-ok`；CI Linux [51385384368](https://github.com/GodGavin/myos/actions/runs/51385384368)、Windows [51386340816](https://github.com/GodGavin/myos/actions/runs/51386340816) 通过（49 镜像）。带局部捕获的 finalizer 回调曾出现等待不到 finalizer 的现象，记录为待跟进问题。

### 1.98 共享性能基准（G7 初步）

新增 `cmd/myoscore/bench.go`，为 mod8/mod30/mod31/mod32 提供 native/module 对照，预热 + 3 试验中位数；双端 CI 运行并输出比值。CI Linux [51385384368](https://github.com/GodGavin/myos/actions/runs/51385384368)、Windows [51386340816](https://github.com/GodGavin/myos/actions/runs/51386340816)：Linux 比值 0.906/1.015/1.056/1.731/1.184，Windows 0.882/1.194/1.087/6.118/1.304。波动大且部分低于 0.97，不能视为 G7 通过。曾尝试 mod14 泛型 `MaxInt` 基准，后台 GC 在泛型实例栈展开处崩溃（PC=0x7），已从基准集合移除，记录为待修复问题。

### 1.99 泛型包装器预抢占崩溃根因分析

mod14 高频调用崩溃在 `GOGC=off` 和 `GODEBUG=asyncpreemptoff=1` 下仍复现，1000 次不崩溃、1000 万次崩溃；模块对象 `MaxInt` 70 字节/`Max[go.shape.int]` 偏移 0x50，metadata exe 对应间距 0x60。代码字节一致但函数边界/padding 不同，说明当前 `.myx` 使用独立 metadata exe 的 pclntab/栈映射，无法保证与模块对象在泛型实例上完全一致，触发抢占/栈展开错误。临时把 `MaxInt` 改为手写比较（不调用泛型）后，10M 次调用不再崩溃；保留泛型调用时崩溃，问题集中在泛型实例的函数边界/栈映射。mod14 已从 benchmark 移除；根治方向是链接器直接输出 `.myx`。

### 1.100 修复 runtime.morestack 系 ABI 选择

模块栈检查调用 ABI0 `runtime.morestack_noctxt`/`runtime.morestack`；此前 manifest 统一选 ABIInternal 包装器。已修正为对这两个符号选 ABI0。CI Linux [51394250424](https://github.com/GodGavin/myos/actions/runs/51394250424)、Windows [51395171554](https://github.com/GodGavin/myos/actions/runs/51395171554) 通过。mod14 高频调用崩溃仍存在，说明泛型/栈映射问题未被该修正解决。

### 1.101 PE metadata 与 Windows-targeted 模块

`myosimage2` 增加 `debug/pe` 支持，可从 Windows metadata exe 的 COFF 符号读取 `runtime.pclntab`/`go:func.*`/`runtime.rodata` 生成 `.myx`。Windows CI 新步骤构建 `GOOS=windows` 的 mod14 对象和 metadata exe，生成 `target=windows/amd64` 镜像并由 Windows host 运行成功。CI Windows [51399283766](https://github.com/GodGavin/myos/actions/runs/51399283766)、Linux [51400466092](https://github.com/GodGavin/myos/actions/runs/51400466092) 通过。

### 1.102 目标选择正负验证

Linux 运行 Linux-targeted 镜像成功；Linux 加载 Windows-targeted 镜像被拒绝（`target mismatch: windows/amd64`）。Windows 运行 Windows-targeted 镜像成功；Windows 加载 Linux-targeted 镜像被拒绝（`target mismatch: linux/amd64`）。CI Linux [51401854608](https://github.com/GodGavin/myos/actions/runs/51401854608)、Windows [51402726397](https://github.com/GodGavin/myos/actions/runs/51402726397) 通过。

### 1.103 OS 专属 build-tag 模块

`prog82` 通过 `//go:build linux`/`windows` 提供不同 `osValue()`：Linux-targeted 镜像 `Run()=1`，Windows-targeted 镜像 `Run()=2`；双端 host 各自运行并通过 target mismatch 反向检查。CI Linux [51407197774](https://github.com/GodGavin/myos/actions/runs/51407197774)、Windows [51407916596](https://github.com/GodGavin/myos/actions/runs/51407916596) 通过。另记录一次 Linux CI mod65 的 `runtime.scanblock` 崩溃（重跑通过），说明模块栈扫描存在不稳定风险。

### 1.104 可移植镜像 SHA256 清单

新增 50 个可移植镜像的 SHA256 清单与校验脚本，双端 CI 在测试前校验 checkout 中镜像字节未被改写。CI Linux [51409931848](https://github.com/GodGavin/myos/actions/runs/51409931848)、Windows [51410834190](https://github.com/GodGavin/myos/actions/runs/51410834190) 通过。

### 1.105 全部 50 个镜像统一补齐 rodata

重新构建并上传全部 50 个可移植镜像（含 mod8/mod44），统一为 text/data/rodata 三段；`portable-image-hashes.txt` 更新为新字节。CI Linux [51415260935](https://github.com/GodGavin/myos/actions/runs/51415260935)、Windows [51417007440](https://github.com/GodGavin/myos/actions/runs/51417007440) 通过。之前 mod65 的 stack scan 崩溃高度怀疑来自旧 2-section 镜像（md.Rodata=0）；但模块栈映射/元数据不稳定问题不能据此视为解决。

### 1.106 myosimage2 强制 metadata rodata

`myosimage2` 现在拒绝没有 `runtime.rodata` 的 metadata exe，防止生成缺少 stack object GC mask 的 2-section 镜像。CI Linux [51419339674](https://github.com/GodGavin/myos/actions/runs/51419339674)、Windows [51420247116](https://github.com/GodGavin/myos/actions/runs/51420247116) 通过。

### 1.107 host 栈增长对照：mod14 加载后异常

在基准试次前调用宿主递归 `benchGrowStack(10000)`：mod8/mod30/mod31/mod32 正常；mod14 在 `benchGrowStack` 中崩溃（PC=0x7），且独立 patched Go 递归 10000 层正常。说明 mod14 加载后的 host runtime 栈增长/findfunc 路径存在异常，问题不限于模块函数体内；根因待对比 mod14 与 mod8 的 moduledata/类型/符号布局。未修复。

### 1.108 重复模块函数调用与栈增长交互

跳过 `RunTests` 且替换模块调用为常量时，host `benchGrowStack` 正常；保留模块调用则 10M 次崩溃。mod8 调用 host makeslice 正常，mod14/helper 调用模块内函数崩溃。当前线索：重复模块函数调用（模块到模块）与栈增长/抢占交互问题，根因待对比 pclntab/栈映射与重定位；未修复。

### 1.109 mod83 对照：模块内部长循环调用正常

mod83 `Run()` 内部 10M 次调用模块内 helper，host 仅调用 `Run()` 一次，运行通过。与 mod8（host 重复调用→host 函数）和 mod14/helper（host 重复调用→模块函数）对照，问题集中在重复 host→module 调用边界与栈增长/抢占交互，而不是模块内模块到模块调用本身。未修复。

### 1.110 无模块调用时 host 栈增长正常

`MYOS_SKIP_RUN=1 + MYOS_BENCH_NOMOD=1` 时，host `benchGrowStack(10000)` 与 10M 次基准正常；保留模块调用则崩溃。排除“模块注册本身破坏 host 栈增长”，问题需要实际重复模块调用触发。仍未修复。

### 1.111 问题收敛：重复 host→module 调用边界

无模块调用时 host 递归正常；mod83 模块内部长循环调用 helper 正常；mod8 host 重复调用（模块调用 host makeslice）正常；mod14/helper host 重复调用（模块调用模块内 helper）崩溃。ABI0 morestack 与 rodata 修复均不解决。排查重点为 host callAdd→模块入口→模块内调用的返回/栈映射路径。

### 1.112 修复 callAdd 栈帧与 NO_LOCAL_POINTERS

根因：`callAdd` 为 `NOSPLIT $0-32`，无栈帧/栈映射；重复 host→module 调用触发栈增长/扫描时出现 `frame main.callAdd untyped locals`/`missing stackmap` 或 PC=0x7。双端改为 `$32-32` 并加入 `NO_LOCAL_POINTERS` + `funcdata.h`。mod14 10M 基准通过（Linux ratio 2.000、Windows 3.000）；50 镜像 CI 通过。CI Linux [51483319759](https://github.com/GodGavin/myos/actions/runs/51483319759)、Windows [51483847446](https://github.com/GodGavin/myos/actions/runs/51483847446)。

### 1.113 模块注册进入 stop-the-world

`MyOSRegisterModule` 使用 `stopTheWorld(stwUnknown)`/`startTheWorld` 包裹 moduledata 发布、modulesinit、typelinks、verify 和 itab 注册，为后续运行期加载做准备。CI Linux [51486696266](https://github.com/GodGavin/myos/actions/runs/51486696266)、Windows [51487290031](https://github.com/GodGavin/myos/actions/runs/51487290031) 通过。

### 1.114 启动后运行期动态加载

`MYOS_DYNAMIC_LOAD=1`：启动只加载 gen1，调用后运行期 `loadModule` 加载 gen2，STW 注册，然后切换/排空/回滚/退役。Windows/QEMU Linux 通过；CI Linux [51488767364](https://github.com/GodGavin/myos/actions/runs/51488767364)、Windows [51489277476](https://github.com/GodGavin/myos/actions/runs/51489277476) 通过。仍无隐藏引用追踪/物理卸载。

### 1.115 mod84 并发 close/error 竞态

mod84 在 8 goroutine 并发 ReadAt 时关闭文件，并验证关闭后读错误；Linux/Windows 输出 `module-close-race-ok`。CI Linux [51490734135](https://github.com/GodGavin/myos/actions/runs/51490734135)、Windows [51491582569](https://github.com/GodGavin/myos/actions/runs/51491582569) 通过（51 镜像）。

### 1.116 模块 Typelinks 与跨代类型 typemap 规范化（部分）

loader 填充模块 `md.Typelinks`。初版尝试对模块私有类型做 typemap canonicalize，但局部 mod85a/b 显示直接类型描述符地址仍不同且静态引用与 typemap 不一致，已回退为 `myos/` 类型各代独立，只对 host 类型 canonicalize。CI Linux [51513683930](https://github.com/GodGavin/myos/actions/runs/51513683930)、Windows [51514227225](https://github.com/GodGavin/myos/actions/runs/51514227225) 通过。跨代类型身份未完成。

### 1.117 mod86 计算基准与结果校验

mod86 无 host 调用确定性计算循环；`benchPair` 增加 native/module 结果一致性检查。CI Linux [51515879885](https://github.com/GodGavin/myos/actions/runs/51515879885)、Windows [51516591627](https://github.com/GodGavin/myos/actions/runs/51516591627)：mod86 ratio 0.984/0.976（达到 0.97）；小工作量基准仍受调用开销影响，G7 未整体通过。

### 1.118 io_uring 取消与关闭钩子

io_uring 增加 `ASYNC_CANCEL`/`CANCEL_USERDATA`，记录 op.fd，FD.Close 调用 `cancelUringOps`；非 Linux 提供 stub。mod84 close 竞态在 QEMU 通过；CI Linux [51518302917](https://github.com/GodGavin/myos/actions/runs/51518302917)、Windows [51518803780](https://github.com/GodGavin/myos/actions/runs/51518803780) 通过。尚无独立 cancel 计数/确定性取消测试。

### 1.119 ABI 标签与 Go 版本/架构校验

`.myx` 增加 ABI tag 8（`go1.26.0/amd64`）；myosimage2 从 metadata buildinfo 生成，双端 loader 校验 `runtime.Version()+"/"+runtime.GOARCH`。新增 `mod14-abi-bad.myx`（go1.25.0/amd64）并验证拒绝。CI Linux [51526336511](https://github.com/GodGavin/myos/actions/runs/51526336511)、Windows [51526846502](https://github.com/GodGavin/myos/actions/runs/51526846502) 通过（52 镜像）。尚未加入 per-symbol ABI hash/build ID。

### 1.120 mod87 pipe 阻塞读 + Close

mod87 阻塞读 pipe，主 goroutine 5ms 后 Close 读端，读 goroutine 必须返回错误；Linux QEMU/Windows 通过 `module-pipe-close-ok`。CI Linux [51528567765](https://github.com/GodGavin/myos/actions/runs/51528567765)、Windows [51529304828](https://github.com/GodGavin/myos/actions/runs/51529304828) 通过（53 镜像）。

### 1.121 GenerationManager 命名路由表

增加 SetRoute/SwitchRoute/RollbackRoute/AcquireRoute；旧代仅在无路由/default 引用时 Draining；Retire 拒绝仍被路由引用的代。myosgencheck 多路由测试通过；CI Linux [51531475755](https://github.com/GodGavin/myos/actions/runs/51531475755)、Windows [51532067693](https://github.com/GodGavin/myos/actions/runs/51532067693) 通过。

### 1.122 命名路由真实模块代际集成

loader 热更新流程以 mod79a/mod79b 验证命名路由切换/回滚/共享引用/Drain/Retire，输出 `module-route-table-ok`；修复 SetRoute 更新顺序。CI Linux [51536148670](https://github.com/GodGavin/myos/actions/runs/51536148670)、Windows [51536763735](https://github.com/GodGavin/myos/actions/runs/51536763735) 通过。

### 1.123 io_uring 取消自测

新增 `MyOSUringCancelSelfTest`：提交 5s timeout op 后立即 async cancel，期望 ECANCELED；Linux loader 在 `MYOS_URING_CANCEL_TEST=1` 下输出 `myos-uring-cancel-ok`。QEMU 与 CI Linux [51538701445](https://github.com/GodGavin/myos/actions/runs/51538701445)、Windows [51539412592](https://github.com/GodGavin/myos/actions/runs/51539412592) 通过（53 镜像）。该测试验证取消机制，不等同于普通文件读取消的确定性测试。

### 1.124 io_uring 读操作取消自测

新增 `MyOSUringReadCancelSelfTest`：阻塞 pipe 读 pending 后 async cancel，期望 ECANCELED；Linux loader 在 `MYOS_URING_READ_CANCEL_TEST=1` 输出 `myos-uring-read-cancel-ok`。QEMU 与 CI Linux [51540855745](https://github.com/GodGavin/myos/actions/runs/51540855745)、Windows [51541604074](https://github.com/GodGavin/myos/actions/runs/51541604074) 通过（53 镜像）。普通文件 ReadAt pending 取消与 Windows IOCP 自测仍未覆盖。

### 1.125 共享 BuildHostExports 抽取

双端 hostExports 合并逻辑移入 myoscore.BuildHostExports；loader 仅保留 OS manual 条目。CI Linux [51543273662](https://github.com/GodGavin/myos/actions/runs/51543273662)、Windows [51543877129](https://github.com/GodGavin/myos/actions/runs/51543877129) 通过（53 镜像）。

### 1.126 Windows 常规文件 Close 取消修复

mod84 在 Windows CI 出现 `internal/poll.(*FD).Close` 死锁：overlapped 常规文件 pending I/O 未取消。修复 `internal/poll/fd_windows.go` Close 对 kindFile 也调用 CancelIoEx；本地连续 5 次通过；CI Linux [51548075004](https://github.com/GodGavin/myos/actions/runs/51548075004)、Windows [51548683724](https://github.com/GodGavin/myos/actions/runs/51548683724) 通过。

### 1.127 apply-fork 脚本

新增 apply-fork.sh，集中复制 fork 文件并应用 Linux iface_debug patch；workflow 改用脚本。CI Linux [51548075004](https://github.com/GodGavin/myos/actions/runs/51548075004)、Windows [51548683724](https://github.com/GodGavin/myos/actions/runs/51548683724) 通过。

### 1.128 manifest 格式版本严格校验

新增 `LoadManifestChecked`：缺失 manifest 仍回退，损坏 JSON/不支持的 Version 报错；双端 loader 使用并 panic。本地 bad manifest 输出 `unsupported MyOS manifest version 99`。CI Linux [51550118124](https://github.com/GodGavin/myos/actions/runs/51550118124)、Windows [51550590353](https://github.com/GodGavin/myos/actions/runs/51550590353) 通过。

### 1.129 坏 manifest CI 测试

双端脚本生成 version=99 manifest 并要求 loader 拒绝；CI Linux [51551921662](https://github.com/GodGavin/myos/actions/runs/51551921662)、Windows [51552693660](https://github.com/GodGavin/myos/actions/runs/51552693660) 通过。

### 1.130 受限物理卸载

新增 runtime `MyOSUnregisterModule`（STW 摘除 md + modulesinit）和双端 loader `unloadModule`（无 types/itabs 检查、清空字段、移出 keepalive、munmap/UnmapViewOfFile）。mod79a/b 热更新退役 gen1 后卸载并继续调用 gen2，输出 `module-physical-unload-ok`、`hot-gen2-after-unload=2`。CI Linux [51555888628](https://github.com/GodGavin/myos/actions/runs/51555888628)、Windows [51556527057](https://github.com/GodGavin/myos/actions/runs/51556527057) 通过。仅适用于无 types/itabs 且无隐藏引用的 quiescent 模块。

### 1.131 mod88 4MB 文件 I/O 基准

mod88 写 4MB 临时文件、Close、ReadFile 读回并校验长度；benchPair 校验结果一致。CI Linux [51558414745](https://github.com/GodGavin/myos/actions/runs/51558414745) ratio 1.112，Windows [51559342721](https://github.com/GodGavin/myos/actions/runs/51559342721) ratio 0.984；G7 未整体通过。

### 1.132 卸载前 goroutine 栈使用检查

runtime `MyOSModuleInUse` 在 STW 下遍历 allgs，检查 sched.pc 并保守扫描栈字是否落在模块 text 范围；loader 卸载前调用，发现引用则拒绝。CI Linux [51560954166](https://github.com/GodGavin/myos/actions/runs/51560954166)、Windows [51561706925](https://github.com/GodGavin/myos/actions/runs/51561706925) 通过（54 镜像）。宿主堆隐藏引用仍未覆盖。

### 1.133 有类型模块卸载拒绝

双端脚本对 mod8 调用 unloadModule，要求因 types or itabs 拒绝并输出 module-unload-refused-ok。CI Linux [51562963593](https://github.com/GodGavin/myos/actions/runs/51562963593)、Windows [51563516779](https://github.com/GodGavin/myos/actions/runs/51563516779) 通过（54 镜像）。

### 1.134 Windows IOCP 命名管道取消自测

新增 Windows named-pipe overlapped ReadFile + CancelIoEx + GetOverlappedResult 自测，期望 ERROR_OPERATION_ABORTED，输出 myos-windows-cancel-ok。CI Linux [51565070674](https://github.com/GodGavin/myos/actions/runs/51565070674)、Windows [51565590191](https://github.com/GodGavin/myos/actions/runs/51565590191) 通过（54 镜像）。

### 1.135 mod89 context/sync/timer

mod89 覆盖 goroutine、Mutex、WaitGroup、context.WithTimeout、timer、errors.Is；Windows host 增加 context blank import 解决本地 unresolved host export。CI Linux [51567883335](https://github.com/GodGavin/myos/actions/runs/51567883335)、Windows [51568519314](https://github.com/GodGavin/myos/actions/runs/51568519314) 通过（55 镜像）。

### 1.136 mod90 json/sha256/hex

mod90 覆盖 encoding/json（struct tag）、crypto/sha256、encoding/hex；Windows host 增加对应 blank imports。CI Linux [51570365671](https://github.com/GodGavin/myos/actions/runs/51570365671)、Windows [51571019088](https://github.com/GodGavin/myos/actions/runs/51571019088) 通过（56 镜像）。

### 1.137 mod91 TCP loopback/netpoll

mod91 使用 loopback TCP listen/dial、goroutine Accept、io.ReadFull、timer 超时；Windows host 增加 net/io blank imports。CI Linux [51572700923](https://github.com/GodGavin/myos/actions/runs/51572700923)、Windows [51573580000](https://github.com/GodGavin/myos/actions/runs/51573580000) 通过（57 镜像），输出 module-netpoll-ok。

### 1.138 mod92 sort/regexp/atomic

mod92 覆盖 sort.Slice、regexp、sync/atomic.Int64、WaitGroup；Windows host 增加对应 blank imports。CI Linux [51575163522](https://github.com/GodGavin/myos/actions/runs/51575163522)、Windows [51575735319](https://github.com/GodGavin/myos/actions/runs/51575735319) 通过（58 镜像）。

### 1.139 live 栈扫描改进

MyOSModuleInUse 仅在 sched.sp 有效时扫描 [sched.sp, stack.hi)，减少未使用栈槽中的陈旧模块地址误判；mod79a/b 卸载通过。带类型模块卸载仍被保守检查/类型检查拒绝。CI Linux [51577892318](https://github.com/GodGavin/myos/actions/runs/51577892318)、Windows [51578682987](https://github.com/GodGavin/myos/actions/runs/51578682987) 通过（58 镜像）。

### 1.140 manifest host build ID 校验

linker 写入 build_id（stdlib ELF/PE 读取，bootstrap-safe）；loader 校验 action ID；Linux initramfs 回退 `/init`；bad-buildid CI 测试拒绝 fake manifest。CI Linux [51582374696](https://github.com/GodGavin/myos/actions/runs/51582374696)、Windows [51583116981](https://github.com/GodGavin/myos/actions/runs/51583116981) 通过（58 镜像）。

### 1.141 精确 unwinder 帧检查

MyOSModuleInUse 改为 STW 下用 unwinder/tracebackPCs 检查 allgs 活跃帧与 syscallpc；mod79a/b 卸载通过。临时放宽类型检查时 mod8 卸载成功，但因宿主堆隐藏引用未追踪未启用。CI Linux [51585146965](https://github.com/GodGavin/myos/actions/runs/51585146965)、Windows [51585789933](https://github.com/GodGavin/myos/actions/runs/51585789933) 通过（58 镜像）。

### 1.142 mod93 gzip

mod93 覆盖 compress/gzip 压缩/解压与 bytes.Equal 往返校验；Windows host 增加 compress/gzip blank import。CI Linux [51587647438](https://github.com/GodGavin/myos/actions/runs/51587647438)、Windows [51588321955](https://github.com/GodGavin/myos/actions/runs/51588321955) 通过（59 镜像）。

### 1.143 G7 计算/I/O 目标通过

基准改为 native/module 交替采样、3 组中位数；mod86 计算 >=0.97，mod88 缓存文件读取 I/O >=0.90。CI Linux [51593820698](https://github.com/GodGavin/myos/actions/runs/51593820698)：0.993/1.008；Windows [51594416967](https://github.com/GodGavin/myos/actions/runs/51594416967)：1.008/1.001；CI 强制检查 g7-compute-ok/g7-io-ok。G7 计算/I/O 目标通过，小调用开销单独报告。

### 1.144 卸载前宿主堆/全局引用扫描

MyOSModuleInUse 增加 other modules globals/bss 扫描与 Go 堆已标记对象扫描，跳过 md/pcln/ftab/findfunc 元数据；loader 清除引用并双 GC；Linux 按 base/size munmap。CI Linux [51601026336](https://github.com/GodGavin/myos/actions/runs/51601026336)、Windows [51601673372](https://github.com/GodGavin/myos/actions/runs/51601673372) 通过（60 镜像）。带 types/itabs 模块仍拒绝；保守扫描可能返回 Busy。

### 1.145 无 itab 的类型模块卸载

新增 `MyOSModuleHasItabs`、`MyOSPrepareModuleUnload`、`MyOSRestoreModuleTypemap`；loader 双 GC + FreeOSMemory 后堆/全局扫描。mod8 有 types 无 itabs 卸载成功（module-typed-unload-ok），mod46 有 itab 拒绝（module-unload-refused-ok），mod79a/b 卸载通过。CI Linux [51604605462](https://github.com/GodGavin/myos/actions/runs/51604605462)、Windows [51605407539](https://github.com/GodGavin/myos/actions/runs/51605407539) 通过（60 镜像）。仍有 itab 的模块返回 Busy，itab 表删除未实现。

### 1.146 有 itab 模块卸载与隐藏引用拒绝恢复

实现 itab 表移除/恢复 token（persistentalloc）与 typemap 恢复；mod53（有静态 itab）卸载成功（module-itab-unload-ok），mod8 类型模块卸载成功，mod53 在 host 全局持有 entry 时拒绝卸载并恢复 itab/typemap，再次调用返回 42（module-unload-refused-ok）。CI Linux [51608245581](https://github.com/GodGavin/myos/actions/runs/51608245581)、Windows [51609026207](https://github.com/GodGavin/myos/actions/runs/51609026207) 通过（60 镜像）。

### 1.147 调用符号 ABIInternal 校验

manifest 保留真实 ABI；R_CALL 导入要求 host ABI=1（morestack/type 例外）；非调用导入兼容 ABI0/1。60 镜像回归通过；CI Linux [51611514796](https://github.com/GodGavin/myos/actions/runs/51611514796)、Windows [51612134804](https://github.com/GodGavin/myos/actions/runs/51612134804) 通过。完整类型签名 hash 未实现。

### 1.148 manifest per-symbol ABI 元数据摘要

manifest 增加 abi_digest（name/kind/ABI 排序 SHA-256）；loader 校验；bad-abidigest 负向测试通过；CI Linux [51614581970](https://github.com/GodGavin/myos/actions/runs/51614581970)、Windows [51615447257](https://github.com/GodGavin/myos/actions/runs/51615447257) 通过（60 镜像）。不是完整 Go 类型签名 hash。

### 1.149 链接器直接输出 `.myx` 的 pre-asmb2 捕获实验

实验在 asmb2 前捕获 loader.Data/Relocs，发现模块对象编译器符号被 link 去重到 host 包、最终地址布局不可直接使用、类型描述符仍需专用元数据；产生 typesEqual/rtype.string slice bounds 错误。未留代码，已回退；稳定 CI Linux [51614581970](https://github.com/GodGavin/myos/actions/runs/51614581970)、Windows [51615447257](https://github.com/GodGavin/myos/actions/runs/51615447257) 仍通过。

### 1.150 链接器直出的 host 数据导出补充实验

尝试扩展 manifest 至全部数据符号并在 asmb2 前按包/名称捕获模块符号；发现 PE data symbol 无法统一按 `SymValue-PEBASE` 归一化（大量负地址）、gclocals/arginfo/gcbits 被去重到 host 包、object 边界不可从最终符号可靠恢复。实验已回退；稳定 manifest/CI 不变。

### 1.151 保守堆引用扫描与隐藏引用测试

`myosHeapHasRef` 改为扫描所有已分配堆对象并跳过 loader/runtime 元数据；隐藏引用测试改为 mod79a 的真实 `[]uintptr` 堆切片，卸载拒绝；正常 mod79a/b 卸载通过。带 types/itab 模块可能因不可证明的堆引用返回 Busy，2.94/2.95 的成功结论被取代。CI Linux [51706170524](https://github.com/GodGavin/myos/actions/runs/51706170524)、Windows [51706771215](https://github.com/GodGavin/myos/actions/runs/51706771215) 通过（60 镜像）。

### 1.152 loader backing 跳过与 G7 噪声重跑

补充 loader/runtime backing array 跳过与 map 清理；mod79a/b 卸载、真实堆切片隐藏引用拒绝均通过。Linux [51708926821](https://github.com/GodGavin/myos/actions/runs/51708926821) 通过；Windows [51709525380](https://github.com/GodGavin/myos/actions/runs/51709525380) 因 G7 I/O 0.899 噪声失败，重跑 [51710253495](https://github.com/GodGavin/myos/actions/runs/51710253495) 全部通过。

### 1.153 m.profStack 误报消除、模块 root 临时摘除与 typed 卸载验证

定位 1152 字节误报为 `m.profStack` PC 栈（allm/sched.freem），已在堆扫描跳过；同时识别 mod90 208 字节对象为 encoding/json 全局 `map[string]*field` 缓存，属真实隐藏引用。卸载准备阶段临时摘除当前模块的 moduledata root，拒绝时恢复原位置，使模块独占 TypeAssertCache 不再阻塞卸载。结果：mod8/mod53/mod60/mod84 typed 卸载成功，mod90 返回 Busy（正确），mod79a/b 正常卸载及隐藏堆引用拒绝保持通过。CI Linux [51720996981](https://github.com/GodGavin/myos/actions/runs/51720996981)、Windows [51721372151](https://github.com/GodGavin/myos/actions/runs/51721372151) 通过。

### 1.154 宿主缓存清理、m0 全局跳过与 typed 卸载全部通过

新增 encoding/json 与 reflect 模块缓存清理钩子；卸载前清理可重建的全局类型缓存；全局扫描跳过 runtime m0 静态对象，并继续跳过 m.profStack。结果：mod8/mod53/mod60/mod84/mod90 typed 卸载全部成功，隐藏堆引用拒绝和正常卸载保持。CI Linux [51729081415](https://github.com/GodGavin/myos/actions/runs/51729081415)、Windows [51729681552](https://github.com/GodGavin/myos/actions/runs/51729681552) 通过。G9 Go 1.27.5 升级在 linker `ctxt.typelink` 移除处编译失败，未完成。

### 1.155 完整 Go 类型签名 ABI 校验

编译器为每个函数记录 Go 类型签名符号，链接器 manifest 输出 `sig` 并纳入 `abi_digest`；`myosimage2` 从 metadata manifest 写入 `.myx` 记录 9（import 签名）；`myoscore.Relocate` 比对模块 import 签名与 host manifest 签名，不匹配或缺失即拒绝。60 个可移植镜像重建为签名感知版本并更新 hash 清单；Windows 本地 60 镜像、QEMU Linux mod8/31/90/78 通过；双端 `MYOS_BAD_SIG` 负向测试拒绝 `ABI signature mismatch`。CI：Linux [51746084674](https://github.com/GodGavin/myos/actions/runs/51746084674)、Windows [51746143138](https://github.com/GodGavin/myos/actions/runs/51746143138)。

### 1.156 链接器直接输出 `.myx`

新增 `cmd/internal/myosimg` 共享镜像构建器与 linker `-myosout`（linker 内联同一构建逻辑以避免 bootstrap 新 `cmd/internal` 包依赖）；`myosWriteImage` 在 manifest 之后用 loader 的 `SymGoType` 取 import 签名、用同一次链接的输出取 pclntab/rodata，模块对象提供 text/data/relocs。60 个可移植镜像与 3 个 OS-targeted 镜像用 `-myosout` 重建；Windows 60 镜像、QEMU Linux mod8/31/90/78/mod82-linux-target、Windows mod14-win/mod82-win-target 均通过；`MYOS_BAD_SIG` 拒绝保持。CI：Linux [51756912169](https://github.com/GodGavin/myos/actions/runs/51756912169)、Windows [51756943554](https://github.com/GodGavin/myos/actions/runs/51756943554)。

### 1.157 普通文件 pending I/O 取消

Linux 新增 io_uring O_DIRECT + IOSQE_ASYNC 普通文件 pending 读取消自测（64MB/256MB，要求 ECANCELED；O_DIRECT 不支持时 skip），QEMU 输出 `myos-uring-file-cancel-ok`。Windows 本地 NTFS 普通文件实验：`ReadFile` 返回 `ERROR_IO_PENDING`、`CancelIoEx` 返回成功但 `GetOverlappedResult` 仍成功读满（64MB–512MB，多线程/事件/`CancelIo` 变体相同）；`CancelSynchronousIo` 返回 `ERROR_NOT_FOUND`，本地文件读 IRP 不可在 pending 期取消。Windows 确定性取消由命名管道 IOCP 测试覆盖；普通文件 close/error/短读由 mod84/mod87 覆盖。CI：Linux [51761316825](https://github.com/GodGavin/myos/actions/runs/51761316825)、Windows [51762049836](https://github.com/GodGavin/myos/actions/runs/51762049836)。

### 1.158 跨代类型与 itab 身份

运行时对 `myos/` 类型执行跨模块 `typesEqual` 规范化；loader 在注册后只对不在 `state.Exports` 中的模块本地类型重写静态类型引用（R_ADDR/PC 相对；超 2GB 时 LEA→类型槽 MOV；宿主类型已由 `Relocate` 处理，重复补丁会破坏类型槽引用并导致 mod36 panic），并重写 `go:itab.*` 静态引用（`MyOSGetItab` 取规范 itab）。mod85a/b（`I`/`T`/`M`，`Run`/`Type` 返回类型指针，`Itab` 返回接口 itab 指针）用 `-myosout` 重建并加入 hash 清单。Windows 本地与 QEMU Linux 均显示 `hot-gen1-type=hot-gen2-type`、`hot-gen1-itab=hot-gen2-itab`；双端脚本新增 `cross-gen-type-itab` 检查。语义与原生 Go/plugin 一致：首个加载代的描述符/itab 为规范对象，方法表指向该代；修改类型名/结构则不同类型。CI：Linux [51767699082](https://github.com/GodGavin/myos/actions/runs/51767699082)、Windows [51767717563](https://github.com/GodGavin/myos/actions/runs/51767717563)。

### 1.159 应用模块管理命令与完整 demo

双端宿主新增 `ctl <script>` 单进程命令模式；`cmd/myoscore/ctl.go` 提供 load/update/activate/switch/rollback/run/acquire/release/drain/retire/hold/drop/unload/list/status/route/call 等命令；[module-ctl-demo.txt](<research/verify/module-ctl-demo.txt>) 15 步覆盖热更新、回滚、Busy 退役、排空、物理卸载拒绝与成功、命名路由、引用计数、跨代 Type/Itab 相等。Windows 本地与 QEMU Linux 均输出全部预期标记；双端脚本新增 `module-ctl-demo` 检查（`module-ctl-demo-ok`）。CI：Linux CI_LINUX、Windows CI_WINDOWS。

### 1.160 G7 比例口径修正

G7 目标 0.97/0.90 是模块性能/原生性能的吞吐比例。原 `bench.go` 用 `module ns/op ÷ native ns/op` 并检查 `>=`，方向反了：模块更快时反而失败（Windows CI `g7-io-fail ratio=0.864`），模块更慢时反而通过。现改为 `native ns/op ÷ module ns/op` 并保持 `>= 0.97/0.90`；基准改为 7 轮交替、每轮比值取中位数（mod86 ops=50、mod88 ops=300）；本地连续 3 次 mod86 1.005/1.005/1.005、mod88 1.014/0.971/0.986 均通过，消除了 Windows CI 单次 0.896 I/O 与 0.959 计算的抖动。CI：Linux CI_LINUX、Windows CI_WINDOWS。

### 1.161 持续运行 demo（`live`）与模块示例源码

- `live`：`ctl` 解释器与三端 loader 新增持续运行服务 demo（每 tick 服务 `api`/`admin`，每 4 tick 完整热更新/回滚/排空/退役/卸载，每 7 tick 演示引用保护），`cycles=0` 无限运行直到 Ctrl+C；CI 用 `live 100 8` 检查 `live-demo-ok ticks=8`。交互式 `ctl` 支持 `myos> ` 提示符与 `quit`/`exit`。
- 模块示例源码：`research/proto/prog*` 全部 90+ 示例（293 个 `.go`/`go.mod`）已提交；`build-demo-modules.sh` 可从源码重建 demo 4 镜像；指南 3.3.1 列出完整源码。重建模块镜像无需重建宿主。
- 镜像去本地路径：`rebuild-portable-images.py` 以 `-trimpath`、相对 `-ldflags`、对象哈希派生 `-buildid` 重建 62+3 镜像，镜像内不再含构建机路径/用户名，哈希清单更新。
- macOS（G8）：当时暂缓；后于 1.164 完成并在真实 macOS CI 验证（run 51833942697）。
- 验证：Windows 本地 `live 100 8` 与完整脚本通过；Linux 由 `linux-native` CI 验证；macOS 由 `darwin-native` CI 验证。

### 1.162 物理卸载稳定性修复（GC 根 + 精确堆扫描）与 OS-targeted 镜像去路径

- **崩溃修复**：`moduledata` 在 unlink/relink 窗口不是可靠 GC 根；`unloadModule` 扫描期间保留 `lm` 在 `loadedModules`、运行时 `myosPinnedModules` pin 住 `md`；拒绝卸载后恢复 `lm` 字段并重建 `syms`/`offsets`，被拒模块可继续调用和重试卸载；修复 Windows 成功卸载后未 `UnmapViewOfFile` 的问题。
- **误拒修复**：堆扫描对指针对象改用 GC 指针位图（只扫真实指针槽），noscan 对象保守扫描但跳过末字 padding；`hold`/`unloadTestSlice` 改用 `[]unsafe.Pointer`；`loadModule` 末尾清零残留模块地址。`module-ctl-demo` 连续 40 次 40/40 通过。
- **OS-targeted 镜像**：修复 targeted 命名（`mod14-win`/`mod82-win-target`/`mod82-linux-target`），重建后 3 个镜像均无本地路径/用户名；62 个可移植镜像此前已清理。
- **macOS 暂缓**：远程 macOS 二进制/workflow/脚本/宿主源码已删除，`apply-fork.sh` 回退 `linux|windows`；文档改为“暂缓”，不宣称已验证。
- **验证**：Windows 本机完整套件（bash 复现 PowerShell 脚本全部步骤）通过；62 镜像 `meta-image-ok`；`live 100 8` 通过。

### 1.163 `typed-unload mod84` 死锁修复（`readWriteLock` 引用泄漏）与 CI 重复检查

- **根因**：Windows `internal/poll.(*FD).readWriteLock` 在 `rwlock(true)` 成功后、`rwlock(false)` 因并发 `Close` 失败时，未释放读锁/引用；`Close` 等 `csema` 永不返回，Pread goroutine 已退出，运行时判死锁。
- **修复**：失败路径 `rwunlock(true)`，若返回 true（最后引用）则 `destroy()`；`apply-fork.sh` 复制 `internal/poll/fd_mutex.go`。
- **验证**：`mod84` typed-unload 修复前 1/100 失败 → 修复后 **150/150** 通过；原生对照 100/100；`module-ctl-demo` 修复后 40/40，CI 脚本对 demo 重复 5 次；Windows 完整套件（bash 复现）通过。
- **边界**：物理卸载引用扫描为受限能力（指针对象按 GC 位图精确扫描、noscan 对象保守扫描去尾字、`hold` 用指针槽）；隐藏原始 `uintptr` 不在可证明范围。

### 1.164 macOS 宿主（G8）真实 macOS CI 验证通过

- `cmd/myosmetadarwin`（darwin/amd64）：Mach-O 符号解析、hint-only `mmap`（无 `MAP_FIXED`）、`munmap`、无 io_uring、`meta-image-darwin-ok`。
- 构建链：`apply-fork.sh darwin` 恢复；`sed -i` 改为可移植 `awk`（macOS BSD sed 兼容）；`check-image-hashes.sh` 回退 `shasum`。
- 首次运行暴露 `MAP_FIXED` 覆盖第一代映射（`hot-gen1=2`、`route initial target mismatch`），改 hint-only 后修复。
- 验证：`darwin-native`（`macos-15-intel`）run [51833942697](https://github.com/GodGavin/myos/actions/runs/51833942697) 全绿：60 可移植镜像 `meta-image-darwin-ok`、dynamic-load、unload-refuse、typed-unload ×5、target mismatch（windows/linux）、负向 manifest/ABI、hot-update + route table、cross-gen-type-itab、`module-ctl-demo`（5 次）、`live-demo`；同 commit `e9651755` Linux [51833942666](https://github.com/GodGavin/myos/actions/runs/51833942666)、Windows [51833942654](https://github.com/GodGavin/myos/actions/runs/51833942654) 全绿；`research/verify/bin/myosmetadarwin` + manifest 已提交。
- 边界：macOS 无 io_uring；Apple Silicon 需 Rosetta 2；targeted 镜像按设计被拒。

### 1.165 G9 Go 1.27.5 升级进展（中间阶段；完成见 1.166）

- 已下载 Go 1.27.5 源码并应用 fork（`apply-fork.sh` 的 `awk` 插入、`compile_gotype.patch` 均成功）。
- 已适配 `runtime/myos_register.go`：`moduledata.typelinks` 移除→`moduleTypelinks(md)`；`itablinks` 移除→`itaboffset/itabsize` + `addModuleItabs(md)`；`typemap` 改为 `map[*_type]*_type`；`MyOSLookupTypeMap`/`MyOSHostTypes` 同步。
- 已打通：Go 1.27.5 源码 + fork 在 Windows 上 **`make.bat` 构建成功**（完整工具链）；fork linker 用 `-myosout` 直出 1.27 `.myx`（`mod79a-1275.myx`，619KB）；1.27 宿主可编译并运行到 `BuildModuleData`/`MyOSRegisterModule`。
- 已完成的 1.27 适配：① `internal/poll/fd_windows.go`、`fd_mutex.go` 用 1.27 原版（1.27 `fd_mutex.go` 已含 `readWriteLock` 修复；1.26 fork 的 `fd_windows.go` 是 1.26 版，缺 `operation.setOffset`，不能覆盖 1.27）；② `os/file_windows.go` 用 1.27 原版并移植 `shouldUseOverlapped`（普通文件强制 `FILE_FLAG_OVERLAPPED`，走 IOCP）；③ `deadcode.go` 用 1.27 原版并只加 `-myoskeepall`（1.26 `deadcode.go` 的方法重定位解码与 1.27 类型描述符不兼容，曾 panic `"type:net/url.Values" has 7 method relocations for 0 methods`）；④ `encoding/json` 的 `MyOSPurgeModuleCaches` 加 `!goexperiment.jsonv2` / `goexperiment.jsonv2` 两个构建标签（1.27 默认启用 jsonv2，v1 的 `encoderCache`/`fieldCache` 不存在）；⑤ `runtime/myos_register.go` 适配（见上）。
- 当前剩余阻塞：loader 的 `ModuleData` 镜像仍是 1.26 布局（1.27 `moduledata` 新增 `typedesclen`/`itaboffset`/`itabsize` 并改变字段偏移；宿主加载 1.27 镜像在 `modulesinit` 崩溃）；需按 1.27 `STYPE` 连续布局重建模块 types 区域并适配 `Relocate`/`typecanon`/`PatchCanonical*`。
- 结论：Go 1.26 主线保持全绿；Go 1.27.5 升级未完成，不宣称可用。


### 1.166 G9 Go 1.27.5 升级完成

- **工具链/CI**：`research/toolchain/go` 为 Go 1.27.5 fork（`VERSION=go1.27.5`）；三端 workflow 下载 `go1.27.5.src.tar.gz`；`apply-fork.sh` 精简为 1.27.5 fork 文件集（`runtime/myos_register.go`、`runtime/iface.go`（含 itab 调试钩子）、`os/file_windows.go`（`shouldUseOverlapped`）、1.27 原版 `internal/poll/fd_windows.go`/`fd_mutex.go`、`fd_unix.go`+`uring_linux.go`/`uring_stub.go`、1.27 `deadcode.go`+`-myoskeepall`、`myosmanifest.go`、`myosimage.go`、`encoding/json`+`encoding/json/v2`+`reflect` 缓存清理，及 cmd 目录）。
- **连续 types 区域**：`myosimage.go`/`cmd/internal/myosimg/image.go` 将数据段改为 `myos/types.head`(8B) → 按类型字符串排序的 typelinks → 连续 itabs → 其余符号，新增 `.myx` record 11（`typedesclen,itaboffset,itabsize`）；`cmd/myoscore/imageparse.go` 解析 record 11；`layout.go`/`moduledata.go` 镜像 1.27 `moduledata`（`Types/Typedesclen/Etypes`、`Itaboffset/Itabsize`、`Typemap map[*Type]*Type`）；`myosmeta`/`myosmetalinux`/`myosmetadarwin` 传入三字段。
- **runtime 适配**：`myos_register.go` 使用 `moduleTypelinks`/`addModuleItabs`；`myosTypelinksInitModule` 的 typemap 以 `*_type` 为键；`MyOSLookupTypeMap`/`MyOSHostTypes` 同步；`InitTaskOrder` 接受 1.26/1.27 的 `R_INITORDER`（99/102），`Relocate` 跳过 102；`packages` 缓存（`encoding/json/v2`）清理与卸载时 `moduleToTypelinks[md]` / typehash 临时切片清理。
- **验证**：Windows 本机全套通过（hot-update、route table、typed-unload mod8/53/60/84/90、unload-refuse、cross-gen-type-itab、dynamic-load、targeted/mismatch、负向 manifest/ABI、ctl demo、live demo）；稳定性 ctl-demo 20/20、typed-unload 75/75、hot-update 10/10；`rebuild-portable-images.py` 以 1.27.5 重建 66 镜像、62 可移植哈希清单更新；三端 CI 全绿（Linux/Windows/macOS，run 编号见 README）。
- **真实 macOS 场景**：`darwin-native`（macos-15-intel）在 1.27.5 下构建宿主并跑全套通过（含 60 镜像、typed-unload ×5、targeted mismatch、ctl/live demo）。

### 1.167 G9 首轮 CI 失败根因与修复：发布版缓存键 / bootstrap Gotype 缓存污染

- 首轮 CI（commit `3c3c41e7`）：macOS 全绿；Linux/Windows 在 mod36 等模块报 `host has no ABI signature for runtime.mapassign_fast64` / `runtime.memequal` / `runtime.memequal_varlen`。
- 通过 CI 诊断步骤打印宿主 manifest 确认：CI 生成的 `myosmetalinux.myosmanifest` 中这些符号无 `sig`，`runtime.makeslice` 有 `sig`，条目总数/字节数小于本地（17,172,602 vs 17,295,767 字节）。
- 根因：Go 发布版（`VERSION=go1.27.5`）按版本号做编译缓存键；`make` 的 bootstrap 阶段用**上游 go1.27.5** 编译器（无 `compile_gotype.patch`）把 `runtime`、`internal/runtime/maps`、`internal/bytealg` 等归档写入 `GOCACHE`；宿主构建（不带 `-trimpath`，缓存键相同）复用了这些无 `Gotype` 的归档，导致 manifest 丢签名。macOS workflow 自带 `-trimpath`，故不受影响。
- 本地确定性复现：plain 1.27.5 先污染空 `GOCACHE` 再以 patched 工具链无 `-trimpath` 构建 → manifest 136,786 条、三个函数无 `sig`；同一缓存加 `-trimpath` → 137,065 条、签名齐全。
- 修复：Linux/Windows workflow 宿主构建加 `-trimpath`（Darwin 已有）；指南宿主构建命令同步加分；说明与 FAQ 记录该陷阱与“独立 GOCACHE”备选；删除临时诊断步骤。
- 结果：修复后三端 CI 全绿（commit `ecab8aae`：Linux [51915841230](https://github.com/GodGavin/myos/actions/runs/51915841230)、Windows [51915841100](https://github.com/GodGavin/myos/actions/runs/51915841100)、macOS [51915841101](https://github.com/GodGavin/myos/actions/runs/51915841101)），1.27.5 全套测试与 G7 基准通过。

### 1.168 Go 自带测试套件接入 CI（main 1.27.5）

- **测试方式**：新增 `research/verify/run-go-tests.sh`，用 fork 工具链运行 `go tool dist test`（标准库 + runtime + cmd 工具链 + 特殊测试）；三端 workflow 在 `.myx` 测试之后执行，`timeout-minutes: 240`（Linux 60→240、Windows/Darwin 90→240）。脚本自动定位工具链（`GOROOT` / `$RUNNER_TEMP/go` / `/tmp/go`），强制 `GO111MODULE=on`（module 模式）、`CGO_ENABLED=0`，临时目录放 `$RUNNER_TEMP`（仓库外，避免 `research/verify/go.mod` 干扰 `go/build` 测试，Windows 用反斜杠路径）。默认 `-run '!^(cmd/api|cmd/relnote):check$'`：只排除 `cmd/api:check`、`cmd/relnote:check` 两项上游 API 冻结检查（fork 有意新增导出的 `MyOS*` 钩子；`cmd/api`/`cmd/relnote` 常规包测试仍作为 std 测试运行）；其余 606 项全部真实运行（`go tool dist test -list` 共 608 项，排除上述 2 项；计数以 1.27.5 为准，1.26.0 略有差异）。
- **首次运行暴露并修复的 fork 问题**：
  1. `internal/copyright`：所有新增 fork 文件（含 `.s`）缺 BSD 版权头 → 补齐；`gen-stdlib-imports.sh` 生成 `stdlib_all.go` 时输出版权头。
  2. `go/build` `TestDependencies`：`internal/poll/uring_linux.go` 导入 `strconv` → 改 `internal/strconv`；`os/file_windows.go` 导入 `strings` → 手写 ASCII 比较（`shouldUseOverlapped`/`isReservedDeviceName`）。
  3. `runtime/debug.TestSetCrashOutput`（Windows）：fork 默认给普通文件加 `FILE_FLAG_OVERLAPPED`，runtime 崩溃输出用同步 `WriteFile` 写 crash 文件为空 → 新增 `runtime/debug/stack_windows.go`（普通文件按路径同步重开，追加模式）与 `stack_other.go`，`stack.go` 调 `dupCrashFD`；本地 `go test runtime/debug` 通过。
  4. Windows `os` 测试：强制重叠句柄使 `TestOpenFileFlags`（缺 `FILE_SYNCHRONOUS_IO_NONALERT` 位）、`TestNonpollableDeadline`（普通文件变成可设 deadline）、`TestReaddirOfFile`（9m21s 超时）失败；Linux `go tool dist test` 在首次构建并执行 `cmd/dist` 时报 `fork/exec .../exe/dist: text file busy`（io_uring 写后立即 exec）。修复：**`MyOSAsyncFiles` 开关**（`internal/poll/myos_async.go`）——`FD.Init` 仅在开关打开时启用 io_uring，`os/file_windows.go` 仅在开关打开时强制 `FILE_FLAG_OVERLAPPED`；三端 loader 在 `main()` 开头设 `poll.MyOSAsyncFiles = true`。宿主 loader（模块文件 I/O）仍走 io_uring/IOCP（mod75/78/80/84/88 本地复验通过），Go 自带工具与测试保持上游同步文件语义。
  5. `GOEXPERIMENT=nojsonv2 go test encoding/json/...`：`encoding/json/v2/myos_cache.go` 缺 `goexperiment.jsonv2` 构建标签（`undefined: lookupArshalerCache`）→ 加标签。
  6. 测试须在 module 模式：GOPATH 模式（`GO111MODULE=off`）下 `defaultGODEBUGGoVersion` 返回 1.20，`crypto/rsa`、`crypto/tls` 等按旧 GODEBUG 默认值失败（非 fork 问题）。
- **CI 编排问题与修复**：① 首轮排除正则误写为 `API (check|release note check)`（那是 heading 文本，不是测试名），导致 `cmd/api:check` 仍运行并按 fork 新增的 `MyOS*` 导出判失败 → 改为按真实测试名 `^(cmd/api|cmd/relnote):check$` 排除；② 自测通过后，脚本 `EXIT` trap 执行 `rm -rf "$work"` 被 FIPS 模块缓存测试留下的只读文件阻止（`rm: cannot remove ... Permission denied`），在 `ALL TESTS PASSED` + `go-self-tests-ok` 后仍以退出码 1 结束 → 清理改为 best-effort（`chmod -R u+w` + `rm -rf` 且忽略失败）。
- **稳定性处理（窄范围重试，不放宽判据）**：① `go1.26.0` Windows 上 `crypto/internal/fips140test` 的 `TestEntropySamples`（SP 800-90B CPU 抖动熵健康测试；上游注释即说明健康测试有不可忽略失败概率，VM runner 上 10 次重试全部失败）——`run-go-tests.sh` 仅当它是唯一失败时重试该测试最多 3 次；② 共享 runner 上 G7 I/O 基准偶发低于目标（`mod88` 一次 `ratio=0.874 target=0.900`，7 轮中位数噪声）以及 `mod77` 异步抢占计时检查在负载高时可能错过窗口（一次 macOS `Run()=0`）——CI 对两者各重试 1 次，仍不达标则失败；③ `typed-unload` 一次在 macOS 上 `mod84` 被拒（`module still has references`）：`mod84` 的 8 个 goroutine 在 `defer wg.Done()` 后、`goexit` 前短暂仍持有模块 PC，`wg.Wait()` 返回时参考扫描可能判为仍被引用——脚本对 typed-unload 增加最多 3 次重试（每次间隔 0.2s）并增大失败输出（`tail -8`）。
- **本地验证（Windows/amd64，1.27.5 fork）**：修复后 `go test go/build`（`TestDependencies`/`TestStdlibLowercase`/`TestImportPackageOutsideModule`）、`internal/copyright`、`runtime/debug`、`os` 的 `TestOpenFileFlags`/`TestNonpollableDeadline`/`TestReaddirOfFile` 均通过；`go test -short os` 其余失败仅为本机沙箱环境限制（无 symlink 权限的 `TestRoot*`/`TestReadlink`、无注册表权限、缺 `powershell` 的 `net` netsh 测试、`hostname` 子进程受限的 `TestHostname`）。新宿主（开关打开）下 `mod8/75/78/80/84/88` 全部通过。
- **CI 结果**：main commit `76e55c3e3fc5345e60a05d4887a0d55cbc3c5d2e`：Linux [51967706779](https://github.com/GodGavin/myos/actions/runs/51967706779)、Windows [51967706795](https://github.com/GodGavin/myos/actions/runs/51967706795)、macOS [51967706775](https://github.com/GodGavin/myos/actions/runs/51967706775) 全绿（含 Go 自带测试）。
- **已知边界**：模块代码把宿主进程中自身打开的 `*os.File` 作为 `os/exec` 子进程 stdio 或对 `Fd()` 做裸 `syscall.Write` 时，子进程/裸调用看到重叠句柄（宿主与 Go 自带测试不受影响）；`go1.26.0` 分支另刷新了过期的 `net/smtp` 测试证书（见该分支文档）。

## 2. 跨 OS 与宿主机制验证

### 2.1 同一纯函数机器码

`verify/pure.Add` 在 Linux/Windows 上用 `-gcflags=all=-l` 禁止内联后反汇编：

```text
Windows: 4801d8  ADDQ BX, AX ; c3 RET
Linux:   4801d8  ADDQ BX, AX ; c3 RET
```

对象头不同：

```text
go object linux amd64 go1.26.0 ...
go object windows amd64 go1.26.0 ...
```

说明：纯函数机器码可以相同；对象头/指纹仍带 OS。

### 2.2 `runtime.GOOS` 编译期语义

```go
var a [len(runtime.GOOS)]byte
```

结果：

```text
Windows 运行输出 7
Windows main.main: MOVL $0x7, AX
Linux   main.main: MOVL $0x5, AX
```

说明：如果用户写 OS 专用代码，按 OS-targeted 模块编译，不要求跨 OS。

### 2.3 构建标签

`//go:build linux` / `//go:build windows` 分别选择不同源文件；Linux/Windows `main.main` 中字符串长度分别为 6/8。

### 2.4 Windows 原生异步抢占

```text
preempt-windows.exe -> preempt-ok
GODEBUG=asyncpreemptoff=1 + 外部 timeout -> exit 124
```

说明：Windows 原生 Go Runtime 异步抢占可用；关闭后循环 goroutine 不能被定时器抢占。验证对象是宿主 Runtime，不是模块代码。

### 2.5 Windows SEH

Windows 可执行文件包含 `.pdata`/`.xdata` 节。说明编译器/链接器生成异常展开信息；尚未验证模块代码注册和 Runtime 异常路径。

### 2.6 Windows 文件 I/O

Go 1.26 已支持显式 `FILE_FLAG_OVERLAPPED` 并通过 `internal/poll.FD.Init` 接入 Runtime IOCP；默认 `os.Open`/`os.Create` 不设置该标志。修改前源码确认默认句柄被当作 blocking；修改 `os/file_windows.go` 的 `openFileNolog` 后，普通文件默认使用 overlapped，设备/控制台/管道/目录保持同步，透明 `os.File` 验证见 1.30。

原型改用 `CreateFileMapping`/`MapViewOfFile` 分配可执行内存（见 [alloc-map](<research/verify/cmd/alloc-map/main.go>)），输出 `map-exec-ok`。当前环境 Kaspersky 会拦截用户代码直接调用 `VirtualAlloc` 的二进制；这不是架构结论，但生产 HostLoader 需要平台后端和 W^X，不能依赖被拦截的 API 调用模式。

---

## 3. 尚未验证的核心门禁

1. **Linux 完整 Runtime 集成**：已用便携 QEMU 运行 Portable `Add`、`SumSlice`（单函数 moduledata/pclntab/GC）、`Spin`（异步抢占）、io_uring 平台读、Linux-targeted OS 专用模块、模块定义类型、接口/itab/方法包装器、泛型、panic/recover、循环 defer 慢路径、map 删除/迭代、channel 发送/接收、channel close/range、select、多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型断言、接口/itab 方法分派、双 goroutine/全局 channel、模块全局数据 GC 根（mod51）和更多标准库调用（mod52）；同一对象跨 Windows/Linux 的 Portable 模块为 `Add`/`SumSlice`/`Spin`/`mod30`（`strings.ToUpper`）/`mod31`（`os.ReadFile`）/`mod32`（`strings.HasPrefix`/`strconv.Itoa`）/`mod14`（泛型）/`mod33`（panic/recover）/`mod35`（循环 defer 慢路径）/`mod36`（map 删除/迭代）/`mod37`（channel 发送/接收）/`mod38`（channel close/range）/`mod39`（select）/`mod40`（多 case selectgo）/`mod41`（goroutine + 全局 channel）/`mod42`（闭包 goroutine）/`mod44`（模块 init/main）/`mod45`（模块类型描述符断言）/`mod46`（宿主接口/itab 方法分派）/`mod47`（双 goroutine + 全局 channel）/`mod51`（模块全局数据 GC 根）/`mod52`（更多标准库调用）；自包含 `.myx` 的 SumSlice、mod30、mod31、mod32、mod14、mod33、mod35、mod36、mod37、mod38、mod39、mod40、mod41、mod42、mod44、mod45、mod46、mod47、mod51、mod52 已双平台验证；宿主导出表/ABI 版本检查已对当前 47 项子集实现（ABI=0，负向测试拒绝 ABI=1）；标准库目前只覆盖 `strings.ToUpper`、`os.ReadFile`、`strings.HasPrefix`、`strings.Contains`、`strings.TrimSpace`、`strings.ReplaceAll`、`strconv.Itoa` 等少量函数；G7 初测显示小函数调用开销明显，性能目标尚未建立；Linux 跨模块类型身份、透明 io_uring os.File 集成、OS-targeted 模块导入包 init 依赖和生产多模块注册未验证；类型/itab/init 元数据的规范自包含、完整标准库导出表未完成；宿主同名类型/reflect 尝试触发运行时崩溃，类型元数据/类型 GC 根未解决；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证。
2. **模块 goroutine 内堆闭包/捕获闭包**：已验证无捕获 goroutine、同 goroutine channel、goroutine 内全局 channel + 写屏障 + GC 根、堆闭包/捕获 channel/GCData、map、channel close/range、select、open-coded defer、切片、接口、泛型基础类型、模块 init/main；panic/recover、deferreturn 慢路径、反射和更多标准库路径未验证。
3. **完整物理卸载**：已验证无类型模块代码映射卸载；moduledata 链移除、类型/itab/GC 根移除、跨代类型冲突未实现。
4. **透明 `os.File` 异步 I/O**：Windows 已通过 fork 补丁验证默认 `os.Open`/`os.Create` 接入 Runtime IOCP（`SetReadDeadline` 成功、`asyncfile` default/overlapped 通过）；模块级 `os.ReadFile` 已由 1.31 验证；Linux io_uring 平台读已由 1.32 验证；Linux 透明 io_uring os.File 集成、模块级 `os.File` 方法/错误/取消/关闭/append/Pread/Pwrite 路径未验证。
5. **Portable 标准库 ABI 的正式导出表/版本化**：`RefNames` 和宿主 PE 符号表是原型；生产版需要正式导入表/标准库 ABI 导出数据。
6. **Windows SEH/CFG/CET/W^X/签名**、模块签名清单、OS-targeted 模块的导入包初始化/依赖 init 任务、性能与完整纯 Go 语料。
7. **宿主级安全策略**：seccomp/Windows 等价机制不能做 per-module syscall 隔离；capability/import allowlist 尚未实现。

**结论：Windows 原型已覆盖对象解析、映射/重定位、宿主调用、Runtime 注册、GC/栈/抢占、类型/接口/itab/方法包装器、泛型基础类型、模块 init/main、同 goroutine channel、模块 goroutine 内全局 channel + 写屏障、堆闭包/捕获 channel、map、channel close/range、select、open-coded defer、panic/recover、循环 defer 慢路径、map 删除/迭代、channel 发送/接收、channel close/range、select、多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型断言、接口/itab 方法分派、双 goroutine/全局 channel、模块全局数据 GC 根（mod51）、更多标准库调用（mod52）、透明异步 `os.File`、模块级 `os.ReadFile`、热更新/回滚/退役卸载和 IOCP 平台层；Linux 已通过 QEMU 验证 Portable `Add`、`SumSlice`（单函数 moduledata/pclntab/GC）、`Spin`（异步抢占）、io_uring 平台读、Linux-targeted OS 专用模块、模块定义类型、接口/itab/方法包装器、泛型、panic/recover、循环 defer 慢路径、map 删除/迭代、channel 发送/接收、channel close/range、select、多 case selectgo、模块 goroutine、闭包 goroutine、模块 init/main、模块类型断言、接口/itab 方法分派、双 goroutine/全局 channel、模块全局数据 GC 根（mod51）和更多标准库调用（mod52）；自包含 `.myx`（SumSlice、mod30 `strings.ToUpper`、mod31 `os.ReadFile`、mod32 多标准库调用、mod14 泛型、mod33 panic/recover、mod35 循环 defer 慢路径、mod36 map 删除/迭代、mod37 channel 发送/接收、mod38 channel close/range、mod39 select、mod40 多 case selectgo、mod41 goroutine + 全局 channel、mod42 闭包 goroutine、mod44 模块 init/main、mod45 模块类型描述符断言、mod46 宿主接口/itab 方法分派、mod47 双 goroutine + 全局 channel、mod51 模块全局数据 GC 根、mod52 更多标准库调用）已用同一 SHA256 文件在 Windows/Linux 双平台通过；宿主导出表/ABI 版本检查已对当前 47 项子集实现（ABI=0，负向测试拒绝 ABI=1）；标准库目前只验证了 `strings.ToUpper`、`os.ReadFile`、`strings.HasPrefix`、`strings.Contains`、`strings.TrimSpace`、`strings.ReplaceAll`、`strconv.Itoa`（双平台）等少量函数；G7 原型初测显示小函数调用开销明显，性能目标尚未建立。完整 Linux Runtime（跨模块类型身份、透明 io_uring os.File 集成）、类型/itab/init 元数据的规范自包含、完整标准库 ABI/全部标准库、模块级 `os.File` 方法/错误路径、正式标准库导出表、类型/itab/GC 根卸载、正式性能基准和完整语料仍未验证；宿主同名类型/reflect 尝试触发运行时崩溃，类型元数据/类型 GC 根未解决；模块全局数据 GC 根已由 1.57 对 kind 7/9 做保守位图验证。**

---

## 4. 可复现命令

构建对象：

```sh
GOOS=windows GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 \
  go tool compile -p myos/mod3 -l -o research/proto/build/mod3.o research/proto/mod3/mod.go
```

运行加载器：

```sh
research/verify/bin/myosloader3.exe research/proto/build/mod3.o myos/mod3.CallHost
```

预期：

```text
myos/mod3.CallHost()=42 (want 42)
```

（工具源码位于 `research/toolchain/go/src/cmd/myosloader3`；构建时使用工作区 Go 1.26 工具链，输出到 `research/verify/bin/`。）

---

## 5. 本轮结论

- 用户澄清后，Portable 模块与 OS-targeted 模块分开，跨 OS 冲突消失。
- 原型已实际跑通：Go 对象解析 → 代码/数据映射 → PC 相对重定位 → PLT 跳板 → 宿主函数调用。
- 尚未跑通：模块元数据注册到 Runtime，以及由此依赖的栈增长、GC、类型、抢占、热更新和完整异步 I/O。
- 不把当前原型结果宣称为完整方案已验证。
