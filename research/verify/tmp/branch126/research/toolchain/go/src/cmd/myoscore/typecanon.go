// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"runtime"
	"strings"
	"unsafe"
)

// patchCanonicalRef points one static reference at a canonical address. R_ADDR
// sites hold an absolute pointer; PC-relative sites hold a 32-bit displacement.
// When the canonical target is more than 2GB away (another module's mapping),
// a type-14 LEA is rewritten into a MOV from a nearby type slot, mirroring the
// host-type path in Relocate.
func patchCanonicalRef(state *RelocState, r Reloc, site, target uintptr) {
	switch r.Typ & 0x7fff {
	case 1:
		*(*uint64)(unsafe.Pointer(site)) = uint64(target) + uint64(r.Addend)
	case 7, 14:
		disp := int64(target) + r.Addend - int64(site+4)
		if disp >= -1<<31 && disp <= 1<<31-1 {
			*(*int32)(unsafe.Pointer(site)) = int32(disp)
			return
		}
		if r.Typ&0x7fff != 14 {
			panic("typecanon: out-of-range non-type-14 reference")
		}
		start := site - 3
		b0 := *(*byte)(unsafe.Pointer(start))
		b1 := *(*byte)(unsafe.Pointer(start + 1))
		b2 := *(*byte)(unsafe.Pointer(start + 2))
		if b0 < 0x48 || b0 > 0x4f || b1 != 0x8d || (b2&0xc7) != 0x05 {
			panic("typecanon: unexpected type load instruction")
		}
		slot := state.NextTypeSlot
		state.NextTypeSlot += 8
		*(*uint64)(unsafe.Pointer(slot)) = uint64(target) + uint64(r.Addend)
		*(*byte)(unsafe.Pointer(start + 1)) = 0x8b
		*(*int32)(unsafe.Pointer(start + 3)) = int32(int64(slot) - int64(start+7))
	}
}

// PatchCanonicalTypeRefs rewrites static references to module types that the
// runtime canonicalized to a prior module's descriptor (via md.typemap).
// Static type references bypass typeOff/typemap, so without this pass a
// module's reflect.TypeOf(T{}) and static interface itabs would keep pointing
// at its local descriptor even when typesEqual found an identical prior type.
//
// It runs after BuildModuleData (which registers the module and builds the
// typemap) and patches R_ADDR / PC-relative sites targeting type:<name>
// symbols. R_ADDROFF fields inside descriptors are left alone: typeOff
// resolves them through the module typemap.
func PatchCanonicalTypeRefs(state *RelocState, md unsafe.Pointer, typeMin uint64) {
	if state == nil || md == nil || len(state.Syms) == 0 || typeMin == ^uint64(0) {
		return
	}
	canon := make([]uintptr, len(state.Syms))
	for i, s := range state.Syms {
		if s.Section != 1 || s.Kind != 3 || s.Size == 0 || !strings.HasPrefix(s.Name, "type:") || strings.HasPrefix(s.Name, "type:.") {
			continue
		}
		// Host types are already rewritten by Relocate (Exports/rewriteType);
		// touching them again would corrupt a rewritten LEA->MOV type-slot
		// reference. Only module-local types (not in Exports) are patched here.
		if _, isHost := state.Exports[s.Name]; isHost {
			continue
		}
		off := int32(s.Offset - typeMin)
		if p := runtime.MyOSLookupTypeMap(md, off); p != nil {
			canon[i] = uintptr(p)
		}
	}
	for _, r := range state.Relocs {
		if r.SymIndex == 0xffffffff || int(r.SymIndex) >= len(canon) {
			continue
		}
		c := canon[r.SymIndex]
		if c == 0 || c == state.SymAddr[r.SymIndex] {
			continue
		}
		site := state.Base + uintptr(r.Offset)
		if r.Section == 1 {
			site = state.DataBase + uintptr(r.Offset)
		}
		patchCanonicalRef(state, r, site, c)
	}
}

// PatchCanonicalItabRefs points static interface-conversion references at the
// runtime's canonical itab for the canonical (interface, concrete type) pair.
// The module's local itab descriptor is left in place, but static code/data
// references are rewritten so interface values created in a later generation
// use the same itab pointer as the first generation.
func PatchCanonicalItabRefs(state *RelocState, md unsafe.Pointer) {
	if state == nil || len(state.Syms) == 0 {
		return
	}
	canonItab := make([]uintptr, len(state.Syms))
	for i, s := range state.Syms {
		if s.Section != 1 || !strings.HasPrefix(s.Name, "go:itab.") {
			continue
		}
		addr := state.SymAddr[i]
		if addr == 0 {
			continue
		}
		inter := *(*uintptr)(unsafe.Pointer(addr))
		typ := *(*uintptr)(unsafe.Pointer(addr + 8))
		if inter == 0 || typ == 0 {
			continue
		}
		if p := runtime.MyOSGetItab(unsafe.Pointer(inter), unsafe.Pointer(typ)); p != nil {
			canonItab[i] = uintptr(p)
		}
	}
	for _, r := range state.Relocs {
		if r.SymIndex == 0xffffffff || int(r.SymIndex) >= len(canonItab) {
			continue
		}
		c := canonItab[r.SymIndex]
		if c == 0 || c == state.SymAddr[r.SymIndex] {
			continue
		}
		typ := r.Typ & 0x7fff
		if typ != 1 && typ != 7 && typ != 14 {
			continue
		}
		site := state.Base + uintptr(r.Offset)
		if r.Section == 1 {
			site = state.DataBase + uintptr(r.Offset)
		}
		patchCanonicalRef(state, r, site, c)
	}
}
