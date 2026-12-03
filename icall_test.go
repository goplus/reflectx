//go:build !llgo && !goplus.ifacefuncval

package reflectx_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/goplus/reflectx"
	"github.com/goplus/reflectx/abi"
)

func TestIcallCachedCount(t *testing.T) {
	styp := reflectx.NamedStructOf("main", "icallCachedCount", []reflect.StructField{
		{Name: "P", Type: reflect.TypeOf((*int)(nil))},
	})
	typ := reflectx.NewMethodSet(styp, 1, 1)
	method := reflectx.MakeMethod(
		"Cached",
		"main",
		false,
		reflect.TypeOf(func() {}),
		func([]reflect.Value) []reflect.Value { return nil },
	)
	method.FuncId = 0x5245464c

	_, allocatedBefore, _ := reflectx.IcallStat()
	cachedBefore := reflectx.IcallCached()
	if err := reflectx.SetMethodSet(typ, []reflectx.Method{method}, false); err != nil {
		t.Fatal(err)
	}
	_, allocatedAfter, _ := reflectx.IcallStat()
	cachedAfter := reflectx.IcallCached()

	if got, want := allocatedAfter-allocatedBefore, 2; got != want {
		t.Fatalf("allocated icalls: got %d, want %d", got, want)
	}
	if got, want := cachedAfter-cachedBefore, allocatedAfter-allocatedBefore; got != want {
		t.Fatalf("cached icalls: got %d, want %d", got, want)
	}
}

// A one-pointer struct needs separate value and pointer interface entries.
func newIcallCounter(t *testing.T, ctx *reflectx.Context, name string, delta int) reflect.Value {
	t.Helper()
	styp := ctx.NamedStructOf("main", name, []reflect.StructField{
		{Name: "N", Type: reflect.TypeOf((*int)(nil))},
	})
	typ := ctx.NewMethodSet(styp, 1, 1)
	method := reflectx.MakeMethod("Count", "main", false, reflect.TypeOf(func() int { return 0 }),
		func(args []reflect.Value) []reflect.Value {
			n := int(args[0].Field(0).Elem().Int())
			return []reflect.Value{reflect.ValueOf(n + delta)}
		})
	if err := ctx.SetRawMethodsWithIcallKeys(typ, []reflectx.Method{method}, map[int]any{0: "Count"}); err != nil {
		t.Fatal(err)
	}
	v := reflect.New(typ).Elem()
	n := 42
	v.Field(0).Set(reflect.ValueOf(&n))
	return v
}

func checkIcallCounter(t *testing.T, v reflect.Value, want int) {
	t.Helper()
	for _, receiver := range []reflect.Value{v, v.Addr()} {
		if got := receiver.Interface().(interface{ Count() int }).Count(); got != want {
			t.Fatalf("%v.Count() = %d, want %d", receiver.Type(), got, want)
		}
	}
}

func TestLocalIcallOwnership(t *testing.T) {
	a, b := reflectx.NewContext(), reflectx.NewContext()
	defer a.Reset()
	defer b.Reset()
	_, initial, _ := reflectx.IcallStat()
	cached := reflectx.IcallCached()

	checkIcallCounter(t, newIcallCounter(t, a, "First", 1), 43)
	checkIcallCounter(t, newIcallCounter(t, a, "Second", 1), 43)
	if got := a.IcallAlloc(); got != 2 {
		t.Fatalf("shared value and pointer entries used %d slots, want 2", got)
	}
	other := newIcallCounter(t, b, "Other", 2)
	checkIcallCounter(t, other, 44)
	a.Reset()
	checkIcallCounter(t, other, 44)
	if _, used, _ := reflectx.IcallStat(); used != initial+2 {
		t.Fatalf("after resetting the first context: used %d, want %d", used, initial+2)
	}
	checkIcallCounter(t, newIcallCounter(t, a, "Rebuilt", 3), 45)
	checkIcallCounter(t, other, 44)
	a.Reset()
	b.Reset()
	if _, used, _ := reflectx.IcallStat(); used != initial || reflectx.IcallCached() != cached {
		t.Fatalf("after release: used %d, cached %d; want %d, %d", used, reflectx.IcallCached(), initial, cached)
	}
}

func TestLocalIcallChecksEachReceiver(t *testing.T) {
	ctx := reflectx.NewContext()
	defer ctx.Reset()
	var checked []string
	ctx.SetHasImethod(func(typ reflect.Type, _ reflectx.Method) bool {
		checked = append(checked, typ.Name())
		return typ.Name() == "Allowed"
	})
	names := []string{"DisabledFirst", "Allowed", "DisabledLast"}
	for i, name := range names {
		v := newIcallCounter(t, ctx, name, 1)
		method, ok := reflectx.MethodByName(v.Type(), "Count")
		if !ok || method.Func.Call([]reflect.Value{v})[0].Int() != 43 {
			t.Fatalf("%s lost its reflective Count method", name)
		}
		want := 2
		if i == 0 {
			want = 0
		}
		if got := ctx.IcallAlloc(); got != want {
			t.Fatalf("after %s: allocated %d slots, want %d", name, got, want)
		}
	}
	if !reflect.DeepEqual(checked, names) {
		t.Fatalf("checked receivers %v, want %v", checked, names)
	}
}

