//go:build !wasm || llgo

package icall

import (
	"reflect"
	"unsafe"
)

// Entry returns the entry of a static function for method-table Ifn registration.
// On wasm, the result is a tagged PC for runtime reflection offset resolution;
// it must not be dereferenced or used directly as an ordinary function address.
func Entry(fn reflect.Value) unsafe.Pointer { return fn.UnsafePointer() }
