package reflectx

import (
	"bytes"
	"io"
	"reflect"
	"runtime"
	"testing"
)

// Adapted from LLGo test/ixgo's hybrid Read and Close scenario.
func TestMethodBindHybrid(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	for _, tc := range []struct {
		name string
		pad  bool
		bind bool
	}{{"Inline", false, true}, {"Offset", true, true}, {"Unbound", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			fields := []reflect.StructField{{Name: "Buffer", Type: reflect.TypeOf(bytes.Buffer{}), Anonymous: true}}
			if tc.pad {
				fields = append([]reflect.StructField{{Name: "Pad", Type: reflect.TypeOf(0)}}, fields...)
			}
			i := len(fields) - 1
			typ := ctx.NewMethodSet(ctx.NamedStructOf("test", tc.name, fields), 0, 2)
			calls, closed := 0, 0
			ms := []Method{
				MakeMethod("Close", "", true, reflect.TypeOf((func() error)(nil)), func([]reflect.Value) []reflect.Value {
					closed++
					return []reflect.Value{reflect.Zero(reflect.TypeOf((*error)(nil)).Elem())}
				}),
				MakeMethod("Read", "", true, reflect.TypeOf((func([]byte) (int, error))(nil)), func(a []reflect.Value) []reflect.Value {
					calls++
					return a[0].Elem().Field(i).Addr().MethodByName("Read").Call(a[1:])
				}),
			}
			var binds []MethodBind
			if tc.bind {
				binds = []MethodBind{{}, {Receiver: reflect.TypeOf((*bytes.Buffer)(nil)), Index: []int{i}, Indirect: true}}
			}
			if err := ctx.SetRawMethodsEx(typ, ms, binds); err != nil {
				t.Fatal(err)
			}
			v := reflect.New(typ)
			buf := v.Elem().Field(i).Addr().Interface().(*bytes.Buffer)
			buf.WriteString("hybrid")
			rc := v.Interface().(io.ReadCloser)
			runtime.GC()
			data, err := io.ReadAll(rc)
			if err != nil || string(data) != "hybrid" {
				t.Fatalf("ReadAll = %q, %v", data, err)
			}
			if err := io.Closer(rc).Close(); err != nil || closed != 1 {
				t.Fatalf("Close: %v, count %d", err, closed)
			}
			if calls == 0 {
				t.Fatalf("unexpected Read callback count %d", calls)
			}
			before := calls
			buf.WriteString("abc")
			m, ok := MethodByName(v.Type(), "Read")
			if !ok {
				t.Fatal("missing Read")
			}
			p := make([]byte, 3)
			m.Func.Call([]reflect.Value{v, reflect.ValueOf(p)})
			if string(p) != "abc" || calls != before+1 {
				t.Fatalf("reflect Read = %q, calls %d", p, calls)
			}
		})
	}
}

type bindBox struct{ P *int }
type bindReader interface{ Read() int }

func bindRead(b bindBox) int {
	if b.P == nil {
		return -1
	}
	return *b.P
}

func TestMethodBindTyped(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	bonus := 2
	for _, tc := range []struct {
		name string
		fn   reflect.Value
		want int
	}{
		{"Compiled", reflect.ValueOf(bindRead), 40},
		{"Closure", reflect.ValueOf(func(b bindBox) int { return bindRead(b) + bonus }), 42},
		{"MakeFunc", reflect.MakeFunc(reflect.TypeOf(bindRead), func(a []reflect.Value) []reflect.Value {
			return []reflect.Value{reflect.ValueOf(bindRead(a[0].Interface().(bindBox)) * 2)}
		}), 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := reflect.TypeOf(bindBox{})
			typ := ctx.NewMethodSet(NamedTypeOf("test", tc.name, src), 1, 1)
			calls := 0
			m := MakeMethod("Read", "", false, reflect.TypeOf((func() int)(nil)), func(a []reflect.Value) []reflect.Value {
				calls++
				return tc.fn.Call([]reflect.Value{reflect.ValueOf(bindBox{a[0].Field(0).Interface().(*int)})})
			})
			if err := ctx.SetRawMethodsEx(typ, []Method{m}, []MethodBind{{Receiver: src, Func: tc.fn}}); err != nil {
				t.Fatal(err)
			}
			v := reflect.New(typ)
			n := 40
			v.Elem().Field(0).Set(reflect.ValueOf(&n))
			runtime.GC()
			if got := v.Elem().Interface().(bindReader).Read(); got != tc.want || (calls == 0) != SupportMethodBind {
				t.Fatalf("Read=%d, calls=%d", got, calls)
			}
			if got := v.Interface().(bindReader).Read(); got != tc.want {
				t.Fatalf("pointer Read=%d", got)
			}
			calls = 0
			method, _ := MethodByName(typ, "Read")
			if got := int(method.Func.Call([]reflect.Value{v.Elem()})[0].Int()); got != tc.want || (calls == 0) != SupportMethodBind {
				t.Fatalf("reflect Read=%d, callbacks=%d", got, calls)
			}
			if got := tc.fn.Interface().(func(bindBox) int)(bindBox{&n}); got != tc.want {
				t.Fatalf("original Read=%d", got)
			}
		})
	}
}

