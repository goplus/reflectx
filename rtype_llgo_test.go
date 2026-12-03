//go:build llgo

package reflectx

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"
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

func TestLLGOStructFieldABI(t *testing.T) {
	type Embedded int
	typ := reflect.TypeOf(struct {
		Embedded
		_       int
		private string
	}{})
	if got, want := unsafe.Sizeof(structField{}), 3*unsafe.Sizeof(uintptr(0)); got != want {
		t.Fatalf("StructField size = %d, want %d", got, want)
	}
	for i, f := range toStructType(totype(typ)).Fields {
		want := typ.Field(i)
		if f.Embedded() != want.Anonymous || f.Exported() != want.IsExported() || f.Blank() != (want.Name == "_") || f.Offset != want.Offset || toType(f.Typ) != want.Type {
			t.Fatalf("wrong ABI metadata for field %d (%s)", i, want.Name)
		}
	}
}

func TestLLGOStructOfEmbeddedAndBlank(t *testing.T) {
	type LongEmbeddedFieldNameBeyondShortHeader struct{ X int }
	tag := reflect.StructTag(strings.Repeat("a", 135))
	fs := []reflect.StructField{
		{Name: "LongEmbeddedFieldNameBeyondShortHeader", Type: reflect.TypeOf((*LongEmbeddedFieldNameBeyondShortHeader)(nil)), Tag: tag},
		{Name: "_", PkgPath: "p", Type: reflect.TypeOf(0), Tag: "first"},
		{Name: "_", PkgPath: "p", Type: reflect.TypeOf(0), Tag: tag},
	}
	plain := reflect.StructOf(fs)
	fs[0].Anonymous = true
	fs[0].Name = ""
	ctx := NewContext()
	typ := ctx.StructOf(fs)
	if again := ctx.StructOf(fs); again != typ {
		t.Fatal("embedded type was not cached")
	}
	if plain.Field(0).Anonymous {
		t.Fatal("StructOf modified reflect's cached type")
	}
	if _, ok := typ.FieldByName("X"); !ok {
		t.Fatal("embedded field did not promote X")
	}
	for i, want := range fs {
		got := typ.Field(i)
		if i == 0 {
			want.Name = want.Type.Elem().Name()
		}
		if got.Name != want.Name || got.Type != want.Type || got.Anonymous != want.Anonymous || got.Tag != want.Tag || got.PkgPath != want.PkgPath {
			t.Fatalf("field %d = %+v, want %+v", i, got, want)
		}
	}
	a, b := reflect.New(typ).Elem(), reflect.New(typ).Elem()
	Field(a, 1).SetInt(1)
	Field(a, 2).SetInt(2)
	if a.Interface() != b.Interface() {
		t.Fatal("blank fields affected equality")
	}
}

func TestLLGOBlankFieldTableIsolation(t *testing.T) {
	type original int
	type replacement int
	from, to := reflect.TypeOf(original(0)), reflect.TypeOf(replacement(0))
	fields := []reflect.StructField{
		{Name: "_", PkgPath: "p", Type: reflect.TypeOf(0)},
		{Name: "Value", Type: from},
	}
	plain := reflect.StructOf(fields)
	typ := NewContext().StructOf(fields)
	UpdateField(typ, map[reflect.Type]reflect.Type{from: to})
	if got := typ.Field(1).Type; got != to {
		t.Fatalf("updated field type = %v, want %v", got, to)
	}
	if got := plain.Field(1).Type; got != from {
		t.Fatalf("reflect.StructOf field type changed to %v, want %v", got, from)
	}
}

func TestLLGOPublicFuncTypeOfOrdinaryStruct(t *testing.T) {
	type ordinary struct{ F func() }
	for _, typ := range []reflect.Type{reflect.TypeOf(ordinary{}), reflect.TypeOf(struct{ F func() }{})} {
		if toStructType(totype(typ)).PublicFuncType() != nil {
			t.Errorf("PublicFuncType(%v) returned a function", typ)
		}
	}
}
