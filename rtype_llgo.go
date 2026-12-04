//go:build llgo

package reflectx

import (
	"fmt"
	"path"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/goplus/reflectx/internal/abi"
)

func NamedTypeOf(pkgpath string, name string, from reflect.Type) reflect.Type {
	rt, _ := newType(pkgpath, name, from, 0, 0)
	setTypeName(rt, pkgpath, name)
	if pkgpath != "" || name != "" {
		rt.Hash = dynamicNamedTypeHash(pkgpath, name)
	}
	if ft := rt.FuncType(); ft != nil {
		if c := ft.PhysicalClosure(); c != nil {
			c.Hash = rt.Hash
		}
	}
	return toType(rt)
}

func setTypeName(t *rtype, pkgpath string, name string) {
	if pkgpath == "" && name == "" {
		return
	}

	if pkgpath != "" {
		_, f := path.Split(pkgpath)
		name = f + "." + name
	}
	t.TFlag = (t.TFlag & ^tflagExtraStar) | tflagNamed
	t.Str_ = name
	if ft := t.FuncType(); ft != nil {
		if c := ft.PhysicalClosure(); c != nil {
			c.Str_ = name
			c.TFlag &^= tflagExtraStar
		}
	}
	if t.TFlag&tflagUncommon == tflagUncommon {
		t.Uncommon().PkgPath_ = pkgpath
	}
	switch reflect.Kind(t.Kind()) {
	case reflect.Struct:
		st := (*structType)(toKindType(t))
		if !st.IsClosure() {
			st.PkgPath_ = pkgpath
		}
	case reflect.Interface:
		st := (*interfaceType)(toKindType(t))
		st.PkgPath_ = pkgpath
	}
}

func (ctx *Context) StructOf(fields []reflect.StructField) reflect.Type {
	fs := append([]reflect.StructField(nil), fields...)
	var embedded, blank bool
	for i := range fs {
		f := &fs[i]
		if f.Anonymous {
			embedded = true
			f.Anonymous = false // reflectx handles method promotion separately.
			if f.Name == "" {
				f.Name = typeName(f.Type)
			}
		} else if f.Name == "_" {
			blank = true
		}
	}
	typ := reflect.StructOf(fs) // llgo accepts repeated blank names.
	if !embedded && !blank {
		return typ
	}

	base := toStructType(totype(typ))
	key := typ.String()
	for _, cached := range ctx.structLookupCache[key] {
		if matchesStructOf(cached, base, fs, fields) {
			return cached
		}
	}

	// reflect.StructOf may return a cached or compiler-emitted descriptor.
	// Keep changes to the field table and equality function private.
	st := *base
	st.PtrToThis_ = nil
	st.TFlag &^= tflagExtraStar | tflagUncommon
	st.Str_ = key
	st.Fields = append([]structField(nil), st.Fields...)
	if embedded {
		var repr strings.Builder
		repr.WriteString("struct {")
		for i, f := range fs {
			if i > 0 {
				repr.WriteByte(';')
			}
			repr.WriteByte(' ')
			if fields[i].Anonymous {
				st.Fields[i].Name_ = unsafe.StringData(abi.EncodeStructFieldName(f.Name, string(f.Tag), f.IsExported(), true))
			} else {
				repr.WriteString(f.Name)
				repr.WriteByte(' ')
			}
			repr.WriteString(f.Type.String())
			if f.Tag != "" {
				repr.WriteByte(' ')
				repr.WriteString(strconv.Quote(string(f.Tag)))
			}
		}
		repr.WriteString(" }")
		st.Str_ = repr.String()
	}
	if blank {
		// Raw-memory hashing and direct interface equality include blank fields.
		st.TFlag &^= tflagRegularMemory
		st.Kind_ &^= abi.KindDirectIface
	}
	if blank && st.Equal != nil {
		st.Equal = func(p, q unsafe.Pointer) bool {
			for _, ft := range st.Fields {
				if ft.Blank() {
					continue
				}
				pi := add(p, ft.Offset, "&x.field safe")
				qi := add(q, ft.Offset, "&x.field safe")
				if !ft.Typ.Equal(pi, qi) {
					return false
				}
			}
			return true
		}
	}
	typ = toType(&st.Type)
	ctx.structLookupCache[key] = append(ctx.structLookupCache[key], typ)
	return typ
}

