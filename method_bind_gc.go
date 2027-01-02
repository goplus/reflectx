//go:build !llgo

package reflectx

import "reflect"

// SupportMethodBind reports whether this build can optimize method bindings.
const SupportMethodBind = false

func (ctx *Context) setRawMethods(typ reflect.Type, methods []Method, _ []MethodBind) error {
	return ctx.setMethodSet(typ, methods, false)
}
