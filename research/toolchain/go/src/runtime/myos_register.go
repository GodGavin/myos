// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime

import "unsafe"

// pinnedTypemapOwners tracks which module owns each map in pinnedTypemaps.
var pinnedTypemapOwners []*moduledata

// myosPinnedModules keeps every registered module's moduledata reachable from
// a GC root. The runtime chain (firstmoduledata.next / modulesSlice) is not a
// reliable GC root across unlink/relink during a refused unload: the loader
// drops its own references before the reference scan, so without this pin a
// GC during the scan can free a module's moduledata and leave a dangling
// pointer in the chain (observed as a crash in MyOSModuleInUse).
var myosPinnedModules []*moduledata

func myosPinModule(md *moduledata) {
	for _, m := range myosPinnedModules {
		if m == md {
			return
		}
	}
	myosPinnedModules = append(myosPinnedModules, md)
	if MyOSUnloadDebug {
		println("myosPin md", uintptr(unsafe.Pointer(md)), "pinned", len(myosPinnedModules))
	}
}

func myosUnpinModule(md *moduledata) {
	for i, m := range myosPinnedModules {
		if m == md {
			copy(myosPinnedModules[i:], myosPinnedModules[i+1:])
			myosPinnedModules[len(myosPinnedModules)-1] = nil
			myosPinnedModules = myosPinnedModules[:len(myosPinnedModules)-1]
			return
		}
	}
}

// MyOSUnloadDebug enables diagnostic output for physical-unload reference scans.
var MyOSUnloadDebug bool

// MyOSScase aliases the unexported select-case type so the MyOS host loader
// can obtain its canonical type descriptor.
type MyOSScase = scase

// MyOSDebugItab enables diagnostic output in runtime.itabInit.
var MyOSDebugItab bool

// MyOSSetDebugItab toggles the itab diagnostic output.
func MyOSSetDebugItab(v bool) { MyOSDebugItab = v }

// MyOSRegisterModule is a prototype fork hook. It links a module's
// moduledata into the runtime chain and publishes its metadata.
// The production version must run under the appropriate world stop and
// validate the module before publication.
func MyOSRegisterModule(p unsafe.Pointer) {
	w := stopTheWorld(stwUnknown)
	md := (*moduledata)(p)
	if MyOSUnloadDebug {
		println("myosRegister md", uintptr(unsafe.Pointer(md)), "last", uintptr(unsafe.Pointer(lastmoduledatap)))
	}
	myosPinModule(md)
	md.next = nil
	lastmoduledatap.next = md
	lastmoduledatap = md
	modulesinit()
	if len(md.pluginpath) >= 12 && md.pluginpath[:12] == "myos/module/" {
		myosTypelinksInitModule(md)
	} else {
		typelinksinit()
	}
	pluginftabverify(md)
	moduledataverify1(md)
	lock(&itabLock)
	addModuleItabs(md)
	unlock(&itabLock)
	startTheWorld(w)
}

// MyOSUnregisterModule removes a module from the runtime module chain. It is
// only safe for a quiescent module with no types/itabs and no live callers;
// the host loader must enforce those preconditions and unmap the image only
// after this returns.
// MyOSModuleInUse conservatively reports whether any goroutine stack still
// contains a code address in the module's text range. It is used to refuse
// physical unload while module code may still be running. Hidden references
// in the host heap are not covered by this check.
func myosWordInRange(v, lo, hi uintptr) bool {
	return v >= lo && v < hi
}

func myosScanWords(lo, hi, targetLo, targetHi uintptr) bool {
	ptrSize := unsafe.Sizeof(uintptr(0))
	for addr := lo; addr+ptrSize <= hi; addr += ptrSize {
		v := *(*uintptr)(unsafe.Pointer(addr))
		if myosWordInRange(v, targetLo, targetHi) {
			return true
		}
	}
	return false
}