func TestLocalIcallKeysByMethodIndex(t *testing.T) {
	ctx := reflectx.NewContext()
	defer ctx.Reset()
	sig := reflect.TypeOf(func() int { return 0 })
	methods := []reflectx.Method{
		reflectx.MakeMethod("First", "main", true, sig, nil),
		reflectx.MakeMethod("Second", "main", true, sig, nil),
	}
	var calledRegistration int
	var receiverType, firstReceiverType reflect.Type
	for i, name := range []string{"IndexOne", "IndexTwo"} {
		// Each First has its own implementation; only Second may share a slot.
		n := i
		methods[0].Func = func([]reflect.Value) []reflect.Value { return []reflect.Value{reflect.ValueOf(n)} }
		methods[1].Func = func(args []reflect.Value) []reflect.Value {
			calledRegistration = n
			receiverType = args[0].Type()
			return []reflect.Value{reflect.ValueOf(42)}
		}
		styp := ctx.NamedStructOf("main", name, nil)
		typ := ctx.NewMethodSet(styp, 0, 2)
		if i == 0 {
			firstReceiverType = reflect.PointerTo(typ)
		}
		if err := ctx.SetRawMethodsWithIcallKeys(typ, methods, map[int]any{1: "Second"}); err != nil {
			t.Fatal(err)
		}
		v := reflect.New(typ).Interface().(interface {
			First() int
			Second() int
		})
		calledRegistration, receiverType = -1, nil
		if v.First() != i || v.Second() != 42 {
			t.Fatalf("incorrect method dispatch for %s", name)
		}
		if calledRegistration != 0 || receiverType != firstReceiverType {
			t.Fatalf("%s.Second used registration %d and receiver %v, want 0 and %v", name, calledRegistration, receiverType, firstReceiverType)
		}
	}
	if got := ctx.IcallAlloc(); got != 3 {
		t.Fatalf("allocated %d slots, want 3", got)
	}
}

func TestLocalIcallRejectsInvalidKeys(t *testing.T) {
	ctx := reflectx.NewContext()
	defer ctx.Reset()
	v := newIcallCounter(t, ctx, "Unchanged", 1)
	modified := reflectx.MakeMethod("Count", "main", false, reflect.TypeOf(func() int { return 0 }),
		func([]reflect.Value) []reflect.Value { return []reflect.Value{reflect.ValueOf(-1)} })
	for _, keys := range []map[int]any{
		{-1: nil},
		{1: "past end"},
		{0: struct{ X any }{X: []int{1}}},
	} {
		if err := ctx.SetRawMethodsWithIcallKeys(v.Type(), []reflectx.Method{modified}, keys); err == nil {
			t.Fatalf("accepted invalid keys %v", keys)
		}
		checkIcallCounter(t, v, 43)
		if got := ctx.IcallAlloc(); got != 2 {
			t.Fatalf("allocated %d slots after invalid keys %v, want 2", got, keys)
		}
	}
}

func TestLocalIcallResetAll(t *testing.T) {
	reflectx.ResetAll()
	defer reflectx.ResetAll()
	released, reused := reflectx.NewContext(), reflectx.NewContext()
	newIcallCounter(t, released, "BeforeReset", 1)
	newIcallCounter(t, reused, "BeforeReuse", 2)

	reflectx.ResetAll()
	owner := reflectx.NewContext()
	live := newIcallCounter(t, owner, "NewOwner", 3)
	released.Reset()
	if _, used, _ := reflectx.IcallStat(); used != 2 {
		t.Fatalf("reset of a stale context left %d slots, want 2 belonging to the new owner", used)
	}
	rebuilt := newIcallCounter(t, reused, "RebuiltOwner", 4)
	if _, used, _ := reflectx.IcallStat(); used != 4 || reused.IcallAlloc() != 2 {
		t.Fatalf("reused context: total %d, local %d; want 4, 2", used, reused.IcallAlloc())
	}
	checkIcallCounter(t, rebuilt, 46)
	reused.Reset()
	checkIcallCounter(t, live, 45)
}

func TestResetAllRebuildsEmbeddedMethods(t *testing.T) {
	ctx := reflectx.NewContext()
	defer ctx.Reset()
	styp := ctx.NamedStructOf("main", "EmbeddedStringer", []reflect.StructField{
		{Name: "Stringer", Type: reflect.TypeOf((*fmt.Stringer)(nil)).Elem(), Anonymous: true},
	})
	ctx.StructToMethodSet(styp)
	reflectx.ResetAll()
	rebuilt := ctx.StructToMethodSet(styp)
	if ctx.IcallAlloc() == 0 {
		t.Fatal("embedded method set still refers to the released slots")
	}
	v := reflect.New(rebuilt).Elem()
	v.Field(0).Set(reflect.ValueOf(Point{X: 1, Y: 2}))
	if got := v.Interface().(fmt.Stringer).String(); got != "(1,2)" {
		t.Fatalf("String() after reset = %q", got)
	}
}

func BenchmarkIcallProviderInsert(b *testing.B) {
	provider := abi.Default.List()[0]
	info := &abi.MethodInfo{
		Func:    reflect.ValueOf(func(*struct{}) {}),
		Type:    reflect.TypeOf(struct{}{}),
		Pointer: true,
	}
	levels := []int{0, provider.Cap() / 2, provider.Cap() - 1}

	for _, used := range levels {
		b.Run(fmt.Sprintf("Used%d", used), func(b *testing.B) {
			provider.Clear()
			for i := 0; i < used; i++ {
				if _, index := provider.Insert(info); index < 0 {
					b.Fatalf("prefill failed at %d", i)
				}
			}
			b.Cleanup(provider.Clear)

			indices := make([]int, 1)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, index := provider.Insert(info)
				if index < 0 {
					b.Fatal("insert failed")
				}
				indices[0] = index
				provider.Remove(indices)
			}
		})
	}
}
