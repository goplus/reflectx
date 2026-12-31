# iface_patch

可选：给 Go **1.25.x**、**1.26.x**、**1.27.x** 或 **1.28 RC1** 源码打补丁，使
`-tags goplus.ifacefuncval` 能用 MakeFunc funcval 替代 icall stub。
reflectx 把未打 tag 的 `*makeFuncImpl` 交给 `addReflectOff`（GC 可扫），
并设置 `tflagIfaceFuncval`（`1<<6`）。打过补丁的 runtime 在 `itabInit` 中
标记 `itab.Fun`，`reflect.methodReceiver` 则标记反射调用使用的局部入口。

支持的 `GOARCH`：**wasm**、**arm64**、**amd64**、**386**（该后端对应的任意 `GOOS`）。

tag 必须 **显式指定**（不是 ToolTag）。不加 tag 时，打过补丁的编译器生成的
接口调用序列与未修改的 Go 相同。

reflectx **不会**检查编译器会不会 unwrap tagged ifn。官方 gc 带上这个 tag
仍能编译；接口方法调用会在运行时崩溃（`uninitialized element` / 非法 PC）。

Go 1.28 补丁精确匹配 `go1.28rc1`，另外支持 `GOOS=wasip1 GOARCH=wasm32`。

## 打补丁并重编

安装 `iface_patch`：

```shell
go install github.com/goplus/reflectx/cmd/iface_patch@latest
```

`iface_patch` 只改源码。必须在该源码树里用 **`make.bash`** 重编
（只 `go install cmd/asm cmd/compile cmd/go` 不够）：

```shell
iface_patch /path/to/go
iface_patch -check /path/to/go
(cd /path/to/go/src && ./make.bash)   # Windows: make.bat
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
go version   # 来自 $GOROOT
```

对已打过补丁的树再跑一遍是空操作。支持的版本是 `_data/` 下的目录名
（`iface_patch -h` 会列出）。

打补丁采用事务方式。写入前，`iface_patch` 会保存所有目标文件；任一步骤失败时，
会恢复本次运行修改过的全部文件。写入完成后还会执行一次完整检查；验证失败也会
触发回滚。如果有文件无法恢复，会另外报告 `rollback failed`，需要手工检查。

`go clean -cache` 可以清构建缓存，不是必须步骤。

不要把这份 `GOROOT` 和 `PATH` 里另一个 `go` 混用。

## 跑测试

### 原生（macOS amd64/arm64；Linux amd64/arm64/386）

```shell
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
go test -tags goplus.ifacefuncval -v .
```

`make.bash` 装进 GOROOT 的标准库 **没有** `-ifacefuncval`。带 tag 的
`go test` 会把 `fmt`/`runtime` 重新编进 `GOCACHE`，它们的接口调用才会 unwrap。

### wasip1

