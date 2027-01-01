# reflectx
Golang reflect package hack tools

[![Build Status](https://github.com/goplus/reflectx/workflows/Go/badge.svg)](https://github.com/goplus/reflectx/actions/workflows/go.yml)
[![Coverage Status](https://codecov.io/gh/goplus/reflectx/branch/main/graph/badge.svg)](https://codecov.io/gh/goplus/reflectx)

### Go Version

- Go 1.21 through 1.27
- Go 1.28 RC1 is included in the CI matrix.

### Compilers

- Go (gc)
- [LLGo](https://github.com/xgo-dev/llgo)

### Platforms

- macOS
- Linux
- Windows
- WebAssembly: `wasip1/wasm`, `js/wasm`, and `wasip1/wasm32` (Go 1.28 RC1).

To test the default `icall` path on `wasip1/wasm32`, select the stock Go 1.28 RC1
toolchain, install [Wasmtime](https://wasmtime.dev/), and run from the repository root:

```shell
GOOS=wasip1 GOARCH=wasm32 go test -exec "$(go env GOROOT)/lib/wasm/go_wasip1_wasm_exec" ./...
```

### Go ABI

- ABI0 stack-based ABI
- ABIInternal [register-based Go calling convention proposal](https://golang.org/design/40724-register-calling)
    - Go1.21+: amd64 arm64 ppc64/ppc64le riscv64
    - Go1.23+: amd64 arm64 ppc64/ppc64le riscv64 loong64

### Field
* reflectx.CanSet
* reflectx.Field
* reflectx.FieldByIndex
* reflectx.FieldByName
* reflectx.FieldByNameFunc

### Named
* reflectx.StructOf
* reflectx.NamedTypeOf
* reflectx.SetUnderlying
* reflectx.SetTypeName

### Method
* reflectx.Method
* reflectx.MakeMethod

* reflectx.NewMethodSet
* reflectx.SetMethodSet

* reflectx.StructToMethodSet

### Optional method bindings

`reflectx.SupportMethodBind` is a compile-time constant. LLGo, including
Wasm builds, can reuse compatible compiled entries or register a typed
function. Interface calls and reflective method expressions are checked
separately. Always supply `Method.Func` for fallback. For example, given a
sorted method list with a direct method equivalent to `(*bytes.Buffer).Read`
at `readIndex` and a receiver of compatible layout:

```go
if reflectx.SupportMethodBind {
    binds := make([]reflectx.MethodBind, len(methods))
    binds[readIndex] = reflectx.MethodBind{
        Receiver: reflect.TypeOf((*bytes.Buffer)(nil)),
    }
    return ctx.SetRawMethodsEx(typ, methods, binds)
}
return ctx.SetRawMethods(typ, methods)
```

For `go/types.Selection`, omit the final method index from `Index`. Supply
only bindings equivalent to the callback. Leave overrides and interpreted
methods unbound. `MethodBind.Func` optionally supplies a typed function with
the declared receiver as its first argument. A zero binding, a nil bindings
slice, or an unsupported receiver layout uses the existing callback path.
Pointer methods promoted through embedded fields keep the callback so they
preserve the outer receiver’s nil check.

To verify LLGo Wasm method bindings with Wasmtime:

```shell
GOOS=wasip1 GOARCH=wasm llgo test -O2 -exec wasmtime -run '^TestMethodBind' .
```

### Interface
* reflectx.InterfaceOf
* reflectx.NamedInterfaceOf
* reflectx.NewInterfaceType
* reflectx.SetInterfaceType

### Context
* reflectx.NewContext

### Method allocs (icall)
Default gc path: each installed method needs a unique ifn stub.
Built-in table size is 512 (`internal/icall512`). Import another table to add slots.

* allocs
```
import _ "github.com/goplus/reflectx/icall/icall[N]"
```
N = 512, 1024, 2048, 4096, 8192, 10240, 20480.

* install icall_gen
```
go install github.com/goplus/reflectx/cmd/icall_gen@latest
```
```
icall_gen -o icall1024.go -pkg main -size 1024
```
Writes `icall1024.go` plus the matching `*_regabi*.go` and architecture `.s` files.

### ifacefuncval (optional)
Alternative to icall: methods share `makeFuncStub` instead of an icall
stub table. reflectx stores an untagged `*makeFuncImpl` in `addReflectOff`
and sets `tflagIfaceFuncval` (`1<<6`). A patched runtime tags `itab.Fun`
so interface calls recover the closure.

Requires a patched **Go 1.25.x, 1.26.x, 1.27.x, or 1.28 RC1** and the
explicit `goplus.ifacefuncval` tag. The Go 1.28 patch matches `go1.28rc1`
exactly. Supported `GOARCH` values are `wasm`, `arm64`, `amd64`, and `386`.
Go 1.28 RC1 additionally supports `GOOS=wasip1 GOARCH=wasm32`.

Install `iface_patch`:

```shell
go install github.com/goplus/reflectx/cmd/iface_patch@latest
```
```shell
iface_patch /path/to/go
iface_patch -check /path/to/go
(cd /path/to/go/src && ./make.bash)
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
go test -tags goplus.ifacefuncval .
# wasip1: GOOS=wasip1 GOARCH=wasm go test -exec wasmtime -tags goplus.ifacefuncval .
# Go 1.28 RC1: GOOS=wasip1 GOARCH=wasm32 go test -exec "$GOROOT/lib/wasm/go_wasip1_wasm_exec" -tags goplus.ifacefuncval ./... fmt sort
```

Without the tag, a patched compiler matches official gc. An unpatched
compiler still accepts the tag; interface method calls then trap.

You can `export GOFLAGS='-tags=goplus.ifacefuncval'`, or prefix a command:
`GOFLAGS='-tags=goplus.ifacefuncval' go build` (also `go run` / `go test`).

See [cmd/iface_patch/README.md](cmd/iface_patch/README.md).

### build linkname mode
Go 1.23+:
```shell
go build -tags linknamefix -ldflags="-checklinkname=0"
```
