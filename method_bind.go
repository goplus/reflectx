package reflectx

import "reflect"

// MethodBind describes an implementation equivalent to Method.Func. Its zero
// value requests ordinary callback dispatch. Always provide the callback for
// entry points and receiver layouts that cannot use the binding.
type MethodBind struct {
	Receiver reflect.Type  // Declared receiver, including * for pointer methods.
	Index    []int         // Embedded field path, excluding the final method index.
	Indirect bool          // Selection involves indirection.
	Func     reflect.Value // Optional typed function with Receiver as its first argument.
}

// SetRawMethodsEx is SetRawMethods with optional implementation hints. The
// same unchecked preconditions apply to methods. A non-nil binds slice must
// parallel the complete, sorted methods slice; a
// length mismatch disables all hints. Invalid or unsupported hints use
// Method.Func for that method. Valid hints must preserve the callback's
// behavior, including any overrides. Index is read only during registration.
func (ctx *Context) SetRawMethodsEx(typ reflect.Type, methods []Method, binds []MethodBind) error {
	return ctx.setRawMethods(typ, methods, binds)
}

func validMethodBind(typ reflect.Type, m Method, b MethodBind) bool {
	if b.Receiver == nil || m.Func == nil {
		return false
	}
	if b.Func.IsValid() && (b.Func.Kind() != reflect.Func || b.Func.IsNil() || !b.Func.CanInterface() || !matchesMethodFunc(b.Func.Type(), b.Receiver, m.Type)) {
		return false
	}
	field := typ
	for _, j := range b.Index {
		field = toElem(field)
		if field.Kind() != reflect.Struct || j < 0 || j >= field.NumField() || !field.Field(j).Anonymous {
			return false
		}
		field = field.Field(j).Type
	}
	return len(b.Index) == 0 || toElem(field) == toElem(b.Receiver)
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
