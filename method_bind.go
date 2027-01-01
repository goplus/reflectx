package reflectx

import (
	"fmt"
	"reflect"
)

// MethodBind describes an implementation equivalent to Method.Func. Its zero
// value requests ordinary callback dispatch. Always provide the callback for
// reflection and for builds or receiver layouts that cannot use the binding.
type MethodBind struct {
	Receiver reflect.Type  // Declared receiver, including * for pointer methods.
	Index    []int         // Embedded field path, excluding the final method index.
	Indirect bool          // Selection involves indirection.
	Func     reflect.Value // Optional typed function with Receiver as its first argument.
}

// SetRawMethodsEx is SetRawMethods with optional implementation hints. If
// non-nil, binds must parallel the complete, sorted methods slice. Index is
// read only during registration. Bindings must preserve the callback's behavior,
// including any overrides. Unsupported bindings fall back to Method.Func.
func (ctx *Context) SetRawMethodsEx(typ reflect.Type, methods []Method, binds []MethodBind) error {
	if binds == nil {
		return ctx.SetRawMethods(typ, methods)
	}
	if len(binds) != len(methods) {
		return fmt.Errorf("reflectx: got %d bindings for %d methods", len(binds), len(methods))
	}
	for i, b := range binds {
		if b.Receiver == nil && len(b.Index) == 0 && !b.Func.IsValid() && !b.Indirect {
			continue
		}
		m := methods[i]
		if b.Receiver == nil || m.Func == nil || m.Type == nil || m.Type.Kind() != reflect.Func {
			return fmt.Errorf("reflectx: incomplete binding for %s", m.Name)
		}
		if b.Func.IsValid() {
			if b.Func.Kind() != reflect.Func || b.Func.IsNil() || !b.Func.CanInterface() || !matchesMethodFunc(b.Func.Type(), b.Receiver, m.Type) {
				return fmt.Errorf("reflectx: invalid function for %s", m.Name)
			}
		}
		field := typ
		for _, j := range b.Index {
			field = toElem(field)
			if field.Kind() != reflect.Struct || j < 0 || j >= field.NumField() || !field.Field(j).Anonymous {
				return fmt.Errorf("reflectx: invalid embedded field path for %s", m.Name)
			}
			field = field.Field(j).Type
		}
		if len(b.Index) > 0 && toElem(field) != toElem(b.Receiver) {
			return fmt.Errorf("reflectx: receiver mismatch for %s", m.Name)
		}
	}
	return ctx.bindRawMethods(typ, methods, binds)
}

func matchesMethodFunc(fn, recv, sig reflect.Type) bool {
	if fn.NumIn() != sig.NumIn()+1 || fn.In(0) != recv || fn.NumOut() != sig.NumOut() || fn.IsVariadic() != sig.IsVariadic() {
		return false
	}
	for i := 0; i < sig.NumIn(); i++ {
		if fn.In(i+1) != sig.In(i) {
			return false
		}
	}
	for i := 0; i < sig.NumOut(); i++ {
		if fn.Out(i) != sig.Out(i) {
			return false
		}
	}
	return true
}
