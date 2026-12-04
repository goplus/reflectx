// Copyright 2009 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package reflect implements run-time reflection, allowing a program to
// manipulate objects with arbitrary types. The typical use is to take a value
// with static type interface{} and extract its dynamic type information by
// calling TypeOf, which returns a Type.
//
// A call to ValueOf returns a Value representing the run-time data.
// Zero takes a Type and returns a Value representing a zero value
// for that type.
//
// See "The Laws of Reflection" for an introduction to reflection in Go:
// https://golang.org/doc/articles/laws_of_reflection.html

package reflectx

import (
	"reflect"
	"unsafe"

	"github.com/goplus/reflectx/internal/abi"
)

// Type aliases to internal/abi types
type rtype = abi.Type
type tflag = abi.TFlag
type method = abi.Method
type imethod = abi.Imethod
type uncommonType = abi.UncommonType
type structField = abi.StructField
type arrayType = abi.ArrayType
type chanType = abi.ChanType
type interfaceType = abi.InterfaceType
type ptrType = abi.PtrType
type sliceType = abi.SliceType
type structType = abi.StructType
type funcType = abi.FuncType
type mapType = abi.MapType

const (
	tflagUncommon      = abi.TFlagUncommon
	tflagExtraStar     = abi.TFlagExtraStar
	tflagNamed         = abi.TFlagNamed
	tflagRegularMemory = abi.TFlagRegularMemory
)

// add returns p+x.
//
// The whySafe string is ignored, so that the function still inlines
// as efficiently as p+x, but all call sites should use the string to
// record why the addition is safe, which is to say why the addition
// does not cause x to advance to the very end of p's allocation
// and therefore point incorrectly at the next block in memory.
func add(p unsafe.Pointer, x uintptr, whySafe string) unsafe.Pointer {
	return unsafe.Pointer(uintptr(p) + x)
}

// go/src/cmd/compile/internal/gc/alg.go#algtype1
// IsRegularMemory reports whether t can be compared/hashed as regular memory.
func isRegularMemory(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Func, reflect.Map, reflect.Slice, reflect.String, reflect.Interface:
		return false
	case reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return false
	case reflect.Array:
		b := isRegularMemory(t.Elem())
		if b {
			return true
		}
		if t.Len() == 0 {
			return true
		}
		return b
	case reflect.Struct:
		n := t.NumField()
		switch n {
		case 0:
			return true
		case 1:
			f := t.Field(0)
			if f.Name == "_" {
				return false
			}
			return isRegularMemory(f.Type)
		default:
			for i := 0; i < n; i++ {
				f := t.Field(i)
				if f.Name == "_" || !isRegularMemory(f.Type) || ispaddedfield(t, i) {
					return false
				}
			}
		}
	}
	return true
}

// ispaddedfield reports whether the i'th field of struct type t is followed
// by padding.
func ispaddedfield(t reflect.Type, i int) bool {
	end := t.Size()
	if i+1 < t.NumField() {
		end = t.Field(i + 1).Offset
	}
	fd := t.Field(i)
	return fd.Offset+fd.Type.Size() != end
}

// Method describes a method to install in a dynamic method set.
// Reusing a positive FuncId within its cache scope reuses the first method
// entry. Its name, signature, callback and receiver layout must be compatible
// with every registration using that ID.
type Method struct {
	Name    string
	PkgPath string
	Type    reflect.Type                          // Function signature without the receiver.
	Func    func([]reflect.Value) []reflect.Value // The first argument is the receiver.
	FuncId  int                                   // Positive IDs enable sharing; zero registers each method independently.
	Pointer bool                                  // Whether the method has a pointer receiver.
	Local   bool                                  // Scope a positive FuncId to the registering Context. The default scope is process-wide.
}

func toStructType(t *rtype) *structType {
	return (*structType)(unsafe.Pointer(t))
}

func toKindType(t *rtype) unsafe.Pointer {
	return unsafe.Pointer(t)
}

// emptyInterface is the header for an interface{} value.
type emptyInterface struct {
	typ  *rtype
	word unsafe.Pointer
}

func totype(typ reflect.Type) *rtype {
	e := (*emptyInterface)(unsafe.Pointer(&typ))
	return (*rtype)(e.word)
}

func tovalue(v *reflect.Value) *Value {
	return (*Value)(unsafe.Pointer(v))
}

func toValue(v Value) reflect.Value {
	return *(*reflect.Value)(unsafe.Pointer(&v))
}

//go:linkname toType reflect.toType
func toType(t *rtype) reflect.Type

// Dynamic descriptors have their own identity. Use FNV-1, as runtime reflection
// does for derived types, and preserve this hash when cloning method storage.
func dynamicNamedTypeHash(pkgpath, name string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(pkgpath); i++ {
		h = h*16777619 ^ uint32(pkgpath[i])
	}
	h = h * 16777619 // Separate the package path from the type name with a zero byte.
	for i := 0; i < len(name); i++ {
		h = h*16777619 ^ uint32(name[i])
	}
	return h
}
