//go:build ignore

package work

// ifaceFuncvalEnabled reports whether this build requested the
// goplus.ifacefuncval extension (tagged MakeFunc funcval ifn)
// on wasm, wasm32, arm64, amd64, or 386.
func ifaceFuncvalEnabled() bool {
	switch cfg.Goarch {
	case "wasm", "wasm32", "arm64", "amd64", "386":
	default:
		return false
	}
	for _, tag := range cfg.BuildContext.BuildTags {
		if tag == "goplus.ifacefuncval" {
			return true
		}
	}
	return false
}
