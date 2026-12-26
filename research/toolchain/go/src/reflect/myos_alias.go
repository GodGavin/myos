// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package reflect

import "internal/abi"

// MyOSFlag aliases the internal flag type so the MyOS host loader can obtain
// the canonical host reflect.flag type descriptor via reflect.TypeOf and can
// provide ABI-compatible entries for the unexported flag methods that a
// dynamically loaded pure-Go module may call after inlining reflect code.
type MyOSFlag = flag

// MyOSTypeFromABI converts a runtime type descriptor pointer into a
// reflect.Type so the MyOS host loader can build canonical type exports from
// the runtime typelinks table.
func MyOSTypeFromABI(t *abi.Type) Type { return toType(t) }

//go:noinline
func MyOSFlagKind(f MyOSFlag) Kind { return flag(f).kind() }

//go:noinline
func MyOSFlagMustBe(f MyOSFlag, expected Kind) { flag(f).mustBe(expected) }

//go:noinline
func MyOSFlagMustBeExported(f MyOSFlag) { flag(f).mustBeExported() }

//go:noinline
func MyOSFlagMustBeExportedSlow(f MyOSFlag) { flag(f).mustBeExportedSlow() }

//go:noinline
func MyOSFlagMustBeAssignable(f MyOSFlag) { flag(f).mustBeAssignable() }

//go:noinline
func MyOSFlagMustBeAssignableSlow(f MyOSFlag) { flag(f).mustBeAssignableSlow() }

//go:noinline
func MyOSFlagPanicNotMap(f MyOSFlag) { flag(f).panicNotMap() }

//go:noinline
func MyOSFlagRo(f MyOSFlag) MyOSFlag { return flag(f).ro() }
