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

func bindMethodEntries(typ reflect.Type, direct bool, m Method, b MethodBind, entry *ifnValue) {
	if !SupportMethodBind || b.Receiver == nil {
		return
	}
	ptr := b.Receiver.Kind() == reflect.Ptr
	if ptr != m.Pointer {
		return
	}
	src := toElem(b.Receiver)
	embedded := len(b.Index) != 0
	if embedded {
		// Promoting a pointer method through an inline field must check the
		// outer pointer, even at offset zero and for a nil-aware inner method.
		if ptr {
			return
		}
		t := typ
		for _, i := range b.Index {
			f := t.Field(i)
			if f.Offset != 0 || f.Type.Kind() == reflect.Ptr {
				return
			}
			t = f.Type
		}
	} else if !compatibleReceiver(typ, src) {
		return
	}
	ifnOK := ptr || (!b.Indirect && direct == totype(src).IsDirectIface())
	// For a value method, the *Owner wrapper still dereferences and checks
	// the pointer before calling the method.
	dst := &entry.method
	if ptr {
		dst = &entry.pmethod
	}
	if b.Func.IsValid() {
		// A typed function receives T; indirect interface dispatch receives *T.
		ifnOK = ifnOK && (ptr || direct)
		if embedded && !ifnOK {
			return
		}
		off := textOff(addDynamicMethodOff(b.Func.Interface()))
		if off != 0 {
			if !embedded {
				dst.Tfn = off
			}
			if ifnOK {
				dst.Ifn = off
			}
		}
		return
	}
	if src.Kind() == reflect.Interface || isMethod(src) || isMethod(b.Receiver) || !methodIsExported(m.Name) {
		return
	}
	rt := totype(b.Receiver)
	for _, am := range rtypeMethods(rt) {
		if rtype_nameOff(rt, am.Name).Name() != m.Name || rtype_typeOff(rt, am.Mtyp) != totype(m.Type) {
			continue
		}
		if !embedded {
			// Unlike Ifn, Tfn expects the method expression's receiver by value
			// for value methods, regardless of how it is boxed in an interface.
			if off := bindStaticText(rt, am.Tfn); off != 0 {
				dst.Tfn = off
			}
		}
		if ifnOK {
			if off := bindStaticText(rt, am.Ifn); off != 0 {
				dst.Ifn = off
			}
		}
		return
	}
}

func bindStaticText(src *rtype, off textOff) textOff {
	if off == 0 || dynamicMethodTfn(src, off) {
		return 0
	}
	return resolveReflectText(rtype_textOff(src, off))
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
