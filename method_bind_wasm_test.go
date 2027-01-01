//go:build llgo && (wasm || wasm32)

package reflectx

import (
	"reflect"
	"testing"
)

type wasmBindBox struct{ P *int }

func (b wasmBindBox) Read() int {
	if b.P == nil {
		return -1
	}
	return *b.P
}

// An interface passes the pointer payload, while a method expression passes
// the aggregate receiver. Both entries must work, including a nil payload.
func TestMethodBindWasmStaticAggregate(t *testing.T) {
	if !SupportMethodBind {
		t.Fatal("LLGo Wasm method binding is disabled")
	}
	ctx := NewContext()
	defer ctx.Reset()
	src := reflect.TypeOf(wasmBindBox{})
	typ := ctx.NewMethodSet(NamedTypeOf("test", "WasmBindBox", src), 1, 1)
	calls := 0
	m := MakeMethod("Read", "", false, reflect.TypeOf((func() int)(nil)), func(args []reflect.Value) []reflect.Value {
		calls++
		return []reflect.Value{reflect.ValueOf(wasmBindBox{P: args[0].Field(0).Interface().(*int)}.Read())}
	})
	if err := ctx.SetRawMethodsEx(typ, []Method{m}, []MethodBind{{Receiver: src}}); err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ).Elem()
	n := 42
	for _, tc := range []struct {
		payload *int
		want    int
	}{{nil, -1}, {&n, 42}} {
		v.Field(0).Set(reflect.ValueOf(tc.payload))
		if got := v.Interface().(bindReader).Read(); got != tc.want {
			t.Fatalf("interface Read = %d, want %d", got, tc.want)
		}
		method := MethodByIndex(typ, 0)
		if got := int(method.Func.Call([]reflect.Value{v})[0].Int()); got != tc.want {
			t.Fatalf("method expression Read = %d, want %d", got, tc.want)
		}
		if got := int(v.Method(0).Call(nil)[0].Int()); got != tc.want {
			t.Fatalf("bound Read = %d, want %d", got, tc.want)
		}
	}
	if calls != 0 {
		t.Fatalf("static binding used %d fallback calls", calls)
	}
}