func myosScanWordsSkipping(lo, hi, skipLo, skipHi, targetLo, targetHi uintptr) bool {
	if lo < skipHi && hi > skipLo {
		if lo < skipLo && myosScanWords(lo, skipLo, targetLo, targetHi) { return true }
		if hi > skipHi && myosScanWords(skipHi, hi, targetLo, targetHi) { return true }
		return false
	}
	return myosScanWords(lo, hi, targetLo, targetHi)
}

func myosIsRuntimeObject(obj, objEnd uintptr) bool {
	for _, gp := range allgs {
		if gp == nil { continue }
		lo := uintptr(unsafe.Pointer(gp))
		if obj < lo+unsafe.Sizeof(g{}) && objEnd > lo { return true }
	}
	for mp := allm; mp != nil; mp = mp.alllink {
		lo := uintptr(unsafe.Pointer(mp))
		if obj < lo+unsafe.Sizeof(m{}) && objEnd > lo { return true }
		if n := cap(mp.profStack); n > 0 && len(mp.profStack) > 0 {
			lo = uintptr(unsafe.Pointer(&mp.profStack[0]))
			if obj < lo+uintptr(n)*unsafe.Sizeof(uintptr(0)) && objEnd > lo { return true }
		}
	}
	for mp := sched.freem; mp != nil; mp = mp.freelink {
		lo := uintptr(unsafe.Pointer(mp))
		if obj < lo+unsafe.Sizeof(m{}) && objEnd > lo { return true }
		if n := cap(mp.profStack); n > 0 && len(mp.profStack) > 0 {
			lo = uintptr(unsafe.Pointer(&mp.profStack[0]))
			if obj < lo+uintptr(n)*unsafe.Sizeof(uintptr(0)) && objEnd > lo { return true }
		}
	}
	for _, pp := range allp {
		if pp == nil { continue }
		lo := uintptr(unsafe.Pointer(pp))
		if obj < lo+unsafe.Sizeof(p{}) && objEnd > lo { return true }
		if pp.mcache != nil {
			lo = uintptr(unsafe.Pointer(pp.mcache))
			if obj < lo+unsafe.Sizeof(mcache{}) && objEnd > lo { return true }
		}
	}
	for _, sp := range mheap_.allspans {
		if sp == nil { continue }
		lo := uintptr(unsafe.Pointer(sp))
		if obj < lo+unsafe.Sizeof(mspan{}) && objEnd > lo { return true }
	}
	return false
}

