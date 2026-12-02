//go:build !wasm || llgo

package icall

import (
	"reflect"
	"unsafe"
)

func Entry(fn reflect.Value) unsafe.Pointer { return fn.UnsafePointer() }
