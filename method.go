package reflectx

import (
	"fmt"
	"go/token"
	"log"
	"reflect"
	"sort"
	"strings"
)

// parserMethodType result cache
var parserMethodTypeCache = make(map[reflect.Type]*parserMethodTypeResult)

type parserMethodTypeResult struct {
	in     []reflect.Type
	out    []reflect.Type
	ntyp   reflect.Type
	inTyp  reflect.Type
	outTyp reflect.Type
}

// MakeMethod make reflect.Method for MethodOf
// - name: method name
// - pointer: flag receiver struct or pointer
// - typ: method func type without receiver
// - fn: func with receiver as first argument
func MakeMethod(name string, pkgpath string, pointer bool, typ reflect.Type, fn func(args []reflect.Value) (result []reflect.Value)) Method {
	return Method{
		Name:    name,
		PkgPath: pkgpath,
		Pointer: pointer,
		Type:    typ,
		Func:    fn,
	}
}

func extraFieldMethod(ifield int, typ reflect.Type, skip map[string]bool) (methods []Method) {
	isPtr := typ.Kind() == reflect.Ptr
	for i := 0; i < typ.NumMethod(); i++ {
		m := MethodByIndex(typ, i)
		if skip[m.Name] {
			continue
		}
		in, out := parserFuncIO(m.Type)
		mtyp := reflect.FuncOf(in[1:], out, m.Type.IsVariadic())
		var fn func(args []reflect.Value) []reflect.Value
		if isPtr {
			fn = func(args []reflect.Value) []reflect.Value {
				args[0] = args[0].Elem().Field(ifield).Addr()
				return m.Func.Call(args)
			}
		} else {
			fn = func(args []reflect.Value) []reflect.Value {
				args[0] = args[0].Field(ifield)
				if mtyp.IsVariadic() {
					return m.Func.CallSlice(args)
				}
				return m.Func.Call(args)
			}
		}
		methods = append(methods, Method{
			Name:    m.Name,
			Pointer: in[0].Kind() == reflect.Ptr,
			Type:    mtyp,
			Func:    fn,
		})
	}
	return
}

func parserFuncIO(typ reflect.Type) (in, out []reflect.Type) {
	numIn := typ.NumIn()
	numOut := typ.NumOut()
	for i := 0; i < numIn; i++ {
		in = append(in, typ.In(i))
	}
	for i := 0; i < numOut; i++ {
		out = append(out, typ.Out(i))
	}
	return
}

func extraPtrFieldMethod(ifield int, typ reflect.Type) (methods []Method) {
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i)
		in, out := parserFuncIO(m.Type)
		mtyp := reflect.FuncOf(in[1:], out, m.Type.IsVariadic())
		imethod := i
		methods = append(methods, Method{
			Name: m.Name,
			Type: mtyp,
			Func: func(args []reflect.Value) []reflect.Value {
				var recv = args[0]
				if mtyp.IsVariadic() {
					return recv.Field(ifield).Method(imethod).CallSlice(args[1:])
				}
				return recv.Field(ifield).Method(imethod).Call(args[1:])
			},
		})
	}
	return
}

func extraInterfaceFieldMethod(ifield int, typ reflect.Type) (methods []Method) {
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i)
		in, out := parserFuncIO(m.Type)
		mtyp := reflect.FuncOf(in, out, m.Type.IsVariadic())
		imethod := i
		methods = append(methods, Method{
			Name: m.Name,
			Type: mtyp,
			Func: func(args []reflect.Value) []reflect.Value {
				var recv = args[0]
				return recv.Field(ifield).Method(imethod).Call(args[1:])
			},
		})
	}
	return
}

func extractEmbedMethod(styp reflect.Type) []Method {
	var methods []Method
	for i := 0; i < styp.NumField(); i++ {
		sf := styp.Field(i)
		if !sf.Anonymous {
			continue
		}
		switch sf.Type.Kind() {
		case reflect.Interface:
			ms := extraInterfaceFieldMethod(i, sf.Type)
			methods = append(methods, ms...)
		case reflect.Ptr:
			ms := extraPtrFieldMethod(i, sf.Type)
			methods = append(methods, ms...)
		default:
			skip := make(map[string]bool)
			ms := extraFieldMethod(i, sf.Type, skip)
			for _, m := range ms {
				skip[m.Name] = true
			}
			pms := extraFieldMethod(i, PtrTo(sf.Type), skip)
			methods = append(methods, ms...)
			methods = append(methods, pms...)
		}
	}
	// ambiguous selector check
	chk := make(map[string]int)
	for _, m := range methods {
		chk[m.Name]++
	}
	var ms []Method
	for _, m := range methods {
		if chk[m.Name] == 1 {
			ms = append(ms, m)
		}
	}
	return ms
}

