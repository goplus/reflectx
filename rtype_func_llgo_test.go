//go:build llgo

package reflectx

import (
	"reflect"
	"testing"
)

func TestLLGoNamedFuncSetUnderlying(t *testing.T) {
	base := NamedTypeOf("example/test", "Handler", reflect.TypeOf(func() {}))
	typ := NewMethodSet(base, 1, 1)
	fn := totype(typ).FuncType()
	physical := fn.PhysicalClosure()
	if typ == base || physical == nil || physical.PublicFuncType() != fn || physical.Uncommon() != fn.Uncommon() || fn.Uncommon().Mcount != 1 {
		t.Fatal("clone did not allocate a linked descriptor pair with method storage")
	}
	ptr := reflect.PointerTo(typ)
	h := fn.Hash
	source := reflect.ValueOf(func(s string, n ...int) (string, int) { return s, len(n) })
	SetUnderlying(typ, source.Type())
	if typ.Name() != "Handler" || typ.PkgPath() != "example/test" || fn.Hash != h || reflect.PointerTo(typ) != ptr || ptr.Elem() != typ || fn.PhysicalClosure() != physical {
		t.Fatal("underlying update changed named function identity")
	}
	if typ.NumIn() != 2 || typ.NumOut() != 2 || !typ.IsVariadic() || base.NumIn() != 0 {
		t.Fatal("incorrect cloned signature")
	}
	result := source.Convert(typ).Call([]reflect.Value{reflect.ValueOf("value"), reflect.ValueOf(42)})
	if result[0].String() != "value" || result[1].Int() != 1 {
		t.Fatal("wrong call result")
	}
	SetUnderlying(typ, base)
	if typ.IsVariadic() || typ.NumIn() != 0 || typ.NumOut() != 0 || physical.Fields[0].Typ != closureOf(totype(base).FuncType()).StructType().Fields[0].Typ {
		t.Fatal("empty underlying signature was not restored")
	}
}
