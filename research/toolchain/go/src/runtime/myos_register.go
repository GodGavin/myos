package runtime

import "unsafe"

// pinnedTypemapOwners tracks which module owns each map in pinnedTypemaps.
var pinnedTypemapOwners []*moduledata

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
	for _, i := range md.itablinks {
		itabAdd(i)
	}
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

func myosHeapHasRef(targetLo, targetHi, skipLo, skipHi uintptr, skips []uintptr) bool {
	ptrSize := unsafe.Sizeof(uintptr(0))
	for _, s := range mheap_.allspans {
		if s == nil || s.state.get() != mSpanInUse || s.allocBits == nil || s.elemsize == 0 || s.nelems == 0 {
			continue
		}
		base := s.base()
		for i := uintptr(0); i < uintptr(s.nelems); i++ {
			if s.isFree(i) {
				continue
			}
			if !s.markBitsForIndex(i).isMarked() {
				continue
			}
			obj := base + i*s.elemsize
			objEnd := obj + s.elemsize
			if obj < skipHi && objEnd > skipLo {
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
			for addr := obj; addr+ptrSize <= objEnd; addr += ptrSize {
				v := *(*uintptr)(unsafe.Pointer(addr))
				if myosWordInRange(v, targetLo, targetHi) {
					return true
				}
			}
		}
	}
	return false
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
				inUse = true
				break
			}
		}
		if inUse {
			break
		}
	}
	if !inUse {
		for md2 := &firstmoduledata; md2 != nil; md2 = md2.next {
			if md2 == md {
				continue
			}
			for _, r := range [][2]uintptr{
				{md2.data, md2.edata},
				{md2.bss, md2.ebss},
				{md2.noptrdata, md2.enoptrdata},
				{md2.noptrbss, md2.enoptrbss},
			} {
				if r[0] < r[1] && myosScanWords(r[0], r[1], targetLo, targetHi) {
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
	md.typemap = nil
}

// MyOSPrepareModuleUnload drops a module's typemap from runtime globals before
// the loader runs GC and reference scans. It returns true if a typemap was
// removed; MyOSRestoreModuleTypemap can restore it if the scan finds references.
func MyOSPrepareModuleUnload(p unsafe.Pointer) bool {
	md := (*moduledata)(p)
	w := stopTheWorld(stwUnknown)
	had := md.typemap != nil
	myosDropTypemap(md)
	startTheWorld(w)
	return had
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
	prev := &firstmoduledata
	for prev.next != nil && prev.next != md {
		prev = prev.next
	}
	if prev.next == md {
		prev.next = md.next
		if lastmoduledatap == md {
			lastmoduledatap = prev
		}
		md.next = nil
		modulesinit()
	}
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

// myosTypelinksInitModule is a prototype of module-private type identity.
// Host types are de-duplicated; types in the myos/ namespace are kept
// distinct per module until explicit cross-generation type versioning exists.
func myosTypelinksInitModule(md *moduledata) {
	typehash := make(map[uint32][]*_type)
	modules := activeModules()
	for _, prev := range modules {
		if prev == md {
			break
		}
		for _, tl := range prev.typelinks {
			var t *_type
			if prev.typemap == nil {
				t = (*_type)(unsafe.Pointer(prev.types + uintptr(tl)))
			} else {
				t = prev.typemap[typeOff(tl)]
			}
			if t == nil || myosIsModulePrivate(t) {
				continue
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
	if md.typemap == nil {
		tm := make(map[typeOff]*_type, len(md.typelinks))
		pinnedTypemaps = append(pinnedTypemaps, tm)
		pinnedTypemapOwners = append(pinnedTypemapOwners, md)
		md.typemap = tm
	}
	for _, tl := range md.typelinks {
		t := (*_type)(unsafe.Pointer(md.types + uintptr(tl)))
		if !myosIsModulePrivate(t) {
			for _, candidate := range typehash[t.Hash] {
				seen := map[_typePair]struct{}{}
				if typesEqual(t, candidate, seen) {
					t = candidate
					break
				}
			}
		}
		md.typemap[typeOff(tl)] = t
	}
}

// MyOSLookupTypeMap exposes the module typemap for prototype verification.
func MyOSLookupTypeMap(p unsafe.Pointer, off int32) unsafe.Pointer {
	md := (*moduledata)(p)
	if md.typemap == nil {
		return nil
	}
	return unsafe.Pointer(md.typemap[typeOff(off)])
}

// MyOSHostTypes returns the unique type descriptors registered in the host
// moduledata typelinks. The MyOS host loader uses it to build a canonical
// "type:<name>" export table automatically instead of listing host types by
// hand.
func MyOSHostTypes() []unsafe.Pointer {
	var out []unsafe.Pointer
	seen := make(map[*_type]bool)
	for _, md := range activeModules() {
		for _, tl := range md.typelinks {
			var t *_type
			if md.typemap == nil {
				t = (*_type)(unsafe.Pointer(md.types + uintptr(tl)))
			} else {
				t = md.typemap[typeOff(tl)]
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
