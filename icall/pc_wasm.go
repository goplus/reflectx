//go:build wasm && !llgo

// Package icall encodes static function entries for interface dispatch.
package icall

import (
	"reflect"
	"unsafe"
)

// Entry returns a static stub PC suitable for the runtime reflection offset map.
func Entry(fn reflect.Value) unsafe.Pointer {
	// gc/wasm calls table entry uint32(pc >> 16). Bit 48 is discarded by
	// call_indirect and puts the stored PC outside the 32-bit linear heap.
	// Apply it while the PC is still an integer: the offset map scans pointers.
	pc := fn.Pointer() | 1<<48
	return *(*unsafe.Pointer)(unsafe.Pointer(&pc))
}
