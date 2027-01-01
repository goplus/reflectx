//go:build !llgo

package reflectx

import "reflect"

// SupportMethodBind reports whether this build can optimize method bindings.
const SupportMethodBind = false

func (ctx *Context) bindRawMethods(typ reflect.Type, methods []Method, binds []MethodBind) error {
	return ctx.SetRawMethods(typ, methods)
}
