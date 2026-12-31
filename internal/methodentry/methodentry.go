//go:build !wasm32 || llgo

package methodentry

import "unsafe"

func FuncPointer(tfn unsafe.Pointer, _ bool) unsafe.Pointer { return unsafe.Pointer(&tfn) }
