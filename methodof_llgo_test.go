//go:build llgo

package reflectx

import (
	"reflect"
	"testing"
)

func TestLLGoMethodSetTypesCanBeAllocated(t *testing.T) {
	ctx := NewContext()
	defer ctx.Reset()
	base := NamedTypeOf("test", "AllocMethodSet", reflect.TypeOf(struct{ N int }{}))
	typ := ctx.NewMethodSet(base, 1, 1)
	m := MakeMethod("Do", "", false, reflect.TypeOf((func())(nil)), func([]reflect.Value) []reflect.Value { return nil })
	if err := ctx.SetRawMethods(typ, []Method{m}); err != nil {
		t.Fatal(err)
	}
	for _, rt := range []reflect.Type{typ, reflect.PointerTo(typ)} {
		if !isMethod(rt) {
			t.Fatalf("%v is missing the installed method set marker", rt)
		}
		if got := reflect.New(rt).Elem().Type(); got != rt {
			t.Fatalf("reflect.New(%v).Elem().Type() = %v", rt, got)
		}
	}
}
