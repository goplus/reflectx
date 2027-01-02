//go:build llgo

package reflectx

import (
	"reflect"
)

// LLGo reserves TFlag bit 7 for NotInHeap. Use bit 6 for installed method sets.
const tflagUserMethod tflag = 1 << 6

var globalMethodCache = make(map[int]*ifnValue)

type ifnValue struct{ method, pmethod method }

func (ctx *Context) setMethodSet(typ reflect.Type, methods []Method, sortMethods bool) error {
	return ctx.installMethods(typ, methods, sortMethods, nil)
}

func (ctx *Context) installMethods(typ reflect.Type, methods []Method, sortMethods bool, binds []MethodBind) error {
	ptyp, ms, pms, _, err := setupMethodTables(typ, methods, sortMethods)
	if err != nil {
		return err
	}
	direct := totype(typ).IsDirectIface()
	index := 0
	for i, m := range methods {
		cache := globalMethodCache
		if m.Local {
			cache = ctx.methodCache
		}
		var entry *ifnValue
		if m.FuncId > 0 {
			entry = cache[m.FuncId]
		}
		if entry == nil {
			v := llgoMethodEntries(typ, ptyp, direct, m)
			entry = &v
			if m.FuncId > 0 {
				cache[m.FuncId] = entry
			}
		}
		// FuncId shares the fallback, never a binding for another owner.
		installed := *entry
		if binds != nil {
			bindMethodEntries(typ, direct, m, binds[i], &installed)
		}
		pms[i] = installed.pmethod
		if !m.Pointer {
			ms[index] = installed.method
			index++
		}
	}
	totype(typ).TFlag |= tflagUserMethod
	totype(ptyp).TFlag |= tflagUserMethod
	return nil
}

func methodIn(t reflect.Type) []reflect.Type {
	a := make([]reflect.Type, t.NumIn())
	for i := range a {
		a[i] = t.In(i)
	}
	return a
}

func methodOut(t reflect.Type) []reflect.Type {
	a := make([]reflect.Type, t.NumOut())
	for i := range a {
		a[i] = t.Out(i)
	}
	return a
}

func llgoMethodEntry(recv reflect.Type, m Method, deref bool) textOff {
	in := append([]reflect.Type{recv}, methodIn(m.Type)...)
	ft := reflect.FuncOf(in, methodOut(m.Type), m.Type.IsVariadic())
	call := m.Func
	if deref {
		call = func(args []reflect.Value) []reflect.Value {
			args[0] = args[0].Elem()
			return m.Func(args)
		}
	}
	return textOff(addDynamicMethodOff(reflect.MakeFunc(ft, call).Interface()))
}

func llgoMethodEntries(typ, ptyp reflect.Type, direct bool, m Method) ifnValue {
	exported := methodIsExported(m.Name)
	n := newNameEx(m.Name, "", exported, !exported)
	if !exported {
		setPkgPath(n, m.PkgPath)
	}
	pm := method{Name: resolveReflectName(n), Mtyp: resolveReflectType(totype(m.Type))}
	ptrOff := llgoMethodEntry(ptyp, m, !m.Pointer)
	pm.Tfn, pm.Ifn = ptrOff, ptrOff
	entry := ifnValue{pmethod: pm}
	if !m.Pointer {
		vm := pm
		// Method expressions take T explicitly. Interface calls on indirect T pass *T.
		vm.Tfn = llgoMethodEntry(typ, m, false)
		if direct {
			vm.Ifn = vm.Tfn
		}
		entry.method = vm
	}
	return entry
}

func (ctx *Context) Reset()          { ctx.reset() }
func (ctx *Context) syncIcallEpoch() {}
func (ctx *Context) IcallAlloc() int { return 0 }

func resetAll()                  { clear(globalMethodCache) }
func IcallStat() (int, int, int) { return 0, 0, 0 }
func IcallCached() int           { return 0 }
