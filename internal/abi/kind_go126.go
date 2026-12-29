//go:build go1.26 && !llgo_old
// +build go1.26,!llgo_old

package abi

// IsDirectIface reports whether t is stored directly in an interface value.
func (t *Type) IsDirectIface() bool {
	return t.TFlag&TFlagDirectIface != 0 || t.Kind_&KindDirectIface != 0
}

func (t *Type) Kind() Kind { return t.Kind_ }