先安装 [Wasmtime](https://wasmtime.dev/)。wasm32 全量测试使用 Go 自带的 WASI 启动器，以便测试可以访问文件系统：

```shell
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
GOOS=wasip1 GOARCH=wasm go test -exec wasmtime -tags goplus.ifacefuncval -v .
# Go 1.28 RC1，32 位指针：
GOOS=wasip1 GOARCH=wasm32 go test -exec "$GOROOT/lib/wasm/go_wasip1_wasm_exec" -tags goplus.ifacefuncval -v ./... fmt sort
```

Go 1.28 RC1 的 `wasm32` 仅支持 `wasip1`；JavaScript 环境使用 `js/wasm`。

### js/wasm

CI 使用 Go 1.28 RC1 验证以下命令。将 Node.js 加入 `PATH`，并使用重新构建的工具链自带的 JavaScript 启动器：

```shell
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
GOOS=js GOARCH=wasm go test -exec "$GOROOT/lib/wasm/go_js_wasm_exec" -tags goplus.ifacefuncval -v .
```

### GOFLAGS

```shell
export GOFLAGS='-tags=goplus.ifacefuncval'
go test -v .                                          # native
GOOS=wasip1 GOARCH=wasm go test -exec wasmtime -v .    # wasip1
```

若 `GOFLAGS` 里已有 `-tags`，需要合并：

```shell
export GOFLAGS='-tags=netgo,goplus.ifacefuncval'
```

关掉扩展：去掉这个 tag。`GOFLAGS` 不能做 tag 减法
（`-tags=-goplus.ifacefuncval` 无效）。

只设 `GOFLAGS=-gcflags=-ifacefuncval` 不够：那只会 unwrap 调用。
没有 build tag 时，reflectx 仍走 icall。

## 补丁改了什么

设置 `objabi.EnableIfaceFuncval`（`-ifacefuncval`）后，编译器和 Wasm 汇编器
会生成解包指令。原生 runtime 的 `CALLFN` 补丁直接检查方法入口的最低位。
未标记的入口保持 Go 原有的调用行为。

| 位置 | 改动 |
|---|---|
| `cmd/internal/objabi/ifacefuncval.go` | `EnableIfaceFuncval`（共用，不是 wasm 专用） |
| `cmd/compile`、`cmd/asm` | 在支持的架构上接受 `-ifacefuncval` |
| `cmd/go` | 目标支持此补丁且带 tag 时，把 `-ifacefuncval` 加进 `forcedGcflags`/`forcedAsmflags` |
| `cmd/internal/obj/wasm` | 在间接调用和尾跳转时解包已标记的入口 |
| `cmd/compile/internal/arm64` | `CALLinter` / `CALLtailinter` 前 unwrap（CTXT=R26，funcval 寄存器为 R26 时经 R20 调用） |
| `cmd/compile/internal/amd64` | `CALLinter` / `CALLtailinter` 前 unwrap（CTXT=DX，经 R12 调用） |
| `cmd/compile/internal/x86` | `CALLinter` / `CALLtailinter` 前 unwrap（CTXT=DX，32 位） |
| `runtime/asm_arm64.s` | `CALLFN` 里 `BL (R20)` 前 unwrap |
| `runtime/asm_amd64.s` | `CALLFN` 里 `CALL R12` 前 unwrap |
| `runtime/asm_386.s` | `CALLFN` 里 `CALL AX` 前 unwrap |
| `runtime/iface.go` | `itabInit` 在类型 tflag bit 6（`tflagIfaceFuncval`）置位时给 `Fun` 打 tag |
| `runtime/iface_funcval.go` | `itabFuncval` 辅助函数 |
| `reflect/value.go` | `methodReceiver` 在 `tflagIfaceFuncval` 置位时标记反射调用使用的局部方法入口 |

Go 1.28 RC1 的补丁在 `itabInit` 和 `methodReceiver` 中保留普通方法入口
原有的 `funcHandle` 转换。

wasm、arm64、amd64、386 上打标的 `itab.Fun` 是 `makeFuncImpl* | 1`。代码 PC 和堆指针都是偶数，bit0 空闲。
unwrap 把 CTXT 设成去掉标记的指针，并调用第一字（`makeFuncStub`）。

wasm32 的普通函数句柄可以是奇数。补丁用第 31 位标记闭包，低 31 位保存右移一位的闭包地址。
间接调用时，先还原对齐的地址，再从首字读取 32 位函数句柄。

## `_data/`

按 `VERSION` 匹配目录名：

1. 若存在精确目录 `_data/<VERSION>/`，用它
2. 否则用 `_data/go1.N/`（`go1.25.14` → `go1.25`）

补丁目录及对应的 Go 源码版本：

| 目录 | 来源 |
|---|---|
| `go1.25` | go1.25.14 |
| `go1.26` | go1.26.8 |
| `go1.27` | go1.27.1 |
| `go1.28rc1` | go1.28rc1 |

Go 片段带 `//go:build ignore`。CALLFN 的 old/new 汇编是普通 `.s`，按原文精确替换。

| 文件 | 作用 |
|---|---|
| `objabi_ifacefuncval.go` | 写入 `src/cmd/internal/objabi/ifacefuncval.go` |
| `compile.go` / `asm.go` | 设置 `objabi.EnableIfaceFuncval` |
| `gc.go` / `gc_flags.go` | `ifaceFuncvalEnabled` + forced flags |
| `wasmobj.go` / `unwrap.go` | wasm 间接调用 unwrap |
| `arm64_ssa.go`、`arm64_callinter.go`、`arm64_calltailinter.go` | arm64 编译器 |
| `amd64_ssa.go`、`amd64_callinter.go`、`amd64_calltailinter.go` | amd64 编译器 |
| `x86_ssa.go`、`x86_callinter.go`、`x86_calltailinter.go` | 386 编译器 |
| `iface_funcval.go` | 写入 `src/runtime/iface_funcval.go` |
| `iface_fun0_*.txt` / `iface_ifn_*.txt` / `iface_ifn_ptr_*.txt` / `iface_fun0store_*.txt` | `runtime/iface.go` 的 `itabInit` |
| `reflect_method_*.txt` | `reflect/value.go` 的 `methodReceiver` |
| `arm64_callfn_{old,new}.s` | `runtime/asm_arm64.s` 的 `CALLFN` |
| `amd64_callfn_{old,new}.s` | `runtime/asm_amd64.s` 的 `CALLFN` |
| `386_callfn_{old,new}.s` | `runtime/asm_386.s` 的 `CALLFN` |

适配新系列时，可从最接近的补丁目录开始，先用目标源码验证补丁片段，
再重建并测试打过补丁的工具链，然后添加系列目录。候选版或需要单独
片段的补丁版本使用精确版本目录，例如 `_data/go1.28rc1/` 或 `_data/go1.27.2/`。
