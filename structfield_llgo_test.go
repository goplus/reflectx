//go:build llgo

package reflectx

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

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
