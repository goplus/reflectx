//go:build llgo

package reflectx

import (
	"reflect"
	"runtime"
	"testing"
)

func TestMethodBindMixedTfn(t *testing.T) {
	if !SupportMethodBind {
		t.Skip("method bindings unavailable")
	}
	ctx := NewContext()
	defer ctx.Reset()
	src := reflect.TypeOf((*BindNilInner)(nil))
	typ := ctx.NewMethodSet(NamedTypeOf("test", "MixedTfn", src.Elem()), 0, 2)
	sig := reflect.TypeOf((func() int)(nil))
	calls := 0
	ms := []Method{
		MakeMethod("Other", "", true, sig, func([]reflect.Value) []reflect.Value { return []reflect.Value{reflect.ValueOf(99)} }),
		MakeMethod("Read", "", true, sig, func(a []reflect.Value) []reflect.Value {
			calls++
			n := -1
			if !a[0].IsNil() {
				n = int(a[0].Elem().Field(0).Int())
			}
			return []reflect.Value{reflect.ValueOf(n)}
		}),
	}
	if err := ctx.SetRawMethodsEx(typ, ms, []MethodBind{{}, {Receiver: src}}); err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ)
	v.Elem().Field(0).SetInt(42)
	rt := totype(v.Type())
	entries := rtypeMethods(rt)
	if !isMethod(v.Type()) || !dynamicMethodTfn(rt, entries[0].Tfn) || entries[1].Tfn == 0 || dynamicMethodTfn(rt, entries[1].Tfn) {
		t.Fatal("expected mixed Tfn representations on a user method table")
	}
	runtime.GC()
	for i, name := range []string{"Other", "Read"} {
		want := []int64{99, 42}[i]
		for _, m := range []reflect.Method{MethodByIndex(v.Type(), i), v.Type().Method(i)} {
			if got := m.Func.Call([]reflect.Value{v})[0].Int(); got != want {
				t.Fatalf("%s expression=%d, want %d", name, got, want)
			}
		}
		if got := v.MethodByName(name).Call(nil)[0].Int(); got != want {
			t.Fatalf("%s bound method=%d, want %d", name, got, want)
		}
	}
	mixed := v.Interface().(interface {
		Read() int
		Other() int
	})
	if mixed.Read() != 42 || mixed.Other() != 99 || calls != 0 {
		t.Fatalf("mixed dispatch used Read fallback %d times", calls)
	}
	nilRecv := reflect.Zero(v.Type())
	m, _ := MethodByName(v.Type(), "Read")
	if got := m.Func.Call([]reflect.Value{nilRecv})[0].Int(); got != -1 {
		t.Fatalf("direct nil Read=%d", got)
	}
}

func TestLLGoDynamicTfnTag(t *testing.T) {
	for _, tc := range []struct {
		off textOff
		dyn bool
	}{{0, false}, {-1, false}, {1, false}, {1<<28 | 1, true}, {1<<29 | 1<<28 | 1, false}, {1<<30 | 1<<28 | 1, false}} {
		if got := dynamicMethodTfn(nil, tc.off); got != tc.dyn {
			t.Errorf("offset %#x dynamic=%v", tc.off, got)
		}
	}
}

func TestMethodBindIndirectTypedTfn(t *testing.T) {
	if !SupportMethodBind {
		t.Skip("method bindings unavailable")
	}
	ctx := NewContext()
	defer ctx.Reset()
	src := reflect.TypeOf(BindNilInner{})
	typ := ctx.NewMethodSet(NamedTypeOf("test", "IndirectTfn", src), 1, 1)
	calls := 0
	m := MakeMethod("Read", "", false, reflect.TypeOf((func() int)(nil)), func(a []reflect.Value) []reflect.Value {
		calls++
		return []reflect.Value{reflect.ValueOf(int(a[0].Field(0).Int()))}
	})
	fn := reflect.ValueOf(func(p BindNilInner) int { return p.N })
	if err := ctx.SetRawMethodsEx(typ, []Method{m}, []MethodBind{{Receiver: src, Func: fn}}); err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ).Elem()
	v.Field(0).SetInt(42)
	if got := v.Interface().(bindReader).Read(); got != 42 || calls != 1 {
		t.Fatalf("interface Read=%d, callbacks=%d", got, calls)
	}
	for _, method := range []reflect.Method{MethodByIndex(typ, 0), typ.Method(0)} {
		if got := method.Func.Call([]reflect.Value{v})[0].Int(); got != 42 || calls != 1 {
			t.Fatalf("reflect Read=%d, callbacks=%d", got, calls)
		}
	}
}
