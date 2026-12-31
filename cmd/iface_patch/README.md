# iface_patch

Optional: patch a Go **1.25.x**, **1.26.x**, **1.27.x**, or **1.28 RC1** source tree so
`-tags goplus.ifacefuncval` can replace icall stubs with MakeFunc
funcvals. reflectx stores an untagged `*makeFuncImpl` (GC-scannable) and
sets `tflagIfaceFuncval` (`1<<6`). The patched runtime tags `itab.Fun`
in `itabInit`, and the patched `reflect.methodReceiver` tags the local
entry used for reflection calls.

Supported `GOARCH` values: **wasm**, **arm64**, **amd64**, **386** (any `GOOS`
that uses that backend). Go 1.28 support is pinned to `go1.28rc1` and covers
`GOARCH=wasm`; the separate `GOARCH=wasm32` target is outside this support.

The tag is **explicit** (not a ToolTag). Without it, the patched compiler
emits the same interface-call sequence as unmodified Go.

reflectx does not check whether the compiler can unwrap tagged Fun. An
unpatched gc still compiles with the tag; interface method calls then trap
at runtime (`uninitialized element` / invalid PC).

## Patch and rebuild

Install from a reflectx checkout containing the patch data for your Go
version. For `go1.28rc1`, use a checkout with RC1 support.

```shell
go install ./cmd/iface_patch
```

`iface_patch` only edits source. Rebuild with **`make.bash`** in that tree
(`go install cmd/asm cmd/compile cmd/go` is not enough):

```shell
iface_patch /path/to/go
iface_patch -check /path/to/go
cd /path/to/go/src && ./make.bash   # Windows: make.bat
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
go version   # from $GOROOT
```

Re-running on an already patched tree is a no-op. Supported versions are
the directories under `_data/` (`iface_patch -h` lists them).

Patching is transactional. Before writing, `iface_patch` snapshots every
target file. If any patch step fails, it restores all files changed by that
run. After writing, it runs a complete check pass; validation failure also
triggers rollback. A separate `rollback failed` message reports any file that
could not be restored and requires manual inspection.

`go clean -cache` can clear the build cache; it is not required.

Do not mix this `GOROOT` with another `go` on `PATH`.

## Run tests

### Native (macOS amd64/arm64; Linux amd64/arm64/386)

```shell
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
go test -tags goplus.ifacefuncval -v .
```

`make.bash` installs stdlib **without** `-ifacefuncval`. The tagged `go test`
rebuilds `fmt`/`runtime` into `GOCACHE` so their interface calls unwrap.

### wasip1

