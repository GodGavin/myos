// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"fmt"
	"strings"
	"unsafe"
)

// RelocSymbol is the OS-independent symbol view used by the relocator.
type RelocSymbol struct {
	Name    string
	Section uint32
	Offset  uint64
	Size    uint64
	Kind    uint32
	ABI     uint32
}

// RelocImport is the OS-independent import view used by the relocator.
type RelocImport struct {
	Name string
	ABI  uint32
	Sig  string
}

// Reloc is the OS-independent relocation record.
type Reloc struct {
	Section   uint32
	Offset    uint64
	Typ       uint32
	SymIndex  uint32
	ImportIdx uint32
	Addend    int64
}

// RelocState carries the loader-specific memory addresses plus the mutable
// tables used while applying relocations.
type RelocState struct {
	Base, DataBase uintptr
	TextSize       uintptr
	DataSize       uintptr
	SymAddr        []uintptr
	Syms           []RelocSymbol
	Imports        []RelocImport
	Relocs         []Reloc
	Exports        map[string]HostExport
	HostSigs       map[string]string
	SigAware       bool
	TypesBase      uintptr
	TypesLimit     uintptr

	NextTypeSlot uintptr
	NextTramp    uintptr
	TypeSlots    map[string]uintptr
	Tramps       map[string]uintptr
	CanonicalOffs map[int32]uintptr
}

func (s *RelocState) rewriteType(site uintptr, name string, exp HostExport) {
	start := site - 3
	b0 := *(*byte)(unsafe.Pointer(start))
	b1 := *(*byte)(unsafe.Pointer(start + 1))
	b2 := *(*byte)(unsafe.Pointer(start + 2))
	if b0 < 0x48 || b0 > 0x4f || b1 != 0x8d || (b2&0xc7) != 0x05 {
		panic("unexpected type load instruction")
	}
	slot, ok := s.TypeSlots[name]
	if !ok {
		slot = s.NextTypeSlot
		s.NextTypeSlot += 8
		*(*uint64)(unsafe.Pointer(slot)) = uint64(exp.Addr)
		s.TypeSlots[name] = slot
	}
	*(*byte)(unsafe.Pointer(start + 1)) = 0x8b
	*(*int32)(unsafe.Pointer(start + 3)) = int32(slot - (start + 7))
}

func (s *RelocState) allocTramp() uintptr {
	if s.NextTramp+16 > s.Base+s.TextSize+s.DataSize+4096 {
		panic("trampoline area full")
	}
	t := s.NextTramp
	s.NextTramp += 16
	return t
}