func UpdateField(typ reflect.Type, rmap map[reflect.Type]reflect.Type) bool {
	if rmap == nil || typ.Kind() != reflect.Struct {
		return false
	}
	rt := totype(typ)
	st := toStructType(rt)
	for i := 0; i < len(st.Fields); i++ {
		t := replaceType(toType(st.Fields[i].Typ), rmap)
		st.Fields[i].Typ = totype(t)
	}
	return true
}

func Reset() {
	Default.Reset()
}

func ResetAll() {
	resetAll()
}

func StructToMethodSet(styp reflect.Type) reflect.Type {
	return Default.StructToMethodSet(styp)
}

// StructToMethodSet extract method form struct embed fields
func (ctx *Context) StructToMethodSet(styp reflect.Type) reflect.Type {
	if styp.Kind() != reflect.Struct {
		return styp
	}
	ms := extractEmbedMethod(styp)
	if len(ms) == 0 {
		return styp
	}
	ctx.syncIcallGeneration()
	if typ, ok := ctx.embedLookupCache[styp]; ok {
		return typ
	}
	var methods []Method
	var mcout, pcount int
	for _, m := range ms {
		if !m.Pointer {
			mcout++
		}
		pcount++
		methods = append(methods, m)
	}
	typ := newMethodSet(styp, mcout, pcount)
	err := ctx.setMethodSet(typ, methods, true, nil)
	if err != nil {
		log.Panicln("error loadMethods", err)
	}
	ctx.embedLookupCache[styp] = typ
	return typ
}

// NewMethodSet is pre define method set of styp
// maxmfunc - set methodset of T max member func
// maxpfunc - set methodset of *T + T max member func
func NewMethodSet(styp reflect.Type, maxmfunc, maxpfunc int) reflect.Type {
	return Default.NewMethodSet(styp, maxmfunc, maxpfunc)
}

func (ctx *Context) NewMethodSet(styp reflect.Type, maxmfunc, maxpfunc int) reflect.Type {
	if maxpfunc == 0 {
		return ctx.StructToMethodSet(styp)
	}
	chk := make(map[string]int)
	if styp.Kind() == reflect.Struct {
		ms := extractEmbedMethod(styp)
		for _, m := range ms {
			if chk[m.Name] == 1 {
				continue
			}
			maxpfunc++
			if !m.Pointer {
				maxmfunc++
			}
		}
	}
	typ := newMethodSet(styp, maxmfunc, maxpfunc)
	return typ
}

func SetMethodSet(styp reflect.Type, methods []Method, extractStructEmbed bool) error {
	return Default.SetMethodSet(styp, methods, extractStructEmbed)
}

// SetRawMethods sets the method list for the given type without any processing.
// Unlike SetMethodSet, this function:
//   - skips embedded struct method extraction
//   - skips sorted order verification
//
// The caller must ensure that methods are sorted by Name and contain the complete method set.
func (ctx *Context) SetRawMethods(styp reflect.Type, methods []Method) error {
	return ctx.setMethodSet(styp, methods, false, nil)
}

// SetRawMethodsWithIcallKeys is [Context.SetRawMethods] with optional sharing
// of interface-call slots within this context. Each entry in keys maps a method
// index to a comparable key. Methods with FuncId zero can share a slot when
// their non-nil keys, signatures, and receiver representations match.
//
// Interface calls through a shared slot run the first registered Method.Func
// with the receiver viewed as the first registration's receiver type. Equal
// keys assert that this implementation works for every such receiver. Every
// read, write, or copy through that type must be valid for all of them,
// including the offsets and pointer layout of the fields it accesses. Omit the
// key or use nil when behavior depends on the concrete outer type or on
// different captured state.
//
// [Context.Reset] releases this context's slots and [ResetAll] releases slots
// across contexts. Rebuild affected method sets before calling through them
// again. The llgo and goplus.ifacefuncval backends validate the keys and use
// their regular method entries without allocating slots.
func (ctx *Context) SetRawMethodsWithIcallKeys(styp reflect.Type, methods []Method, keys map[int]any) error {
	for i, key := range keys {
		if i < 0 || i >= len(methods) {
			return fmt.Errorf("icall key index %d out of range for %d methods", i, len(methods))
		}
		if key != nil && !reflect.ValueOf(key).Comparable() {
			return fmt.Errorf("icall key for method %s is not comparable", methods[i].Name)
		}
	}
	return ctx.setMethodSet(styp, methods, false, keys)
}

