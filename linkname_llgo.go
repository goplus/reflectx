//go:build llgo

package reflectx

import (
	"github.com/goplus/reflectx/internal/abi"
	"reflect"
	"unsafe"
)

type nameOff = abi.NameOff
type typeOff = abi.TypeOff
type textOff = abi.TextOff

//go:linkname addReflectOff runtime.rtReflectAddOff
func addReflectOff(unsafe.Pointer) int32

//go:linkname resolveReflectOff runtime.rtReflectResolveOff
func resolveReflectOff(unsafe.Pointer, int32) unsafe.Pointer

//go:linkname addDynamicMethodOff runtime.rtReflectAddDynamicMethodOff
func addDynamicMethodOff(any) int32
func resolveTypeOff(p unsafe.Pointer, o int32) unsafe.Pointer { return resolveReflectOff(p, o) }
func resolveTextOff(p unsafe.Pointer, o int32) unsafe.Pointer { return resolveReflectOff(p, o) }
func resolveNameOff(p unsafe.Pointer, o int32) unsafe.Pointer { return resolveReflectOff(p, o) }
func PtrTo(t reflect.Type) reflect.Type                       { return reflect.PointerTo(t) }
func resolveReflectType(t *rtype) typeOff                     { return typeOff(addReflectOff(unsafe.Pointer(t))) }
func resolveReflectText(p unsafe.Pointer) textOff             { return textOff(addReflectOff(p)) }
func resolveReflectName(n name) nameOff                       { return nameOff(addReflectOff(unsafe.Pointer(n.Bytes))) }
func rtype_nameOff(t *rtype, off nameOff) name {
	return name{Bytes: (*byte)(resolveNameOff(unsafe.Pointer(t), int32(off)))}
}
func rtype_typeOff(t *rtype, off typeOff) *rtype {
	return (*rtype)(resolveTypeOff(unsafe.Pointer(t), int32(off)))
}
func rtype_textOff(t *rtype, off textOff) unsafe.Pointer {
	return resolveTextOff(unsafe.Pointer(t), int32(off))
}

// LLGo tags dynamic method closures in TextOff. Relative offsets can be negative.
func dynamicMethodTfn(_ *rtype, off textOff) bool {
	const dynMethodTag = 1 << 28
	const otherTags = 1<<29 | 1<<30
	return off > 0 && off&(dynMethodTag|otherTags) == dynMethodTag
}
