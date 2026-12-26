// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !goexperiment.jsonv2

package json

// MyOSPurgeModuleCaches invalidates the package-level reflection caches. Their
// entries can contain module type descriptors and module string literals; all
// values are regenerable, so clearing them before a restricted module unload is
// safe and prevents stale host roots from pinning module memory.
func MyOSPurgeModuleCaches(lo, hi uintptr) {
	encoderCache.Clear()
	fieldCache.Clear()
}
