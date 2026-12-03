//go:build llgo || goplus.ifacefuncval

package reflectx

// These backends store method entries without allocating icall slots.
type icallState struct{}

func (*Context) syncIcallGeneration() {}
