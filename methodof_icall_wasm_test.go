//go:build wasm && !llgo && !goplus.ifacefuncval

package reflectx

import (
	"reflect"
	"runtime"
	"testing"
	"unsafe"
)

func TestWasmInterfaceEntryGC(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	typ := ctx.NewMethodSet(NamedTypeOf("test", "Counter", reflect.TypeOf(0)), 0, 1)
	sig := reflect.TypeOf(func(int) int { return 0 })
	err := ctx.SetRawMethods(typ, []Method{MakeMethod("Add", "test", true, sig, func(args []reflect.Value) []reflect.Value {
		v := args[0].Elem()
		v.SetInt(v.Int() + args[1].Int())
		return []reflect.Value{reflect.ValueOf(int(v.Int()))}
	})})
	if err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ)
	rt := totype(v.Type())
	off := rtypeMethods(rt)[0].Ifn
	if pc := uintptr(resolveTextOff(unsafe.Pointer(rt), int32(off))); pc <= 0xffffffff || uintptr(zeroIfn) <= 0xffffffff {
		t.Fatal("interface entry inside wasm linear address range")
	}
	c := v.Interface().(interface{ Add(int) int })
	if got := c.Add(40); got != 40 {
		t.Fatal(got)
	}
	runtime.GC()
	if got := c.Add(2); got != 42 {
		t.Fatal(got)
	}
}
