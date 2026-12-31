//go:build ignore

package runtime

import (
	"internal/goarch"
	"unsafe"
)

// tflagIfaceFuncval matches github.com/goplus/reflectx tflagIfaceFuncval (1<<6).
const tflagIfaceFuncval = 1 << 6

func itabFuncval(ifn unsafe.Pointer, tflag uint8) uintptr {
	u := uintptr(ifn)
	if u != 0 && tflag&tflagIfaceFuncval != 0 {
		if goarch.IsWasm32 != 0 {
			// Handles index a table of uint32 PCs; their high bit is free.
			return 1<<31 | u>>1
		}
		return u | 1
	}
	return funcHandle(u)
}
