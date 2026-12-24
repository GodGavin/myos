package runtime

import "unsafe"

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
func MyOSModuleInUse(p unsafe.Pointer) bool {
	md := (*moduledata)(p)
	w := stopTheWorld(stwUnknown)
	inUse := false
	ptrSize := unsafe.Sizeof(uintptr(0))
	for _, gp := range allgs {
		if gp == nil {
			continue
		}
		if pc := gp.sched.pc; pc >= md.text && pc < md.etext {
			inUse = true
			break
		}
		lo := gp.stack.lo
		hi := gp.stack.hi
		if lo == 0 || hi <= lo || hi-lo > 1<<30 {
			continue
		}
		// Only scan the live part of the stack when the goroutine has a
		// saved stack pointer; unused stack slots below SP may retain stale
		// module code addresses from an earlier call.
		if sp := gp.sched.sp; sp >= lo && sp < hi {
			lo = sp
		}
		for sp := lo; sp+ptrSize <= hi; sp += ptrSize {
			v := *(*uintptr)(unsafe.Pointer(sp))
			if v >= md.text && v < md.etext {
				inUse = true
				break
			}
		}
		if inUse {
			break
		}
	}
	startTheWorld(w)
	return inUse
}

func MyOSUnregisterModule(p unsafe.Pointer) {
	w := stopTheWorld(stwUnknown)
	md := (*moduledata)(p)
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
