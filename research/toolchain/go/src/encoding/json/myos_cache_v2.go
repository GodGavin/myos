// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.jsonv2

package json

// MyOSPurgeModuleCaches is a no-op for the JSON v2 implementation under the
// jsonv2 experiment (the default Go 1.26 build uses the v1 implementation and
// the real purge hook in myos_cache.go).
func MyOSPurgeModuleCaches(lo, hi uintptr) {}
