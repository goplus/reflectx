//go:build ignore

package p

func _() {
	if buildcfg.Experiment.SIMDStable {
		vzeroupperBeforeCall(s, v)
	}
	ssaGenIfaceFuncvalCall(s, v)
}