func (ctx *Context) SetMethodSet(styp reflect.Type, methods []Method, extractStructEmbed bool) error {
	chk := make(map[string]Method)
	for _, m := range methods {
		if v, ok := chk[m.Name]; ok && v.PkgPath == m.PkgPath {
			return fmt.Errorf("method redeclared: %v", m.Name)
		}
		chk[m.Name] = m
	}
	if extractStructEmbed && styp.Kind() == reflect.Struct {
		ms := extractEmbedMethod(styp)
		for _, m := range ms {
			if _, ok := chk[m.Name]; ok {
				continue
			}
			methods = append(methods, m)
		}
	}
	return ctx.setMethodSet(styp, methods, true, nil)
}

func MakeEmptyInterface(pkgpath string, name string) reflect.Type {
	return NamedTypeOf(pkgpath, name, tyEmptyInterface)
}

func NamedInterfaceOf(pkgpath string, name string, embedded []reflect.Type, methods []reflect.Method) reflect.Type {
	typ := NewInterfaceType(pkgpath, name)
	SetInterfaceType(typ, embedded, methods)
	return typ
}

func NewInterfaceType(pkgpath string, name string) reflect.Type {
	rt, _ := newType("", "", tyEmptyInterface, 0, 0)
	setTypeName(rt, pkgpath, name)
	if pkgpath != "" || name != "" {
		rt.Hash = dynamicNamedTypeHash(pkgpath, name)
	}
	return toType(rt)
}

func SetInterfaceType(typ reflect.Type, embedded []reflect.Type, methods []reflect.Method) error {
	for _, e := range embedded {
		if e.Kind() != reflect.Interface {
			return fmt.Errorf("interface contains embedded non-interface %v", e)
		}
		for i := 0; i < e.NumMethod(); i++ {
			m := e.Method(i)
			methods = append(methods, reflect.Method{
				Name: m.Name,
				Type: m.Type,
			})
		}
	}
	sort.Slice(methods, func(i, j int) bool {
		n := strings.Compare(methods[i].Name, methods[j].Name)
		if n == 0 && methods[i].Type != methods[j].Type {
			panic(fmt.Errorf("duplicate method %v", methods[j].Name))
		}
		return n < 0
	})
	rt := totype(typ)
	st := (*interfaceType)(toKindType(rt))
	setInterfaceMethods(st, typ.Name() == "", methods)
	return nil
}

func InterfaceOf(embedded []reflect.Type, methods []reflect.Method) reflect.Type {
	return Default.InterfaceOf(embedded, methods)
}

func (ctx *Context) InterfaceOf(embedded []reflect.Type, methods []reflect.Method) reflect.Type {
	for _, e := range embedded {
		if e.Kind() != reflect.Interface {
			panic(fmt.Errorf("interface contains embedded non-interface %v", e))
		}
		for i := 0; i < e.NumMethod(); i++ {
			m := e.Method(i)
			methods = append(methods, reflect.Method{
				Name: m.Name,
				Type: m.Type,
			})
		}
	}
	sort.Slice(methods, func(i, j int) bool {
		n := strings.Compare(methods[i].Name, methods[j].Name)
		if n == 0 && methods[i].Type != methods[j].Type {
			panic(fmt.Sprintf("duplicate method %v", methods[j].Name))
		}
		return n < 0
	})
	return ctx.newInterface(methods)
}

func methodIsExported(name string) bool {
	return token.IsExported(name)
}

func resizeMethod(typ reflect.Type, mcount int, xcount int) error {
	rt := totype(typ)
	ut := rt.Uncommon()
	if ut == nil {
		return fmt.Errorf("not found uncommonType of %v", typ)
	}
	if uint16(mcount) > ut.Mcount {
		return fmt.Errorf("too many methods of %v", typ)
	}
	ut.Xcount = uint16(xcount)
	ut.Mcount = uint16(mcount)
	return nil
}

