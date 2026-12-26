//go:build goexperiment.jsonv2

package json

// MyOSPurgeModuleCaches is a no-op for the JSON v2 implementation, which has
// no package-level reflection caches that retain module types.
func MyOSPurgeModuleCaches(lo, hi uintptr) {}
