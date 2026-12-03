//go:build llgo

package reflectx

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/goplus/reflectx/internal/abi"
)

func TestLLGORenameClonedFunction(t *testing.T) {
	type compiled func()
	src := reflect.TypeOf(compiled(nil))
	srcStorage := totype(src).FuncType().PhysicalClosure()
	original := srcStorage.Str_
	clone := NamedTypeOf("example/a", "First", src)
	SetTypeName(clone, "example/b", "Second")
	if clone.Name() != "Second" || clone.PkgPath() != "example/b" || totype(clone).FuncType().PhysicalClosure().Str_ != clone.String() {
		t.Fatal("renamed function and its storage disagree")
	}
	if src.Name() != "compiled" || srcStorage.Str_ != original {
		t.Fatal("renaming the clone changed the compiled function type")
	}
}

func TestLLGoNamedFuncSetUnderlying(t *testing.T) {
	base := NamedTypeOf("example/test", "Handler", reflect.TypeOf(func() {}))
	typ := NewMethodSet(base, 1, 1)
	fn := totype(typ).FuncType()
	physical := fn.PhysicalClosure()
	if typ == base || physical == nil || physical.PublicFuncType() != fn || physical.Uncommon() != fn.Uncommon() || fn.Uncommon().Mcount != 1 {
		t.Fatal("clone did not allocate a linked descriptor pair with method storage")
	}
	if &physical.Fields[0] == &totype(base).FuncType().PhysicalClosure().Fields[0] {
		t.Fatal("clone shares its closure field table with the base")
	}
	ptr := reflect.PointerTo(typ)
	if p := PtrTo(typ); p != ptr || p.Elem() != typ {
		t.Fatal("PtrTo did not round-trip the named function type")
	}
	h := fn.Hash
	source := reflect.ValueOf(func(s string, n ...int) (string, int) { return s, len(n) })
	SetUnderlying(typ, source.Type())
	if &physical.Fields[0] == &closureOf(totype(source.Type()).FuncType()).StructType().Fields[0] {
		t.Fatal("SetUnderlying reused the source closure field table")
	}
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

func TestLLGOStructOfCacheEmbedding(t *testing.T) {
	type A int
	type B int
	ctx := NewContext()
	fs := []reflect.StructField{
		{Name: "A", Type: reflect.TypeOf(A(0)), Anonymous: true},
		{Name: "B", Type: reflect.TypeOf(B(0))},
	}
	a := ctx.StructOf(fs)
	fs[0].Anonymous, fs[1].Anonymous = false, true
	b := ctx.StructOf(fs)
	if a == b || !b.Field(1).Anonymous || ctx.StructOf(fs) != b {
		t.Fatal("cache did not distinguish embedding with the same normalized layout")
	}
	fs[0].Anonymous, fs[1].Anonymous = true, false
	fs[0].Name = ""
	if ctx.StructOf(fs) != a {
		t.Fatal("implicit embedded name did not reuse the cached type")
	}
}

func TestLLGOStructOfBlankMapKey(t *testing.T) {
	typ := NewContext().StructOf([]reflect.StructField{
		{Name: "_", PkgPath: "p", Type: reflect.TypeOf((*int)(nil))},
	})
	a, b := reflect.New(typ).Elem(), reflect.New(typ).Elem()
	Field(a, 0).Set(reflect.ValueOf(new(int)))
	x, y := a.Interface(), b.Interface()
	if x != y || !map[any]bool{x: true}[y] {
		t.Fatal("blank pointer affected interface equality or map lookup")
	}
	if totype(typ).TFlag&tflagRegularMemory != 0 {
		t.Fatal("blank field included in raw-memory hash")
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

//llgo:cdecl
type llgoNativeFunc func(int32) int32

//llgo:cdecl
type llgoNativeAggregateFunc func([64]int64)

func TestLLGoNamedNativeFunc(t *testing.T) {
	source := reflect.TypeOf(llgoNativeFunc(nil))
	base := NamedTypeOf("example/test", "Callback", source)
	typ := NewMethodSet(base, 1, 1)
	fn := totype(typ).FuncType()
	u := fn.Uncommon()
	ptr := reflect.PointerTo(typ)
	if fn.TFlag&abi.TFlagNative == 0 || fn.PhysicalClosure() != nil || u.Mcount != 1 || unsafe.Pointer(u) != unsafe.Add(unsafe.Pointer(fn), unsafe.Sizeof(*fn)) {
		t.Fatal("named native function did not retain inline method storage")
	}
	if typ.Name() != "Callback" || typ.PkgPath() != "example/test" || ptr.Elem() != typ || fn.Kind_ != totype(source).Kind_ {
		t.Fatal("incorrect named native function metadata")
	}
	hash := fn.Hash
	for _, src := range []reflect.Type{reflect.TypeOf(llgoNativeAggregateFunc(nil)), source} {
		SetUnderlying(typ, src)
		if fn.TFlag&(abi.TFlagNative|abi.TFlagDirectGoCallback) != totype(src).TFlag&(abi.TFlagNative|abi.TFlagDirectGoCallback) || fn.Kind_ != totype(src).Kind_ || typ.In(0) != src.In(0) || typ.NumOut() != src.NumOut() {
			t.Fatalf("native ABI or signature differs from %v", src)
		}
		if fn.Hash != hash || fn.Uncommon() != u || reflect.PointerTo(typ) != ptr || base.In(0) != source.In(0) {
			t.Fatal("native update changed identity, storage, or source signature")
		}
	}
}

func TestLLGoSetUnderlyingRejectsMixedFuncLayouts(t *testing.T) {
	native := NamedTypeOf("p", "Native", reflect.TypeOf(llgoNativeFunc(nil)))
	closure := NamedTypeOf("p", "Closure", reflect.TypeOf(func() {}))
	for _, pair := range [][2]reflect.Type{{native, closure}, {closure, native}} {
		func(dst, src reflect.Type) {
			before := *totype(dst).FuncType()
			defer func() {
				if recover() == nil || dst.NumIn() != len(before.In()) || totype(dst).TFlag != before.TFlag {
					t.Fatalf("mixed layout update of %v was not rejected before mutation", dst)
				}
			}()
			SetUnderlying(dst, src)
		}(pair[0], pair[1])
	}
}
