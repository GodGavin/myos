// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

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