// Compare the normalized layout with the requested embedding, without cloning it.
func matchesStructOf(cached reflect.Type, base *structType, normalized, requested []reflect.StructField) bool {
	st := toStructType(totype(cached))
	if st.PkgPath_ != base.PkgPath_ || len(st.Fields) != len(base.Fields) {
		return false
	}
	for i, f := range st.Fields {
		want := base.Fields[i]
		if f.Typ != want.Typ || f.Offset != want.Offset || f.Embedded() != requested[i].Anonymous {
			return false
		}
		if f.Name_ != want.Name_ {
			field := cached.Field(i)
			if field.Name != normalized[i].Name || field.Tag != normalized[i].Tag {
				return false
			}
		}
	}
	return true
}

func setFuncSignature(dst, src *funcType) {
	header := dst.Type
	*dst = *src
	dst.Type = header
	dst.TFlag = dst.TFlag&^abi.TFlagVariadic | src.TFlag&abi.TFlagVariadic
}

func rtypeMethodByNameX(t *rtype, name string) (m reflect.Method, ok bool) {
	if reflect.Kind(t.Kind()) == reflect.Interface {
		return toType(t).MethodByName(name)
	}
	if ut := t.Uncommon(); ut != nil {
		for i, p := range ut.Methods() {
			if p.Name() == name {
				return rtypeMethodX(t, i), true
			}
		}
	}
	return reflect.Method{}, false
}

//go:linkname interequal github.com/xgo-dev/llgo/runtime/internal/runtime.interequal
func interequal(p, q unsafe.Pointer) bool

//go:linkname closureOf reflect.closureOf
func closureOf(ftyp *funcType) *rtype

func rtypeMethodX(t *rtype, index int) (m reflect.Method) {
	if reflect.Kind(t.Kind()) == reflect.Interface {
		return toType(t).Method(index)
	}
	methods := rtypeMethods(t)
	if index < 0 || index >= len(methods) {
		panic("reflect: Method index out of range")
	}
	p := methods[index]
	m.Name = p.Name()
	fl := flag(reflect.Func)
	ft := p.Mtyp_
	fin := ft.In()
	in := make([]reflect.Type, 1+len(fin))
	in[0] = toType(t)
	for i, arg := range fin {
		in[i+1] = toType(arg)
	}
	fout := ft.Out()
	out := make([]reflect.Type, len(fout))
	for i, ret := range fout {
		out[i] = toType(ret)
	}
	mt := reflect.FuncOf(in, out, ft.Variadic())
	m.Type = mt
	mtfn := (*funcType)(unsafe.Pointer(totype(mt)))
	fv := &struct {
		fn  unsafe.Pointer
		env unsafe.Pointer
	}{p.Tfn_, nil}
	m.Func = toValue(Value{closureOf(mtfn), unsafe.Pointer(fv), fl | flagIndir})
	m.Index = index
	return m
}