func TestMethodBindErrors(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	src := reflect.TypeOf(bindBox{})
	typ := ctx.NewMethodSet(NamedTypeOf("test", "Invalid", src), 1, 1)
	ms := []Method{MakeMethod("Read", "", false, reflect.TypeOf((func() int)(nil)), func([]reflect.Value) []reflect.Value { return []reflect.Value{reflect.ValueOf(1)} })}
	for i, b := range [][]MethodBind{{}, {{Receiver: src, Index: []int{2}}}, {{Receiver: src, Func: reflect.ValueOf(func() {})}}, {{Func: reflect.ValueOf(bindRead)}}} {
		if err := ctx.SetRawMethodsEx(typ, ms, b); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
	if err := ctx.SetRawMethodsEx(typ, ms, []MethodBind{{}}); err != nil {
		t.Fatal(err)
	}
}

func TestMethodBindTypeMismatch(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	embedded := reflect.TypeOf(BindNilInner{})
	typ := ctx.NewMethodSet(ctx.NamedStructOf("test", "Mismatch", []reflect.StructField{
		{Name: "BindNilInner", Type: embedded, Anonymous: true},
	}), 1, 1)
	m := MakeMethod("Read", "", false, reflect.TypeOf((func(int) int)(nil)), func([]reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(1)}
	})
	for _, tc := range []struct {
		name string
		bind MethodBind
		want string
	}{
		{"Receiver", MethodBind{Receiver: reflect.TypeOf(bindBox{}), Index: []int{0}}, "reflectx: receiver mismatch for Read"},
		{"Parameter", MethodBind{Receiver: embedded, Func: reflect.ValueOf(func(BindNilInner, string) int { return 0 })}, "reflectx: invalid function for Read"},
		{"Result", MethodBind{Receiver: embedded, Func: reflect.ValueOf(func(BindNilInner, int) string { return "" })}, "reflectx: invalid function for Read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ctx.SetRawMethodsEx(typ, []Method{m}, []MethodBind{tc.bind}); err == nil || err.Error() != tc.want {
				t.Fatalf("SetRawMethodsEx error = %v, want %q", err, tc.want)
			}
		})
	}
}

// A cached fallback may be reused by an owner with no binding hint.
func TestMethodBindLocalCache(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	src := reflect.TypeOf(bindBox{})
	calls := 0
	m := MakeMethod("Read", "", false, reflect.TypeOf((func() int)(nil)), func(a []reflect.Value) []reflect.Value {
		calls++
		return []reflect.Value{reflect.ValueOf(bindRead(bindBox{a[0].Field(0).Interface().(*int)}))}
	})
	m.Local, m.FuncId = true, 1
	for _, name := range []string{"Bound", "Fallback"} {
		typ := ctx.NewMethodSet(NamedTypeOf("test", name, src), 1, 1)
		var binds []MethodBind
		if name == "Bound" {
			binds = []MethodBind{{Receiver: src, Func: reflect.ValueOf(bindRead)}}
		}
		if err := ctx.SetRawMethodsEx(typ, []Method{m}, binds); err != nil {
			t.Fatal(err)
		}
		calls = 0
		if got := reflect.Zero(typ).Interface().(bindReader).Read(); got != -1 || (calls == 0) != (SupportMethodBind && name == "Bound") {
			t.Fatalf("%s: Read=%d, calls=%d", name, got, calls)
		}
	}
}

type BindNilInner struct{ N int }

func (p *BindNilInner) Read() int {
	if p == nil {
		return -1
	}
	return p.N
}

func TestMethodBindEmbeddedNil(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	inner := reflect.TypeOf(BindNilInner{})
	typ := ctx.NewMethodSet(ctx.NamedStructOf("test", "NilOuter", []reflect.StructField{{Name: "BindNilInner", Type: inner, Anonymous: true}}), 0, 1)
	m := MakeMethod("Read", "", true, reflect.TypeOf((func() int)(nil)), func(a []reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(a[0].Elem().Field(0).Addr().Interface().(*BindNilInner).Read())}
	})
	if err := ctx.SetRawMethodsEx(typ, []Method{m}, []MethodBind{{Receiver: reflect.PointerTo(inner), Index: []int{0}, Indirect: true}}); err != nil {
		t.Fatal(err)
	}
	nilValue := reflect.Zero(reflect.PointerTo(typ))
	method, _ := MethodByName(nilValue.Type(), "Read")
	for _, tc := range []struct {
		name string
		call func()
	}{{"Interface", func() { nilValue.Interface().(bindReader).Read() }}, {"Reflection", func() { method.Func.Call([]reflect.Value{nilValue}) }}} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("nil outer receiver did not panic")
				}
			}()
			tc.call()
		})
	}
}