The host cannot run a wasip1 binary. Install [Wasmtime](https://wasmtime.dev/)
and pass `-exec wasmtime`:

```shell
export GOROOT=/path/to/go
export PATH="$GOROOT/bin:$PATH"
GOOS=wasip1 GOARCH=wasm go test -exec wasmtime -tags goplus.ifacefuncval -v .
```

If you omit `-exec`, Go looks for `go_wasip1_wasm_exec` on `PATH`.
Without a WASI runner, the test binary cannot run on the host.

### js/wasm (Go 1.28 RC1)

With Node.js on `PATH`, use the rebuilt toolchain’s JavaScript runner:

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

If `GOFLAGS` already has `-tags`, merge them:

```shell
export GOFLAGS='-tags=netgo,goplus.ifacefuncval'
```

Disable by omitting the tag. `GOFLAGS` cannot subtract a tag
(`-tags=-goplus.ifacefuncval` is not supported).

`GOFLAGS=-gcflags=-ifacefuncval` is not enough: that only unwraps calls.
Without the build tag, reflectx still compiles the icall path.

## What the patch changes

The compiler and Wasm assembler emit the unwrap sequence when
`objabi.EnableIfaceFuncval` is set (`-ifacefuncval`). The native runtime’s
patched `CALLFN` checks the low bit of the entry directly. Calls to untagged
entries preserve the stock call behavior.

| Location | Change |
|---|---|
| `cmd/internal/objabi/ifacefuncval.go` | `EnableIfaceFuncval` (shared; not wasm-only) |
| `cmd/compile`, `cmd/asm` | `-ifacefuncval` on wasm, arm64, amd64, 386 |
| `cmd/go` | if `GOARCH` is wasm/arm64/amd64/386 and the tag is set, add `-ifacefuncval` to `forcedGcflags`/`forcedAsmflags` |
| `cmd/internal/obj/wasm` | unwrap tagged entries at indirect calls and tail jumps |
| `cmd/compile/internal/arm64` | unwrap before `CALLinter` / `CALLtailinter` (CTXT=R26, call via R20 when funcval reg is R26) |
| `cmd/compile/internal/amd64` | unwrap before `CALLinter` / `CALLtailinter` (CTXT=DX, call via R12) |
| `cmd/compile/internal/x86` | unwrap before `CALLinter` / `CALLtailinter` (CTXT=DX, 32-bit) |
| `runtime/asm_arm64.s` | unwrap in `CALLFN` before `BL (R20)` |
| `runtime/asm_amd64.s` | unwrap in `CALLFN` before `CALL R12` |
| `runtime/asm_386.s` | unwrap in `CALLFN` before `CALL AX` |
| `runtime/iface.go` | `itabInit` tags `Fun` when type tflag bit 6 (`tflagIfaceFuncval`) is set |
| `runtime/iface_funcval.go` | `itabFuncval` helper |
| `reflect/value.go` | `methodReceiver` tags Ifn when tflag bit 6 is set |

The Go 1.28 RC1 patch preserves Go’s `funcHandle` conversion for ordinary
method entries in `itabInit` and `methodReceiver`.

A tagged `itab.Fun` is `makeFuncImpl* | 1`. Code PCs and heap pointers are
even, so bit 0 is free. The unwrap sets CTXT to the untagged pointer and
calls the first word (`makeFuncStub`).

## `_data/`

Matching uses `VERSION` as the directory name:

1. Exact `_data/<VERSION>/` if that directory exists
2. Else `_data/go1.N/` (`go1.25.14` → `go1.25`)

Current series dirs and the trees they were taken from:

| Dir | Source |
|---|---|
| `go1.25` | go1.25.14 |
| `go1.26` | go1.26.8 |
| `go1.27` | go1.27.1 |
| `go1.28rc1` | go1.28rc1 |

Go fragments use `//go:build ignore`. Assembly CALLFN old/new pairs are
plain `.s` files used as exact text replacements.

| File | Role |
|---|---|
| `objabi_ifacefuncval.go` | written to `src/cmd/internal/objabi/ifacefuncval.go` |
| `compile.go` / `asm.go` | set `objabi.EnableIfaceFuncval` |
| `gc.go` / `gc_flags.go` | `ifaceFuncvalEnabled` + forced flags |
| `wasmobj.go` / `unwrap.go` | wasm indirect-call unwrap |
| `arm64_ssa.go`, `arm64_callinter.go`, `arm64_calltailinter.go` | arm64 compiler |
| `amd64_ssa.go`, `amd64_callinter.go`, `amd64_calltailinter.go` | amd64 compiler |
| `x86_ssa.go`, `x86_callinter.go`, `x86_calltailinter.go` | 386 compiler |
| `iface_funcval.go` | written to `src/runtime/iface_funcval.go` |
| `iface_fun0_*.txt` / `iface_ifn_*.txt` / `iface_ifn_ptr_*.txt` / `iface_fun0store_*.txt` | `runtime/iface.go` `itabInit` |
| `reflect_method_*.txt` | `reflect/value.go` `methodReceiver` |
| `arm64_callfn_{old,new}.s` | `CALLFN` in `runtime/asm_arm64.s` |
| `amd64_callfn_{old,new}.s` | `CALLFN` in `runtime/asm_amd64.s` |
| `386_callfn_{old,new}.s` | `CALLFN` in `runtime/asm_386.s` |

For a new series, use the closest existing patch directory as a starting
point. Validate the snippets against the target source and rebuild and test
the patched toolchain before adding a series-wide directory. For a release
candidate or a patch release that needs distinct snippets, use an exact
version directory such as `_data/go1.28rc1/` or `_data/go1.27.2/`.