func newNamedFuncType(src *funcType, mcount, xcount int) (*rtype, []method) {
	storage := reflect.New(reflect.StructOf([]reflect.StructField{
		{Name: "S", Type: reflect.TypeOf(abi.NamedClosureType{})},
		{Name: "U", Type: reflect.TypeOf(uncommonType{})},
		{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
	})).Elem()
	c := (*abi.NamedClosureType)(unsafe.Pointer(storage.Field(0).UnsafeAddr()))
	c.StructType = *closureOf(src).StructType()
	c.Fields = append([]structField(nil), c.Fields...)
	c.TFlag |= tflagNamed | tflagUncommon
	c.PtrToThis_ = nil
	f := &abi.ClosureFuncType{FuncType: *src, Closure: &c.StructType}
	f.TFlag |= abi.TFlagClosure | tflagNamed | tflagUncommon
	f.PtrToThis_ = nil
	c.PublicFunc = &f.FuncType
	u := c.Uncommon()
	u.Mcount, u.Xcount, u.Moff = uint16(mcount), uint16(xcount), uint32(unsafe.Sizeof(*u))
	return &f.Type, storage.Field(2).Slice(0, mcount).Interface().([]method)
}

func newType(pkg string, name string, styp reflect.Type, mcount int, xcount int) (*rtype, []method) {
	var rt *rtype
	var tt reflect.Value
	ort := totype(styp)
	skind := styp.Kind()
	switch skind {
	case reflect.Struct:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(structType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*structType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*structType)(unsafe.Pointer(ort))
		// Unnamed structs still need the package path of their unexported fields.
		st.PkgPath_ = ost.PkgPath_
		st.Fields = ost.Fields
	case reflect.Ptr:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(ptrType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*ptrType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		st.Elem = totype(styp.Elem())
	case reflect.Interface:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(interfaceType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
		}))
		st := (*interfaceType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*interfaceType)(unsafe.Pointer(ort))
		// Unexported methods may use the interface's package path as a fallback.
		st.PkgPath_ = ost.PkgPath_
		for _, m := range ost.Methods {
			st.Methods = append(st.Methods, imethod{
				Name_: m.Name_,
				Typ_:  m.Typ_,
			})
		}
	case reflect.Slice:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(sliceType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*sliceType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		st.Elem = totype(styp.Elem())
	case reflect.Array:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(arrayType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*arrayType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*arrayType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
		st.Slice = ost.Slice
		st.Len = ost.Len
	case reflect.Chan:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(chanType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*chanType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*chanType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
		st.Dir = ost.Dir
	case reflect.Func:
		// Named native functions have inline uncommon data, not a closure pair.
		if ort.TFlag&abi.TFlagNative == 0 && (pkg != "" || name != "" || ort.HasName()) {
			return newNamedFuncType(ort.FuncType(), mcount, xcount)
		}
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(funcType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*funcType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*funcType)(unsafe.Pointer(ort))
		setFuncSignature(st, ost)
	case reflect.Map:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(mapType{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
		st := (*mapType)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
		ost := (*mapType)(unsafe.Pointer(ort))
		cloneMap(st, ost)
	default:
		tt = reflect.New(reflect.StructOf([]reflect.StructField{
			{Name: "S", Type: reflect.TypeOf(rtype{})},
			{Name: "U", Type: reflect.TypeOf(uncommonType{})},
			{Name: "M", Type: reflect.ArrayOf(mcount, reflect.TypeOf(method{}))},
		}))
	}

	rt = (*rtype)(unsafe.Pointer(tt.Elem().Field(0).UnsafeAddr()))
	rt.Hash = ort.Hash
	rt.Size_ = ort.Size_
	rt.TFlag = ort.TFlag | tflagUncommon
	rt.Kind_ = ort.Kind_
	rt.Align_ = ort.Align_
	rt.FieldAlign_ = ort.FieldAlign_
	rt.GCData = ort.GCData
	rt.PtrBytes = ort.PtrBytes
	rt.Equal = ort.Equal
	rt.Str_ = ort.Str_
	ut := (*uncommonType)(unsafe.Pointer(tt.Elem().Field(1).UnsafeAddr()))
	ut.Mcount = uint16(mcount)
	ut.Xcount = uint16(xcount)
	ut.Moff = uint32(unsafe.Sizeof(uncommonType{}))
	if skind == reflect.Interface {
		return rt, nil
	}
	return rt, tt.Elem().Field(2).Slice(0, mcount).Interface().([]method)
}

func (ctx *Context) syncIcallEpoch() {}

func (ctx *Context) Reset() {
	ctx.reset()
}

func resetAll() {
	globalMethodCache = make(map[int]*ifnValue)
	methodSignatures.Lock()
	methodSignatures.entries = make(map[reflect.Type]*methodSignature)
	methodSignatures.Unlock()
}

func PtrTo(t reflect.Type) reflect.Type {
	if p := totype(t).PtrToThis_; p != nil {
		return toType(p)
	}
	return reflect.PtrTo(t)
}

func newMethodSet(styp reflect.Type, maxmfunc, maxpfunc int) reflect.Type {
	rt, _ := newType("", "", styp, maxmfunc, 0)
	prt, _ := newType("", "", reflect.PtrTo(styp), maxpfunc, 0)
	rt.PtrToThis_ = prt
	elem := rt
	if ft := rt.FuncType(); ft != nil {
		if c := ft.PhysicalClosure(); c != nil {
			// Pointer descriptors store the physical closure; reflect.Type.Elem
			// unwraps it to the public function descriptor.
			elem = &c.Type
			elem.PtrToThis_ = prt
		}
	}
	(*ptrType)(unsafe.Pointer(prt)).Elem = elem
	setTypeName(rt, styp.PkgPath(), styp.Name())
	// Adding method storage preserves type identity, including hashes already
	// derived for named functions and their pointer descriptors.
	rt.Hash = totype(styp).Hash
	prt.Uncommon().PkgPath_ = styp.PkgPath()
	return toType(rt)
}

type textOff = abi.Text

var globalMethodCache = make(map[int]*ifnValue)

type ifnValue struct {
	method  method
	pmethod method
}

type methodSignature struct {
	in  []reflect.Type
	out []reflect.Type
}

var methodSignatures = struct {
	sync.Mutex
	entries map[reflect.Type]*methodSignature
}{entries: make(map[reflect.Type]*methodSignature)}

// llgo wrappers need the signature slices but not ABI argument structs.
func parseMethodSignature(typ reflect.Type) *methodSignature {
	methodSignatures.Lock()
	defer methodSignatures.Unlock()
	if sig := methodSignatures.entries[typ]; sig != nil {
		return sig
	}
	sig := &methodSignature{
		in:  make([]reflect.Type, typ.NumIn()),
		out: make([]reflect.Type, typ.NumOut()),
	}
	for i := range sig.in {
		sig.in[i] = typ.In(i)
	}
	for i := range sig.out {
		sig.out[i] = typ.Out(i)
	}
	methodSignatures.entries[typ] = sig
	return sig
}

func createMethod(typ reflect.Type, ptyp reflect.Type, m Method, hasIfn bool) (mtyp *abi.Type, tfn, ptfn, ifn, pifn unsafe.Pointer) {
	sig := parseMethodSignature(m.Type)
	in, out := sig.in, sig.out
	mtyp = totype(m.Type)
	var ftyp reflect.Type
	if m.Pointer {
		ftyp = reflect.FuncOf(append([]reflect.Type{ptyp}, in...), out, m.Type.IsVariadic())
	} else {
		ftyp = reflect.FuncOf(append([]reflect.Type{typ}, in...), out, m.Type.IsVariadic())
	}

	if m.Pointer {
		ptfn = reflect.MakeFunc(ftyp, m.Func).UnsafePointer()
		if hasIfn {
			pifn = ptfn
		} else {
			pifn = zeroIfn
		}
	} else {
		tfn = reflect.MakeFunc(ftyp, m.Func).UnsafePointer()
		ftyp = reflect.FuncOf(append([]reflect.Type{ptyp}, in...), out, m.Type.IsVariadic())
		ptfn = reflect.MakeFunc(ftyp, func(args []reflect.Value) []reflect.Value {
			args[0] = args[0].Elem()
			return m.Func(args)
		}).UnsafePointer()
		if hasIfn {
			ifn = ptfn
		} else {
			ifn = zeroIfn
		}
		pifn = ifn
	}
	return
}

//go:linkname DirectIfaceData github.com/xgo-dev/llgo/runtime/internal/runtime.DirectIfaceData
func DirectIfaceData(typ *abi.Type) bool

func (ctx *Context) hasImethod(typ reflect.Type, method Method) bool {
	if ctx.fnHasImethod != nil {
		return ctx.fnHasImethod(typ, method)
	}
	return true
}

var (
	zeroIfn = reflect.ValueOf(func() {}).UnsafePointer()
)

func (ctx *Context) setMethodSet(typ reflect.Type, methods []Method, sortMethods bool) error {
	ptyp, ms, pms, _, err := setupMethodTables(typ, methods, sortMethods)
	if err != nil {
		return err
	}

	var index int
	for i, m := range methods {
		if m.FuncId > 0 {
			cache := globalMethodCache
			if m.Local {
				cache = ctx.methodCache
			}
			if pv, ok := cache[m.FuncId]; ok {
				pms[i] = pv.pmethod
				if !m.Pointer {
					ms[index] = pv.method
					index++
				}
				continue
			}
		}
		var mname string
		if !methodIsExported(m.Name) {
			mname = m.PkgPath + "." + m.Name
		} else {
			mname = m.Name
		}
		hasIfn := ctx.hasImethod(typ, m)
		mtyp, tfn, ptfn, ifn, pifn := createMethod(typ, ptyp, m, hasIfn)
		pms[i].Name_ = mname
		pms[i].Mtyp_ = mtyp.FuncType()
		pms[i].Tfn_ = textOff(ptfn)
		pms[i].Ifn_ = textOff(pifn)
		if m.FuncId > 0 {
			if m.Local {
				ctx.methodCache[m.FuncId] = &ifnValue{pmethod: pms[i]}
			} else {
				globalMethodCache[m.FuncId] = &ifnValue{pmethod: pms[i]}
			}
		}
		if !m.Pointer {
			ms[index].Name_ = mname
			ms[index].Mtyp_ = mtyp.FuncType()
			ms[index].Tfn_ = textOff(tfn)
			ms[index].Ifn_ = textOff(ifn)
			if m.FuncId > 0 {
				if m.Local {
					ctx.methodCache[m.FuncId].method = ms[index]
				} else {
					globalMethodCache[m.FuncId].method = ms[index]
				}
			}
			index++
		}
	}
	return nil
}

func setInterfaceMethods(st *interfaceType, unnamed bool, methods []reflect.Method) {
	st.Methods = nil
	var lastname string
	var mname string
	for _, m := range methods {
		if m.Name == lastname {
			continue
		}
		lastname = m.Name
		if !methodIsExported(m.Name) {
			mname = m.PkgPath + "." + m.Name
		} else {
			mname = m.Name
		}
		st.Methods = append(st.Methods, imethod{
			Name_: mname,
			Typ_:  totype(m.Type).FuncType(),
		})
	}
}

func (ctx *Context) newInterface(methods []reflect.Method) reflect.Type {
	rt, _ := newType("", "", tyEmptyInterface, 0, 0)
	st := (*interfaceType)(toKindType(rt))
	st.Methods = nil
	var info []string
	var lastname string
	var mname string
	for _, m := range methods {
		if m.Name == lastname {
			continue
		}
		lastname = m.Name
		if !methodIsExported(m.Name) {
			mname = m.PkgPath + "." + m.Name
		} else {
			mname = m.Name
		}
		st.Methods = append(st.Methods, imethod{
			Name_: mname,
			Typ_:  totype(m.Type).FuncType(),
		})
		info = append(info, methodStr(m.Name, m.Type))
	}
	if len(st.Methods) > 0 {
		rt.Equal = interequal
	}
	var str string
	if len(info) > 0 {
		str = fmt.Sprintf("*interface { %v }", strings.Join(info, "; "))
	} else {
		str = "*interface {}"
	}
	if t, ok := ctx.interfceLookupCache[str]; ok {
		return t
	}
	rt.Str_ = str
	typ := toType(rt)
	ctx.interfceLookupCache[str] = typ
	return typ
}

// SetUnderlying updates typ in place to use the underlying type of styp.
// Function types must both be native functions or both be Go closures.
// A mismatch panics before typ is modified.
func SetUnderlying(typ reflect.Type, styp reflect.Type) {
	rt := totype(typ)
	ort := totype(styp)
	switch styp.Kind() {
	case reflect.Struct:
		st := (*structType)(unsafe.Pointer(rt))
		ost := (*structType)(unsafe.Pointer(ort))
		// Unnamed structs still need the package path of their unexported fields.
		st.PkgPath_ = ost.PkgPath_
		st.Fields = ost.Fields
	case reflect.Ptr:
		st := (*ptrType)(unsafe.Pointer(rt))
		ost := (*ptrType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
	case reflect.Slice:
		st := (*sliceType)(unsafe.Pointer(rt))
		ost := (*sliceType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
	case reflect.Array:
		st := (*arrayType)(unsafe.Pointer(rt))
		ost := (*arrayType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
		st.Slice = ost.Slice
		st.Len = ost.Len
	case reflect.Chan:
		st := (*chanType)(unsafe.Pointer(rt))
		ost := (*chanType)(unsafe.Pointer(ort))
		st.Elem = ost.Elem
		st.Dir = ost.Dir
	case reflect.Interface:
		st := (*interfaceType)(unsafe.Pointer(rt))
		ost := (*interfaceType)(unsafe.Pointer(ort))
		// Unexported methods may use the interface's package path as a fallback.
		st.PkgPath_ = ost.PkgPath_
		st.Methods = ost.Methods
	case reflect.Map:
		st := (*mapType)(unsafe.Pointer(rt))
		ost := (*mapType)(unsafe.Pointer(ort))
		cloneMap(st, ost)
	case reflect.Func:
		st := (*funcType)(unsafe.Pointer(rt))
		ost := (*funcType)(unsafe.Pointer(ort))
		if (st.TFlag^ost.TFlag)&abi.TFlagNative != 0 {
			panic("reflectx: SetUnderlying cannot change between native and Go function layouts")
		}
		setFuncSignature(st, ost)
		if st.TFlag&abi.TFlagNative != 0 {
			st.TFlag = st.TFlag&^abi.TFlagDirectGoCallback | ost.TFlag&abi.TFlagDirectGoCallback
		}
		if c := st.PhysicalClosure(); c != nil {
			source := closureOf(ost).StructType()
			c.Fields = append([]structField(nil), source.Fields...)
			c.TFlag = c.TFlag&^abi.TFlagVariadic | source.TFlag&abi.TFlagVariadic
		}
	}
	rt.Size_ = ort.Size_
	rt.TFlag |= tflagUncommon | tflagNamed
	rt.Kind_ = ort.Kind_
	rt.Align_ = ort.Align_
	rt.FieldAlign_ = ort.FieldAlign_
	rt.GCData = ort.GCData
	rt.PtrBytes = ort.PtrBytes
	rt.Equal = ort.Equal
	//rt.Str = resolveReflectName(rtype_nameOff(ort, ort.Str))
	if isRegularMemory(typ) {
		rt.TFlag |= tflagRegularMemory
	}
}

// icall stat
func IcallStat() (capacity int, allocate int, available int) {
	return
}

// icall global cached
func IcallCached() int {
	return 0
}

func (ctx *Context) IcallAlloc() int {
	return 0
}
