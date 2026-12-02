//go:build wasm && !llgo

package icall

import (
	"reflect"
	"unsafe"
)

// Entry returns the entry of a static function for method-table Ifn registration.
// On wasm, the result is a tagged PC for runtime reflection offset resolution;
// it must not be dereferenced or used directly as an ordinary function address.
func Entry(fn reflect.Value) unsafe.Pointer {
	// gc/wasm calls table entry uint32(pc >> 16). Bit 48 is discarded by
	// call_indirect and puts the stored PC outside the 32-bit linear heap.
	// Apply it while the PC is still an integer: the offset map scans pointers.
	pc := fn.Pointer() | 1<<48
	return *(*unsafe.Pointer)(unsafe.Pointer(&pc))
}
