// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.jsonv2

package json

// MyOSPurgeModuleCaches clears the package-level arshaler cache. Its
// reflect.Type keys and generated arshaler closures can retain type
// descriptors and strings from an unloaded module; entries are regenerable on
// demand, so clearing them before a restricted module unload is safe.
func MyOSPurgeModuleCaches(lo, hi uintptr) {
	lookupArshalerCache.Clear()
}