func myosHeapHasRef(targetLo, targetHi, skipLo, skipHi uintptr, skips []uintptr) bool {
	ptrSize := unsafe.Sizeof(uintptr(0))
	found := false
	check := func(obj, addr, elemsize uintptr, noscan bool) bool {
		v := *(*uintptr)(unsafe.Pointer(addr))
		if !myosWordInRange(v, targetLo, targetHi) {
			return false
		}
		if MyOSUnloadDebug {
			println("myosUnload: heap obj", obj, "size", elemsize, "off", addr-obj, "val", v, "targetLo", targetLo, "targetHi", targetHi, "noscan", noscan)
			for k := uintptr(0); k < elemsize && k < 128; k += ptrSize {
				println("  word", k, *(*uintptr)(unsafe.Pointer(obj+k)))
			}
			return true
		}
		return true
	}
	for _, s := range mheap_.allspans {
		if s == nil || s.state.get() != mSpanInUse || s.allocBits == nil || s.elemsize == 0 || s.nelems == 0 {
			continue
		}
		base := s.base()
		noscan := s.spanclass.noscan()
		for i := uintptr(0); i < uintptr(s.nelems); i++ {
			if s.isFree(i) {
				continue
			}
			obj := base + i*s.elemsize
			objEnd := obj + s.elemsize
			if obj < skipHi && objEnd > skipLo {
				continue
			}
			if myosIsRuntimeObject(obj, objEnd) {
				continue
			}
			skip := false
			for k := 0; k+1 < len(skips); k += 2 {
				if obj < skips[k+1] && objEnd > skips[k] {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			if noscan {
				// Scan non-pointer objects conservatively, but never the last
				// word. For a noscan object whose requested size is smaller
				// than its size class, the trailing padding word can retain a
				// stale module address from a previous occupant of the slot;
				// that word is not a live reference. (A one-word slot has no
				// padding and is still scanned.)
				limit := objEnd
				if s.elemsize > ptrSize {
					limit = objEnd - ptrSize
				}
				for addr := obj; addr < limit; addr += ptrSize {
					if check(obj, addr, s.elemsize, true) {
						if !MyOSUnloadDebug {
							return true
						}
						found = true
					}
				}
				continue
			}
			// Pointer-containing object: scan exactly the GC pointer slots
			// from the object's type bitmap, so padding is never inspected.
			tp := s.typePointersOfUnchecked(obj)
			for {
				var addr uintptr
				if tp, addr = tp.nextFast(); addr == 0 {
					if tp, addr = tp.next(objEnd); addr == 0 {
						break
					}
				}
				if check(obj, addr, s.elemsize, false) {
					if !MyOSUnloadDebug {
						return true
					}
					found = true
				}
			}
		}
	}
	return found
}

func MyOSModuleInUse(p unsafe.Pointer, base, size uintptr, skips []uintptr) bool {
	md := (*moduledata)(p)
	if size == 0 {
		return true
	}
	targetLo := base
	targetHi := base + size
	w := stopTheWorld(stwUnknown)
	inUse := false
	self := getg()
	var pcBuf [128]uintptr
	for _, gp := range allgs {
		if gp == nil || gp == self || gp.stack.lo == 0 {
			continue
		}
		if pc := gp.syscallpc; pc >= md.text && pc < md.etext {
			if MyOSUnloadDebug {
				println("myosUnload: goroutine syscallpc", pc, "text", md.text, "etext", md.etext)
			}
			inUse = true
			break
		}
		var u unwinder
		u.init(gp, unwindSilentErrors)
		n := tracebackPCs(&u, 0, pcBuf[:])
		for i := 0; i < n; i++ {
			pc := pcBuf[i]
			if pc > 0 {
				pc--
			}
			if pc >= md.text && pc < md.etext {
				if MyOSUnloadDebug {
					println("myosUnload: goroutine pc", pc, "text", md.text, "etext", md.etext)
				}
				inUse = true
				break
			}
		}
		if inUse {
			break
		}
	}
	if !inUse {
		if MyOSUnloadDebug {
			println("myosPinned len", len(myosPinnedModules), "target", uintptr(unsafe.Pointer(md)))
			for _, pm := range myosPinnedModules {
				println("  pinned", uintptr(unsafe.Pointer(pm)))
			}
		}
		m0Lo := uintptr(unsafe.Pointer(&m0))
		m0Hi := m0Lo + unsafe.Sizeof(m{})
		for md2 := &firstmoduledata; md2 != nil; md2 = md2.next {
			if MyOSUnloadDebug {
				println("myosUnload: chain md2", uintptr(unsafe.Pointer(md2)))
				println("myosUnload: chain next", uintptr(unsafe.Pointer(md2.next)))
			}
			if md2 == md {
				continue
			}
			for _, r := range [][2]uintptr{
				{md2.data, md2.edata},
				{md2.bss, md2.ebss},
				{md2.noptrdata, md2.enoptrdata},
				{md2.noptrbss, md2.enoptrbss},
			} {
				if r[0] < r[1] && myosScanWordsSkipping(r[0], r[1], m0Lo, m0Hi, targetLo, targetHi) {
					if MyOSUnloadDebug {
						println("myosUnload: global md2", uintptr(unsafe.Pointer(md2)), "rangeLo", r[0], "rangeHi", r[1])
					}
					inUse = true
					break
				}
			}
			if inUse {
				break
			}
		}
	}
	if !inUse {
		mdLo := uintptr(unsafe.Pointer(md))
		mdHi := mdLo + unsafe.Sizeof(moduledata{})
		inUse = myosHeapHasRef(targetLo, targetHi, mdLo, mdHi, skips)
	}
	startTheWorld(w)
	return inUse
}

// myosDropModuleTypelinks removes the runtime's per-module typelink cache entry
// for md and clears its pointer slots so the module's type descriptors are not
// retained by runtime caches during a restricted unload. The cache is rebuilt
// lazily (and by MyOSRestoreModuleUnload on refusal).
func myosDropModuleTypelinks(md *moduledata) {
	lock(&moduleToTypelinksLock)
	if sl, ok := moduleToTypelinks[md]; ok {
		for i := range sl {
			sl[i] = nil
		}
		delete(moduleToTypelinks, md)
	}
	unlock(&moduleToTypelinksLock)
}

func myosDropTypemap(md *moduledata) {
	if md.typemap == nil {
		return
	}
	oldMaps := pinnedTypemaps
	oldOwners := pinnedTypemapOwners
	maps := oldMaps[:0]
	owners := oldOwners[:0]
	for i, owner := range oldOwners {
		if owner == md {
			continue
		}
		maps = append(maps, oldMaps[i])
		owners = append(owners, owner)
	}
	pinnedTypemaps = maps
	pinnedTypemapOwners = owners
	for i := len(maps); i < len(oldMaps); i++ {
		oldMaps[i] = nil
		oldOwners[i] = nil
	}
	clear(md.typemap)
	md.typemap = nil
}

type myosPreparedUnload struct {
	md         *moduledata
	prev       *moduledata
	next       *moduledata
	itabPtr    unsafe.Pointer
	itabCount  int
	hadTypemap bool
}

func myosUnlinkModuleLocked(md *moduledata) (*moduledata, *moduledata) {
	prev := &firstmoduledata
	for prev.next != nil && prev.next != md {
		prev = prev.next
	}
	if prev.next != md {
		if MyOSUnloadDebug { println("myosUnlink: not in chain md", uintptr(unsafe.Pointer(md))) }
		return nil, nil
	}
	next := md.next
	if MyOSUnloadDebug {
		println("myosUnlink md", uintptr(unsafe.Pointer(md)), "prev", uintptr(unsafe.Pointer(prev)), "next", uintptr(unsafe.Pointer(next)))
	}
	prev.next = next
	if lastmoduledatap == md { lastmoduledatap = prev }
	md.next = nil
	modulesinit()
	return prev, next
}

func myosRelinkModuleLocked(md *moduledata, prev, next *moduledata) {
	if MyOSUnloadDebug {
		println("myosRelink md", uintptr(unsafe.Pointer(md)), "prev", uintptr(unsafe.Pointer(prev)), "next", uintptr(unsafe.Pointer(next)))
	}
	if prev == nil { return }
	md.next = next
	prev.next = md
	if lastmoduledatap == prev { lastmoduledatap = md }
	modulesinit()
}

func myosRemoveModuleItabs(md *moduledata) []*itab {
	if md.types == md.etypes {
		return nil
	}
	lock(&itabLock)
	old := itabTable
	var kept, removed []*itab
	if old != nil {
		base := unsafe.Pointer(&old.entries)
		ptrSize := unsafe.Sizeof(uintptr(0))
		for i := uintptr(0); i < old.size; i++ {
			it := *(**itab)(unsafe.Add(base, i*ptrSize))
			if it == nil {
				continue
			}
			ty := uintptr(unsafe.Pointer(it.Type))
			in := uintptr(unsafe.Pointer(it.Inter))
			if (ty >= md.types && ty < md.etypes) || (in >= md.types && in < md.etypes) {
				removed = append(removed, it)
			} else {
				kept = append(kept, it)
			}
		}
	}
	itabTableInit.size = itabInitSize
	itabTableInit.count = 0
	for i := range itabTableInit.entries {
		itabTableInit.entries[i] = nil
	}
	itabTable = &itabTableInit
	for _, it := range kept {
		itabAdd(it)
	}
	unlock(&itabLock)
	return removed
}

// MyOSPrepareModuleUnload removes a module's itabs and typemap from runtime
// globals before the loader runs GC and reference scans. The returned token
// must be passed to MyOSRestoreModuleUnload on failure or
// MyOSDiscardModuleUnload on success.
func MyOSPrepareModuleUnload(p unsafe.Pointer) unsafe.Pointer {
	md := (*moduledata)(p)
	w := stopTheWorld(stwUnknown)
	removed := myosRemoveModuleItabs(md)
	had := md.typemap != nil
	myosDropTypemap(md)
	myosDropModuleTypelinks(md)
	tok := (*myosPreparedUnload)(persistentalloc(unsafe.Sizeof(myosPreparedUnload{}), unsafe.Sizeof(uintptr(0)), &memstats.other_sys))
	tok.md = md
	tok.prev, tok.next = myosUnlinkModuleLocked(md)
	tok.hadTypemap = had
	tok.itabCount = len(removed)
	if len(removed) > 0 {
		ptrSize := unsafe.Sizeof(uintptr(0))
		arr := persistentalloc(uintptr(len(removed))*ptrSize, ptrSize, &memstats.other_sys)
		for i, it := range removed {
			*(**itab)(unsafe.Add(arr, uintptr(i)*ptrSize)) = it
		}
		tok.itabPtr = arr
	}
	startTheWorld(w)
	return unsafe.Pointer(tok)
}

// MyOSRestoreModuleUnload restores itabs and typemap after a refused unload.
func MyOSRestoreModuleUnload(tokp unsafe.Pointer) {
	if tokp == nil {
		return
	}
	tok := (*myosPreparedUnload)(tokp)
	w := stopTheWorld(stwUnknown)
	myosRelinkModuleLocked(tok.md, tok.prev, tok.next)
	if tok.hadTypemap && tok.md.typemap == nil {
		myosTypelinksInitModule(tok.md)
	}
	if tok.itabPtr != nil {
		ptrSize := unsafe.Sizeof(uintptr(0))
		lock(&itabLock)
		for i := 0; i < tok.itabCount; i++ {
			it := *(**itab)(unsafe.Add(tok.itabPtr, uintptr(i)*ptrSize))
			itabAdd(it)
		}
		unlock(&itabLock)
	}
	startTheWorld(w)
}

// MyOSDiscardModuleUnload drops references to a committed unload token.
func MyOSDiscardModuleUnload(tokp unsafe.Pointer) {
	if tokp == nil {
		return
	}
	tok := (*myosPreparedUnload)(tokp)
	tok.md = nil
	tok.prev = nil
	tok.next = nil
	tok.itabPtr = nil
	tok.itabCount = 0
}

// MyOSRestoreModuleTypemap rebuilds a dropped module typemap after a refused
// unload.
func MyOSRestoreModuleTypemap(p unsafe.Pointer) {
	md := (*moduledata)(p)
	w := stopTheWorld(stwUnknown)
	if md.typemap == nil {
		myosTypelinksInitModule(md)
	}
	startTheWorld(w)
}

// MyOSModuleHasItabs reports whether the runtime itab table contains an itab
// whose concrete or interface type lies in the module's type range.
func MyOSModuleHasItabs(p unsafe.Pointer) bool {
	md := (*moduledata)(p)
	if md.types == md.etypes {
		return false
	}
	lock(&itabLock)
	t := itabTable
	found := false
	if t != nil {
		base := unsafe.Pointer(&t.entries)
		ptrSize := unsafe.Sizeof(uintptr(0))
		for i := uintptr(0); i < t.size; i++ {
			it := *(**itab)(unsafe.Add(base, i*ptrSize))
			if it == nil {
				continue
			}
			ty := uintptr(unsafe.Pointer(it.Type))
			in := uintptr(unsafe.Pointer(it.Inter))
			if (ty >= md.types && ty < md.etypes) || (in >= md.types && in < md.etypes) {
				found = true
				break
			}
		}
	}
	unlock(&itabLock)
	return found
}

func MyOSUnregisterModule(p unsafe.Pointer) {
	w := stopTheWorld(stwUnknown)
	md := (*moduledata)(p)
	myosDropTypemap(md)
	myosDropModuleTypelinks(md)
	myosUnlinkModuleLocked(md)
	myosUnpinModule(md)
	startTheWorld(w)
}

// MyOSRunInitTask is a prototype fork hook for running a module init task.
func MyOSRunInitTask(p unsafe.Pointer) {
	doInit([]*initTask{(*initTask)(p)})
}

func myosTypePkgPath(t *_type) string {
	ut := t.Uncommon()
	if ut == nil {
		return ""
	}
	return resolveNameOff(unsafe.Pointer(t), ut.PkgPath).Name()
}

func myosIsModulePrivate(t *_type) bool {
	p := myosTypePkgPath(t)
	return len(p) >= 5 && p[:5] == "myos/"
}

// myosTypelinksInitModule canonicalizes identical types across modules using
// typesEqual. This includes myos/ named types: two modules that define the
// same package path, type name and structure share one descriptor (and one
// typemap target), matching native Go's type identity rules. The loader
// rewrites static references to the canonical descriptor after registration.
func myosTypelinksInitModule(md *moduledata) {
	typehash := make(map[uint32][]*_type)
	modules := activeModules()
	for _, prev := range modules {
		if prev == md {
			break
		}
		for _, t := range moduleTypelinks(prev) {
			if prev.typemap != nil {
				if ct := prev.typemap[t]; ct != nil {
					t = ct
				}
			}
			found := false
			for _, tcur := range typehash[t.Hash] {
				if tcur == t {
					found = true
					break
				}
			}
			if !found {
				typehash[t.Hash] = append(typehash[t.Hash], t)
			}
		}
	}
	mdTypelinks := moduleTypelinks(md)
	if md.typemap == nil {
		tm := make(map[*_type]*_type, len(mdTypelinks))
		pinnedTypemaps = append(pinnedTypemaps, tm)
		pinnedTypemapOwners = append(pinnedTypemapOwners, md)
		md.typemap = tm
	}
	for _, t := range mdTypelinks {
		set := t
		for _, candidate := range typehash[t.Hash] {
			seen := map[_typePair]struct{}{}
			if typesEqual(t, candidate, seen) {
				set = candidate
				break
			}
		}
		md.typemap[t] = set
	}
	// The hash buckets are scratch state. Clear their pointer slots so the
	// garbage arrays left on the host heap do not keep pointers into prior
	// modules that may be physically unloaded later.
	for _, sl := range typehash {
		for i := range sl {
			sl[i] = nil
		}
	}
}

// MyOSGetItab returns the runtime's canonical itab for an interface and
// concrete type, creating it if necessary. The loader uses it after type
// canonicalization to point static interface conversions at the same itab
// across module generations.
func MyOSGetItab(inter, typ unsafe.Pointer) unsafe.Pointer {
	return unsafe.Pointer(getitab((*interfacetype)(inter), (*_type)(typ), false))
}

// MyOSLookupTypeMap exposes the module typemap for prototype verification.
func MyOSLookupTypeMap(p unsafe.Pointer, off int32) unsafe.Pointer {
	md := (*moduledata)(p)
	if md.typemap == nil {
		return nil
	}
	t := (*_type)(unsafe.Pointer(md.types + uintptr(off)))
	return unsafe.Pointer(md.typemap[t])
}

// MyOSHostTypes returns the unique type descriptors registered in the host
// moduledata typelinks. The MyOS host loader uses it to build a canonical
// "type:<name>" export table automatically instead of listing host types by
// hand.
func MyOSHostTypes() []unsafe.Pointer {
	var out []unsafe.Pointer
	seen := make(map[*_type]bool)
	for _, md := range activeModules() {
		for _, t := range moduleTypelinks(md) {
			if md.typemap != nil {
				if ct := md.typemap[t]; ct != nil {
					t = ct
				}
			}
			if t == nil || seen[t] {
				continue
			}
			if myosIsModulePrivate(t) {
				continue
			}
			seen[t] = true
			out = append(out, unsafe.Pointer(t))
		}
	}
	return out
}
