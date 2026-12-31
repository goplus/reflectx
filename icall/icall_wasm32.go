//go:build wasm32

package icall

import (
	"reflect"
	"unsafe"

	"github.com/goplus/reflectx/abi"
	runtimeabi "github.com/goplus/reflectx/internal/abi"
)

// The frame belongs to the caller. Keeping its address on the stack also lets
// the runtime adjust it if a callback grows the stack.
//
//go:noescape
//go:linkname typedmemmove reflect.typedmemmove
func typedmemmove(t *runtimeabi.Type, dst, src unsafe.Pointer)

// CallStack copies arguments and results according to Go's stack ABI on wasm32.
// p follows the receiver; alignment is relative to the start of the entire frame.
func CallStack(info *abi.MethodInfo, receiver reflect.Value, p unsafe.Pointer) {
	const recvSize = unsafe.Sizeof(uintptr(0))
	off := recvSize
	slot := func(t reflect.Type) unsafe.Pointer {
		a := uintptr(t.Align())
		off = (off + a - 1) &^ (a - 1)
		addr := unsafe.Add(p, off-recvSize)
		off += t.Size()
		return addr
	}
	in := make([]reflect.Value, info.InTyp.NumField()+1)
	in[0] = receiver
	for i := 1; i < len(in); i++ {
		t := info.InTyp.Field(i - 1).Type
		v := reflect.New(t)
		typedmemmove(runtimeabi.TypeOf(v.Interface()).Elem(), v.UnsafePointer(), slot(t))
		in[i] = v.Elem()
	}
	out := info.Call(in)
	if len(out) != info.OutTyp.NumField() {
		panic("reflect: wrong return count from function created by MakeFunc")
	}
	off = (off + recvSize - 1) &^ (recvSize - 1)
	for i, v := range out {
		t := info.OutTyp.Field(i).Type
		dst := reflect.New(t)
		dst.Elem().Set(v)
		typedmemmove(runtimeabi.TypeOf(dst.Interface()).Elem(), slot(t), dst.UnsafePointer())
	}
}
