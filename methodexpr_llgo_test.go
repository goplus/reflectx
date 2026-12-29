//go:build llgo

package reflectx_test

import (
	"reflect"
	"testing"

	"github.com/goplus/reflectx"
)

func TestLLGoValueMethodEntries(t *testing.T) {
	typ := reflectx.NewMethodSet(reflectx.NamedTypeOf("test", "Number", reflect.TypeOf(0)), 1, 1)
	read := reflectx.MakeMethod("Read", "test", false, reflect.TypeOf(func() int { return 0 }), func(args []reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(int(args[0].Int()))}
	})
	if err := reflectx.SetMethodSet(typ, []reflectx.Method{read}, false); err != nil {
		t.Fatal(err)
	}
	x := reflect.New(typ).Elem()
	x.SetInt(37)
	for _, recv := range []reflect.Value{x, x.Addr()} {
		m, ok := reflectx.MethodByName(recv.Type(), "Read")
		if !ok {
			t.Fatalf("missing %v.Read", recv.Type())
		}
		if got := m.Func.Call([]reflect.Value{recv})[0].Int(); got != 37 {
			t.Errorf("%v.Read expression = %d, want 37", recv.Type(), got)
		}
		if got := recv.MethodByName("Read").Call(nil)[0].Int(); got != 37 {
			t.Errorf("%v.Read bound call = %d, want 37", recv.Type(), got)
		}
		if got := recv.Interface().(interface{ Read() int }).Read(); got != 37 {
			t.Errorf("%v.Read interface call = %d, want 37", recv.Type(), got)
		}
	}
}
