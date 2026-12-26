package json

// MyOSPurgeModuleCaches clears the package-level arshaler cache. Its
// reflect.Type keys and generated arshaler closures can retain type
// descriptors and strings from an unloaded module; entries are regenerable on
// demand, so clearing them before a restricted module unload is safe.
func MyOSPurgeModuleCaches(lo, hi uintptr) {
	lookupArshalerCache.Clear()
}
