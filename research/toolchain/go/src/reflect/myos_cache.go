package reflect

// MyOSPurgeModuleCaches clears reflection caches that can retain type
// descriptors or heap values derived from a module. The caches are
// regenerable; clearing them before a restricted module unload removes stale
// host roots without changing reflect semantics.
func MyOSPurgeModuleCaches(lo, hi uintptr) {
	ptrMap.Clear()
	lookupCache.Clear()
	funcLookupCache.m.Clear()
	structLookupCache.m.Clear()
	layoutCache.Clear()
}
