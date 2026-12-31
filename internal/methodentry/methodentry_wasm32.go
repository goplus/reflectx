//go:build wasm32 && !llgo

package methodentry

import "unsafe"

// Dynamic Tfn entries already point at a MakeFunc closure.
func FuncPointer(tfn unsafe.Pointer, indirect bool) unsafe.Pointer {
	if indirect {
		return unsafe.Pointer(&tfn)
	}
	entry := staticMethodEntry(tfn)
	return unsafe.Pointer(&entry)
}

func wasmFuncTable() (base *uint32, count uint32)

// A compiled method's Tfn is a logical entry PC. Func values on wasm32
// instead store its index in the linker's sorted table (index zero is nil).
func staticMethodEntry(pc unsafe.Pointer) uintptr {
	if pc == nil {
		return 0
	}
	base, n := wasmFuncTable()
	entries := unsafe.Slice(base, n+1)
	lo, hi := uint32(1), n+1
	for lo < hi {
		mid := lo + (hi-lo)/2
		if entries[mid] < uint32(uintptr(pc)) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo > n || entries[lo] != uint32(uintptr(pc)) {
		panic("reflectx: invalid wasm32 method entry")
	}
	return uintptr(lo)
}