// Relocate applies all module relocations. It is shared by the Linux and
// Windows loaders; only the memory addresses and export table differ.
func Relocate(s *RelocState) {
	if s.TypeSlots == nil {
		s.TypeSlots = map[string]uintptr{}
	}
	if s.Tramps == nil {
		s.Tramps = map[string]uintptr{}
	}
	if s.CanonicalOffs == nil {
		s.CanonicalOffs = map[int32]uintptr{}
	}
	for _, r := range s.Relocs {
		site := s.Base + uintptr(r.Offset)
		if r.Section == 1 {
			site = s.DataBase + uintptr(r.Offset)
		}
		var target uintptr
		var hostTypeAddr uintptr
		typ := r.Typ & 0x7fff
		if typ == 23 || typ == 24 || typ == 10 || typ == 99 || typ == 25 || typ == 102 {
			continue
		}
		if r.SymIndex != 0xffffffff && int(r.SymIndex) < len(s.SymAddr) {
			sname := s.Syms[r.SymIndex].Name
			if strings.HasPrefix(sname, "type:") {
				if exp, ok := s.Exports[sname]; ok && typ == 14 {
					s.rewriteType(site, sname, exp)
					continue
				}
			}
			if exp, ok := s.Exports[sname]; ok && typ == 7 {
				target = exp.Addr
			} else if strings.HasPrefix(sname, "type:") && !strings.HasPrefix(sname, "type:myos/") && (typ == 1 || typ == 5 || typ == 26) {
				if exp, ok := s.Exports[sname]; ok {
					if typ == 5 || typ == 26 {
						target = s.SymAddr[r.SymIndex]
						hostTypeAddr = exp.Addr
					} else {
						target = exp.Addr
					}
				} else {
					target = s.SymAddr[r.SymIndex]
				}
			} else {
				target = s.SymAddr[r.SymIndex]
			}
			if strings.HasPrefix(sname, "type:.namedata") {
				rs := s.Syms[r.SymIndex]
				synthetic := typ == 1 && r.Addend == 8 && r.Section == rs.Section && r.Offset == rs.Offset
				if !synthetic {
					target = s.SymAddr[r.SymIndex] + 8
				}
			}
		} else {
			if int(r.ImportIdx) >= len(s.Imports) {
				panic("bad import index")
			}
			imp := s.Imports[r.ImportIdx]
			name := imp.Name
			if name == "runtime.writeBarrier" {
				start := site - 2
				if *(*byte)(unsafe.Pointer(start)) != 0x83 || *(*byte)(unsafe.Pointer(start+1)) != 0x3d {
					panic("unexpected writeBarrier instruction")
				}
				exp, ok := s.Exports[name]
				if !ok {
					panic("unresolved host export: " + name)
				}
				stub := s.allocTramp()
				*(*byte)(unsafe.Pointer(stub)) = 0x50
				*(*byte)(unsafe.Pointer(stub + 1)) = 0x48
				*(*byte)(unsafe.Pointer(stub + 2)) = 0xb8
				*(*uint64)(unsafe.Pointer(stub + 3)) = uint64(exp.Addr)
				*(*byte)(unsafe.Pointer(stub + 11)) = 0x83
				*(*byte)(unsafe.Pointer(stub + 12)) = 0x38
				*(*byte)(unsafe.Pointer(stub + 13)) = 0x00
				*(*byte)(unsafe.Pointer(stub + 14)) = 0x58
				*(*byte)(unsafe.Pointer(stub + 15)) = 0xc3
				*(*byte)(unsafe.Pointer(start)) = 0xe8
				*(*int32)(unsafe.Pointer(start + 1)) = int32(stub - (start + 5))
				*(*byte)(unsafe.Pointer(start + 5)) = 0x90
				*(*byte)(unsafe.Pointer(start + 6)) = 0x90
				continue
			}
			if typ == 23 {
				continue
			}
			exp, ok := s.Exports[name]
			if !ok {
				panic("unresolved host export: " + name)
			}
			if s.SigAware {
				if hsig, ok := s.HostSigs[name]; ok && hsig != "" {
					if imp.Sig == "" {
						panic("missing ABI signature for " + name)
					}
					if imp.Sig != hsig {
						panic(fmt.Sprintf("ABI signature mismatch for %s: image %q host %q", name, imp.Sig, hsig))
					}
				} else if imp.Sig != "" {
					panic(fmt.Sprintf("host has no ABI signature for %s (image %q)", name, imp.Sig))
				}
			}
			if typ == 7 && !strings.HasPrefix(name, "type:") && name != "runtime.morestack" && name != "runtime.morestack_noctxt" {
				if exp.ABI != 1 {
					panic(fmt.Sprintf("ABI mismatch for call %s: host %d (want ABIInternal 1)", name, exp.ABI))
				}
			} else if imp.ABI != 0 && exp.ABI != imp.ABI {
				panic(fmt.Sprintf("ABI mismatch for %s: image %d host %d", name, imp.ABI, exp.ABI))
			}
			if strings.HasPrefix(name, "type:") && r.Section == 0 {
				s.rewriteType(site, name, exp)
				continue
			}
			target = exp.Addr
			if typ == 7 {
				var tramp uintptr
				tramp, ok = s.Tramps[name]
				if !ok {
					tramp = s.allocTramp()
					copy(unsafe.Slice((*byte)(unsafe.Pointer(tramp)), 14), []byte{0xff, 0x25, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
					*(*uint64)(unsafe.Pointer(tramp + 6)) = uint64(target)
					s.Tramps[name] = tramp
				}
				target = tramp
			}
		}
		switch typ {
		case 7, 14:
			*(*int32)(unsafe.Pointer(site)) = int32(int64(target) + r.Addend - int64(site+4))
		case 1:
			*(*uint64)(unsafe.Pointer(site)) = uint64(target) + uint64(r.Addend)
		case 5, 26:
			var addrBase uintptr
			if r.SymIndex != 0xffffffff && int(r.SymIndex) < len(s.SymAddr) {
				ts := s.Syms[r.SymIndex]
				if ts.Section == 1 && target >= s.TypesBase && target < s.TypesLimit {
					addrBase = s.TypesBase
				} else if ts.Section == 0 {
					addrBase = s.Base
				}
			}
			if addrBase == 0 {
				for i, sym := range s.Syms {
					if sym.Section == r.Section && r.Offset >= sym.Offset && r.Offset < sym.Offset+sym.Size {
						addrBase = s.SymAddr[i]
						break
					}
				}
			}
			if addrBase == 0 {
				panic("R_ADDROFF: base not found")
			}
			off := int64(target) + r.Addend - int64(addrBase)
			if off < -1<<31 || off > 1<<31-1 {
				panic(fmt.Sprintf("R_ADDROFF out of range: %d", off))
			}
			if hostTypeAddr != 0 {
				s.CanonicalOffs[int32(off)] = hostTypeAddr
			}
			*(*uint32)(unsafe.Pointer(site)) = uint32(off)
		default:
			panic(fmt.Sprintf("unsupported reloc type %d", typ))
		}
	}
}
