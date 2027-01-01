//go:build llgo

package reflectx

import (
	"reflect"
	"runtime"
)

// SupportMethodBind reports whether this build can optimize method bindings.
const SupportMethodBind = runtime.GOARCH != "wasm" && runtime.GOARCH != "wasm32"

func (ctx *Context) bindRawMethods(typ reflect.Type, methods []Method, binds []MethodBind) error {
	return ctx.installMethods(typ, methods, false, binds)
}

// Keep Tfn as a MakeFunc value: rtypeMethodX uses the type-wide user-method
// flag to interpret it. Only the interface entry can vary per method.
func bindInterfaceMethod(typ reflect.Type, direct bool, m Method, b MethodBind, entry *ifnValue) {
	if !SupportMethodBind || b.Receiver == nil {
		return
	}
	ptr := b.Receiver.Kind() == reflect.Ptr
	if ptr != m.Pointer {
		return
	}
	src := toElem(b.Receiver)
	if len(b.Index) == 0 {
		if !compatibleReceiver(typ, src) {
			return
		}
	} else {
		// Only an inline zero-offset field has the same address as the owner.
		t := typ
		for _, i := range b.Index {
			f := t.Field(i)
			if f.Offset != 0 || f.Type.Kind() == reflect.Ptr {
				return
			}
			t = f.Type
		}
	}
	if !ptr && (direct != totype(src).IsDirectIface() || b.Indirect) {
		return
	}
	var off textOff
	if b.Func.IsValid() {
		// Indirect value interfaces pass *T; the supplied function expects T.
		if !ptr && !direct {
			return
		}
		off = textOff(addDynamicMethodOff(b.Func.Interface()))
	} else {
		if src.Kind() == reflect.Interface || isMethod(src) || isMethod(b.Receiver) || !methodIsExported(m.Name) {
			return
		}
		rt := totype(b.Receiver)
		for _, am := range rtypeMethods(rt) {
			if am.Ifn != 0 && rtype_nameOff(rt, am.Name).Name() == m.Name && rtype_typeOff(rt, am.Mtyp) == totype(m.Type) {
				// A static text offset is relative to its original type descriptor.
				off = resolveReflectText(rtype_textOff(rt, am.Ifn))
				break
			}
		}
	}
	if off == 0 {
		return
	}
	if ptr {
		entry.pmethod.Ifn = off
	} else {
		entry.method.Ifn = off
	}
}

// Named struct descriptors can carry different package paths even when
// all their fields are exported. Compare the fields in that case.
func compatibleReceiver(owner, src reflect.Type) bool {
	if owner.Kind() != src.Kind() || owner.Size() != src.Size() || owner.Align() != src.Align() {
		return false
	}
	if owner.Kind() != reflect.Struct {
		return reflect.PointerTo(owner).ConvertibleTo(reflect.PointerTo(src))
	}
	if owner.NumField() != src.NumField() {
		return false
	}
	for i := 0; i < owner.NumField(); i++ {
		a, b := owner.Field(i), src.Field(i)
		if a.Name != b.Name || a.Type != b.Type || a.PkgPath != b.PkgPath || a.Offset != b.Offset || a.Anonymous != b.Anonymous {
			return false
		}
	}
	return true
}