func setupMethodTables(typ reflect.Type, methods []Method, sortMethods bool) (ptyp reflect.Type, ms, pms []method, onePtr bool, err error) {
	if sortMethods {
		sort.Slice(methods, func(i, j int) bool {
			n := strings.Compare(methods[i].Name, methods[j].Name)
			if n == 0 && methods[i].PkgPath == methods[j].PkgPath {
				panic(fmt.Sprintf("method redeclared: %v", methods[j].Name))
			}
			return n < 0
		})
	}
	pcount := len(methods)
	var mcount, xcount, pxcount int
	for _, m := range methods {
		isexport := methodIsExported(m.Name)
		if isexport {
			pxcount++
		}
		if !m.Pointer {
			if isexport {
				xcount++
			}
			mcount++
		}
	}
	ptyp = PtrTo(typ)
	if err = resizeMethod(typ, mcount, xcount); err != nil {
		return
	}
	if err = resizeMethod(ptyp, pcount, pxcount); err != nil {
		return
	}
	switch typ.Kind() {
	case reflect.Func, reflect.Chan, reflect.Map:
		onePtr = true
	case reflect.Struct:
		onePtr = typ.NumField() == 1 && typ.Field(0).Type.Kind() == reflect.Ptr
	}
	ms = rtypeMethods(totype(typ))
	pms = rtypeMethods(totype(ptyp))
	return
}

func methodStr(name string, typ reflect.Type) string {
	return strings.Replace(typ.String(), "func", name, 1)
}

func toElem(typ reflect.Type) reflect.Type {
	if typ.Kind() == reflect.Ptr {
		return typ.Elem()
	}
	return typ
}

func toElemValue(v reflect.Value) reflect.Value {
	if v.Kind() == reflect.Ptr {
		return v.Elem()
	}
	return v
}

func replaceType(typ reflect.Type, rmap map[reflect.Type]reflect.Type) reflect.Type {
	var fnx func(t reflect.Type) (reflect.Type, bool)
	fnx = func(t reflect.Type) (reflect.Type, bool) {
		for k, v := range rmap {
			if k.String() == t.String() {
				return v, true
			}
		}
		switch t.Kind() {
		case reflect.Ptr:
			if e, ok := fnx(t.Elem()); ok {
				return reflect.PtrTo(e), true
			}
		case reflect.Slice:
			if e, ok := fnx(t.Elem()); ok {
				return reflect.SliceOf(e), true
			}
		case reflect.Array:
			if e, ok := fnx(t.Elem()); ok {
				return reflect.ArrayOf(t.Len(), e), true
			}
		case reflect.Map:
			k, ok1 := fnx(t.Key())
			v, ok2 := fnx(t.Elem())
			if ok1 || ok2 {
				return reflect.MapOf(k, v), true
			}
		}
		return t, false
	}
	if r, ok := fnx(typ); ok {
		return r
	}
	return typ
}

func parserMethodType(mtyp reflect.Type) (in, out []reflect.Type, ntyp, inTyp, outTyp reflect.Type) {
	if cached, ok := parserMethodTypeCache[mtyp]; ok {
		return cached.in, cached.out, cached.ntyp, cached.inTyp, cached.outTyp
	}

	var inFields []reflect.StructField
	var outFields []reflect.StructField
	numIn := mtyp.NumIn()
	numOut := mtyp.NumOut()
	for i := 0; i < numIn; i++ {
		t := mtyp.In(i)
		in = append(in, t)
		inFields = append(inFields, reflect.StructField{
			Name: fmt.Sprintf("Arg%v", i),
			Type: t,
		})
	}
	for i := 0; i < numOut; i++ {
		t := mtyp.Out(i)
		out = append(out, t)
		outFields = append(outFields, reflect.StructField{
			Name: fmt.Sprintf("Out%v", i),
			Type: t,
		})
	}
	ntyp = mtyp
	inTyp = reflect.StructOf(inFields)
	outTyp = reflect.StructOf(outFields)

	parserMethodTypeCache[mtyp] = &parserMethodTypeResult{
		in:     in,
		out:    out,
		ntyp:   ntyp,
		inTyp:  inTyp,
		outTyp: outTyp,
	}

	return
}
