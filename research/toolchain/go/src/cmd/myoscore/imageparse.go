// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"encoding/binary"
	"fmt"
)

// ImageBuilder receives records while a .myx container is parsed. Keeping the
// parser OS-independent lets each loader keep its own native image structs
// without duplicating the container format logic.
type ImageBuilder interface {
	AddSection(data []byte)
	AddSymbol(name string, section uint32, offset, size uint64, kind, abi uint32)
	AddImport(name string, abi uint32)
	AddImportSig(name, sig string)
	AddReloc(section uint32, offset uint64, typ uint32, symIndex, importIdx uint32, addend int64)
	SetTarget(target string)
	SetPclntab(data []byte)
	SetGofuncOffset(off int)
	SetABI(abi string)
	SetEntry(entry int)
}

// TypesInfoBuilder is implemented by loaders that consume the Go 1.27
// contiguous types region metadata (image record 11).
type TypesInfoBuilder interface {
	SetTypesInfo(typeDescLen, itabOffset, itabSize uint64)
}

// ParseImage parses a MYXP v1 container and feeds its records to bld. It
// validates record counts, the image target (portable or hostTarget) and the
// presence of pclntab metadata.
func ParseImage(b []byte, hostTarget string, bld ImageBuilder) error {
	if len(b) < 28 || string(b[:4]) != "MYXP" {
		return fmt.Errorf("bad image magic")
	}
	off := 4
	version := binary.LittleEndian.Uint32(b[off:])
	off += 4
	if version != 1 {
		return fmt.Errorf("unsupported image version")
	}
	sectionCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	symbolCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	importCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	relocCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	entry := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	bld.SetEntry(entry)

	sections := 0
	symbols := 0
	imports := 0
	relocs := 0
	target := ""
	pclnLen := 0
	for off+8 <= len(b) {
		tag := binary.LittleEndian.Uint32(b[off:])
		off += 4
		n := int(binary.LittleEndian.Uint32(b[off:]))
		off += 4
		if n < 0 || off+n > len(b) {
			return fmt.Errorf("image record out of bounds")
		}
		p := b[off : off+n]
		off += n
		switch tag {
		case 1:
			po := 0
			_ = ReadString(p, &po)
			po += 4 // flags
			dn := int(binary.LittleEndian.Uint32(p[po:]))
			po += 4
			bld.AddSection(append([]byte(nil), p[po:po+dn]...))
			sections++
		case 2:
			po := 0
			name := ReadString(p, &po)
			sec := binary.LittleEndian.Uint32(p[po:])
			po += 4
			soff := binary.LittleEndian.Uint64(p[po:])
			po += 8
			ssize := binary.LittleEndian.Uint64(p[po:])
			po += 8
			kind := binary.LittleEndian.Uint32(p[po:])
			po += 4
			abi := binary.LittleEndian.Uint32(p[po:])
			bld.AddSymbol(name, sec, soff, ssize, kind, abi)
			symbols++
		case 3:
			po := 0
			name := ReadString(p, &po)
			abi := binary.LittleEndian.Uint32(p[po:])
			bld.AddImport(name, abi)
			imports++
		case 4:
			po := 0
			sec := binary.LittleEndian.Uint32(p[po:])
			po += 4
			roff := binary.LittleEndian.Uint64(p[po:])
			po += 8
			typ := binary.LittleEndian.Uint32(p[po:])
			po += 4
			si := binary.LittleEndian.Uint32(p[po:])
			po += 4
			ii := binary.LittleEndian.Uint32(p[po:])
			po += 4
			add := int64(binary.LittleEndian.Uint64(p[po:]))
			bld.AddReloc(sec, roff, typ, si, ii, add)
			relocs++
		case 5:
			po := 0
			target = ReadString(p, &po)
			bld.SetTarget(target)
		case 6:
			pclnLen = len(p)
			bld.SetPclntab(append([]byte(nil), p...))
		case 7:
			if len(p) >= 8 {
				bld.SetGofuncOffset(int(binary.LittleEndian.Uint64(p)))
			}
		case 8:
			po := 0
			abi := ReadString(p, &po)
			bld.SetABI(abi)
		case 9:
			po := 0
			if len(p) < 4 {
				return fmt.Errorf("bad import signature record")
			}
			count := int(binary.LittleEndian.Uint32(p[po:]))
			po += 4
			for i := 0; i < count; i++ {
				name := ReadString(p, &po)
				sig := ReadString(p, &po)
				bld.AddImportSig(name, sig)
			}
		case 11:
			// Go 1.27 contiguous types region: typedesclen, itaboffset,
			// itabsize (all uint64).
			if len(p) < 24 {
				return fmt.Errorf("bad types info record")
			}
			if xb, ok := bld.(TypesInfoBuilder); ok {
				xb.SetTypesInfo(binary.LittleEndian.Uint64(p[0:]),
					binary.LittleEndian.Uint64(p[8:]), binary.LittleEndian.Uint64(p[16:]))
			}
		}
	}
	if sections != sectionCount || symbols != symbolCount || imports != importCount || relocs != relocCount {
		return fmt.Errorf("image record count mismatch")
	}
	if target != "portable" && target != hostTarget {
		return fmt.Errorf("target mismatch: %s", target)
	}
	if pclnLen == 0 {
		return fmt.Errorf("image has no pclntab metadata")
	}
	return nil
}
