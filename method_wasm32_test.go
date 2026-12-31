//go:build wasm32 && !llgo

package reflectx

import (
	"reflect"
	"runtime"
	"testing"
	"unsafe"

	"github.com/goplus/reflectx/internal/goarch"
)

type wasm32Counter int

func (n wasm32Counter) Add(v int) int  { return int(n) + v }
func (n *wasm32Counter) Sub(v int) int { return int(*n) - v }

func TestWasm32MethodEntry(t *testing.T) {
	if goarch.Int64Align != int(unsafe.Alignof(int64(0))) || goarch.StackAlign != 8 || goarch.PtrSize != 4 {
		t.Fatal("unexpected wasm32 ABI alignment")
	}
	n := wasm32Counter(40)
	for _, tc := range []struct {
		recv any
		name string
		want int64
	}{{n, "Add", 42}, {&n, "Sub", 38}} {
		typ := reflect.TypeOf(tc.recv)
		std, ok := typ.MethodByName(tc.name)
		if !ok {
			t.Fatal(tc.name)
		}
		m, ok := MethodByName(typ, tc.name)
		if !ok {
			t.Fatal(tc.name)
		}
		if got, want := m.Func.Pointer(), std.Func.Pointer(); got != want {
			t.Fatalf("%s PC: got %#x, want %#x", tc.name, got, want)
		}
		runtime.GC()
		if got := m.Func.Call([]reflect.Value{reflect.ValueOf(tc.recv), reflect.ValueOf(2)})[0].Int(); got != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
}

type wasm32Accumulator interface {
	Add64(uint64) uint64
}

func TestWasm32DynamicMethodGC(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	typ := ctx.NewMethodSet(NamedTypeOf("test", "Accumulator", reflect.TypeOf(uint64(0))), 0, 1)
	sig := reflect.TypeOf((func(uint64) uint64)(nil))
	err := ctx.SetRawMethods(typ, []Method{MakeMethod("Add64", "test", true, sig, func(args []reflect.Value) []reflect.Value {
		v := args[0].Elem()
		v.SetUint(v.Uint() + args[1].Uint())
		return []reflect.Value{reflect.ValueOf(v.Uint())}
	})})
	if err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ)
	a := v.Interface().(wasm32Accumulator)
	bound := v.MethodByName("Add64")
	runtime.GC()
	const delta = uint64(1<<32 + 7)
	if got := a.Add64(delta); got != delta {
		t.Fatalf("interface call = %d, want %d", got, delta)
	}
	if got := bound.Call([]reflect.Value{reflect.ValueOf(delta)})[0].Uint(); got != 2*delta {
		t.Fatalf("bound call = %d, want %d", got, 2*delta)
	}
}

type wasm32Uint64Method interface {
	Mix(uint32, uint64, uint32) (uint64, uint32)
}

func TestWasm32Uint64Alignment(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	typ := ctx.NewMethodSet(NamedTypeOf("test", "Uint64Receiver", reflect.TypeOf(uint64(7))), 1, 1)
	sig := reflect.TypeOf(func(uint32, uint64, uint32) (uint64, uint32) { return 0, 0 })
	err := ctx.SetRawMethods(typ, []Method{MakeMethod("Mix", "test", false, sig, func(args []reflect.Value) []reflect.Value {
		if got := args[0].Uint(); got != 7 {
			t.Fatalf("receiver = %d, want 7", got)
		}
		return []reflect.Value{
			reflect.ValueOf(args[1].Uint() + args[2].Uint()),
			reflect.ValueOf(uint32(args[3].Uint())),
		}
	})})
	if err != nil {
		t.Fatal(err)
	}
	value := reflect.New(typ).Elem()
	value.SetUint(7)
	v := value.Interface().(wasm32Uint64Method)
	got64, got32 := v.Mix(11, 0x100000002, 13)
	if got64 != 0x10000000d || got32 != 13 {
		t.Fatalf("Mix = (%#x, %d), want (%#x, %d)", got64, got32, uint64(0x10000000d), 13)
	}
}
