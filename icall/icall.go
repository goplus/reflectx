//go:build !wasm32

package icall

import (
	"reflect"
	"unsafe"

	"github.com/goplus/reflectx/abi"
)

// CallStack invokes a method using the argument frame supplied by a generated stack ABI stub.
func CallStack(info *abi.MethodInfo, receiver reflect.Value, p unsafe.Pointer) {
	inCount := info.Func.Type().NumIn()
	in := make([]reflect.Value, inCount)
	in[0] = receiver
	if inCount > 1 {
		sz := info.InTyp.Size()
		var inArgs reflect.Value
		if sz == 0 {
			inArgs = reflect.New(info.InTyp).Elem()
		} else {
			buf := make([]byte, sz)
			if sz > info.InSize {
				sz = info.InSize
			}
			copy(buf, unsafe.Slice((*byte)(p), sz))
			inArgs = reflect.NewAt(info.InTyp, unsafe.Pointer(&buf[0])).Elem()
		}
		for i := 1; i < inCount; i++ {
			in[i] = inArgs.Field(i - 1)
		}
	}
	r := info.Call(in)
	if len(r) != info.OutTyp.NumField() {
		panic("reflect: wrong return count from function created by MakeFunc")
	}
	if info.OutTyp.NumField() > 0 {
		out := reflect.New(info.OutTyp).Elem()
		for i, v := range r {
			out.Field(i).Set(v)
		}
		po := unsafe.Pointer(out.UnsafeAddr())
		copy(unsafe.Slice((*byte)(unsafe.Add(p, info.InSize)), info.OutSize), unsafe.Slice((*byte)(po), info.OutSize))
	}
}
