// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"cmd/internal/goobj"
	"cmd/internal/objabi"
	gobuildinfo "debug/buildinfo"
	"debug/elf"
	"debug/pe"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

var (
	flagMyOSOut        = flag.String("myosout", "", "write MyOS module image to `file`")
	flagMyOSModuleObjs = flag.String("myosmoduleobjs", "", "comma-separated module object files for -myosout")
	flagMyOSEntry      = flag.String("myosentry", "", "entry symbol for -myosout")
	flagMyOSTarget     = flag.String("myostarget", "portable", "target for -myosout")
)

// myosWriteImage lets the linker emit the module .myx container from the same
// link that produced the pclntab/rodata, instead of requiring a separate
// myosimage2 pass. Module text/data/relocs still come from the original module
// object files; import type-signature identities come from the linked loader.
func myosWriteImage(ctxt *Link) {
	if *flagMyOSOut == "" {
		return
	}
	lookup := func(name string) (string, uint32) {
		s1 := ctxt.loader.Lookup(name, 1)
		s0 := ctxt.loader.Lookup(name, 0)
		sig := ""
		if s1 != 0 {
			if gt := ctxt.loader.SymGoType(s1); gt != 0 {
				sig = ctxt.loader.SymName(gt)
			}
		}
		if sig == "" && s0 != 0 {
			if gt := ctxt.loader.SymGoType(s0); gt != 0 {
				sig = ctxt.loader.SymName(gt)
			}
		}
		abi := uint32(0)
		if s1 != 0 && name != "runtime.morestack" && name != "runtime.morestack_noctxt" {
			abi = 1
		}
		return sig, abi
	}
	var objs []string
	for _, p := range strings.Split(*flagMyOSModuleObjs, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			objs = append(objs, p)
		}
	}
	res, err := myosBuildImage(myosImgOptions{
		Objects:     objs,
		Entry:       *flagMyOSEntry,
		Target:      *flagMyOSTarget,
		MetadataExe: *flagOutfile,
		Lookup:      lookup,
	})
	if err != nil {
		Exitf("myosout: %v", err)
	}
	if err := os.WriteFile(*flagMyOSOut, res.Data, 0644); err != nil {
		Exitf("myosout write: %v", err)
	}
}

// myosImgOptions controls direct .myx image construction from module object files.
type myosImgOptions struct {
	Objects     []string
	Entry       string
	Target      string
	MetadataExe string
	// Lookup returns the compiler type-signature identity and ABI version for
	// an imported symbol. It may be nil for legacy images without signatures.
	Lookup func(name string) (sig string, abi uint32)
}

// myosImgResult is the generated image plus its record counts.
type myosImgResult struct {
	Data    []byte
	Symbols int
	Imports int
	Relocs  int
	Entry   int
	Text    int
	DataLen int
}

// myosBuildImage constructs a MYXP v1 module image. It is shared by the standalone
// myosimage2 tool and the patched linker's -myosout mode so both produce the
// same container.
func myosBuildImage(opts myosImgOptions) (res myosImgResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("myosimg: %v", r)
		}
	}()
	entryName := opts.Entry
	target := opts.Target
	if target == "" {
		target = "portable"
	}
	metadataExe := opts.MetadataExe
	type objCtx struct {
		r      *goobj.Reader
		refs   map[goobj.SymRef]string
		imgMap map[int]int
	}
	var objs []*objCtx
	for _, path := range opts.Objects {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		obj, err := myosImgExtractObject(b)
		if err != nil {
			panic(err)
		}
		r := goobj.NewReaderFromBytes(obj, true)
		if r == nil {
			panic("cannot read Go object: " + path)
		}
		refs := make(map[goobj.SymRef]string)
		for i := 0; i < r.NRefName(); i++ {
			rn := r.RefName(i)
			refs[rn.Sym()] = rn.Name(r)
		}
		objs = append(objs, &objCtx{r: r, refs: refs})
	}
	type symInfo struct {
		name      string
		section   int
		offset    int
		size      int
		kind      int
		abi       int
		objIdx    int
		origIndex int
		relocs    []goobj.Reloc
	}
	var syms []symInfo
	var text, data []byte
	for oi, oc := range objs {
		r := oc.r
		oc.imgMap = make(map[int]int)
		nalldef := r.NSym() + r.NHashed64def() + r.NHasheddef() + r.NNonpkgdef()
		for i := 0; i < nalldef; i++ {
			s := r.Sym(uint32(i))
			kind := objabi.SymKind(s.Type())
			isText := kind == objabi.STEXT
			isData := kind == objabi.SRODATA || kind == objabi.SNOPTRDATA || kind == objabi.SDATA ||
				kind == objabi.SBSS || kind == objabi.SNOPTRBSS
			if !isText && !isData {
				continue
			}
			name := s.Name(r)
			if name == "" {
				continue
			}
			var sec int
			var off int
			if isText {
				text = append(text, make([]byte, myosImgAlignUp(len(text), 16)-len(text))...)
				off = len(text)
				text = append(text, r.Data(uint32(i))...)
				sec = 0
			} else {
				data = append(data, make([]byte, myosImgAlignUp(len(data), 8)-len(data))...)
				off = len(data)
				d := r.Data(uint32(i))
				if strings.HasPrefix(name, "type:.namedata") {
					data = append(data, make([]byte, 8)...)
				}
				data = append(data, d...)
				if len(d) < int(s.Siz()) {
					data = append(data, make([]byte, int(s.Siz())-len(d))...)
				}
				sec = 1
			}
			si := len(syms)
			oc.imgMap[i] = si
			relocs := make([]goobj.Reloc, r.NReloc(uint32(i)))
			copy(relocs, r.Relocs(uint32(i)))
			size := int(s.Siz())
			if !isText && strings.HasPrefix(name, "type:.namedata") {
				size += 8
			}
			syms = append(syms, symInfo{name: name, section: sec, offset: off, size: size,
				kind: int(kind), abi: int(s.ABI()), objIdx: oi, origIndex: i, relocs: relocs})
		}
	}
	byName := make(map[string]int, len(syms))
	for i := range syms {
		if _, ok := byName[syms[i].name]; !ok {
			byName[syms[i].name] = i
		}
	}
	entryIndex := -1
	for i := range syms {
		if syms[i].name == entryName {
			entryIndex = i
			break
		}
	}
	if entryIndex < 0 {
		panic("entry symbol not found: " + entryName)
	}
	imports := make([]string, 0)
	importSig := make([]string, 0)
	importABI := make([]uint32, 0)
	importIndex := make(map[string]int)
	type relInfo struct {
		section    int
		offset     int
		typ        int
		symIndex   int
		importIdx  int
		addend     int64
	}
	var rels []relInfo
	for i := range syms {
		oc := objs[syms[i].objIdx]
		r := oc.r
		for _, rel := range syms[i].relocs {
			sr := rel.Sym()
			targetName := myosImgRefNameWithRefs(r, sr, oc.refs)
			symIdx := -1
			impIdx := -1
			if idx, ok := myosImgResolveSymIdx(r, sr); ok {
				if si, ok := oc.imgMap[idx]; ok {
					symIdx = si
				}
			}
			if symIdx < 0 {
				if si, ok := byName[targetName]; ok {
					symIdx = si
				}
			}
			if symIdx < 0 {
				var ok bool
				impIdx, ok = importIndex[targetName]
				if !ok {
					impIdx = len(imports)
					importIndex[targetName] = impIdx
					imports = append(imports, targetName)
					var isig string
					var iabi uint32
					if opts.Lookup != nil {
						isig, iabi = opts.Lookup(targetName)
					}
					importSig = append(importSig, isig)
					importABI = append(importABI, iabi)
				}
			}
			relOff := syms[i].offset + int(rel.Off())
			if strings.HasPrefix(syms[i].name, "type:.namedata") {
				relOff += 8
			}
			rels = append(rels, relInfo{section: syms[i].section, offset: relOff,
				typ: int(rel.Type()), symIndex: symIdx, importIdx: impIdx, addend: rel.Add()})
		}
		if syms[i].section == 1 && strings.HasPrefix(syms[i].name, "type:.namedata") {
			rels = append(rels, relInfo{section: 1, offset: syms[i].offset, typ: 1, symIndex: i, importIdx: -1, addend: 8})
		}
	}
	var recs bytes.Buffer
	for i, name := range []string{"text", "data"} {
		var p bytes.Buffer
		myosImgPutString(&p, name)
		flags := uint32(0x5) // R+X
		if i == 1 {
			flags = 0x3 // R+W
		}
		_ = binary.Write(&p, binary.LittleEndian, flags)
		secData := text
		if i == 1 {
			secData = data
		}
		_ = binary.Write(&p, binary.LittleEndian, uint32(len(secData)))
		p.Write(secData)
		myosImgPutRecord(&recs, 1, p.Bytes())
	}
	for _, s := range syms {
		var p bytes.Buffer
		myosImgPutString(&p, s.name)
		_ = binary.Write(&p, binary.LittleEndian, uint32(s.section))
		_ = binary.Write(&p, binary.LittleEndian, uint64(s.offset))
		_ = binary.Write(&p, binary.LittleEndian, uint64(s.size))
		_ = binary.Write(&p, binary.LittleEndian, uint32(s.kind))
		_ = binary.Write(&p, binary.LittleEndian, uint32(s.abi))
		myosImgPutRecord(&recs, 2, p.Bytes())
	}
	for i, name := range imports {
		var p bytes.Buffer
		myosImgPutString(&p, name)
		_ = binary.Write(&p, binary.LittleEndian, importABI[i])
		myosImgPutRecord(&recs, 3, p.Bytes())
	}
	{
		var p bytes.Buffer
		_ = binary.Write(&p, binary.LittleEndian, uint32(len(imports)))
		for i, name := range imports {
			myosImgPutString(&p, name)
			myosImgPutString(&p, importSig[i])
		}
		myosImgPutRecord(&recs, 9, p.Bytes())
	}
	for _, rel := range rels {
		var p bytes.Buffer
		_ = binary.Write(&p, binary.LittleEndian, uint32(rel.section))
		_ = binary.Write(&p, binary.LittleEndian, uint64(rel.offset))
		_ = binary.Write(&p, binary.LittleEndian, uint32(rel.typ))
		_ = binary.Write(&p, binary.LittleEndian, uint32(rel.symIndex))
		_ = binary.Write(&p, binary.LittleEndian, uint32(rel.importIdx))
		_ = binary.Write(&p, binary.LittleEndian, int64(rel.addend))
		myosImgPutRecord(&recs, 4, p.Bytes())
	}
	var tbuf bytes.Buffer
	myosImgPutString(&tbuf, target)
	myosImgPutRecord(&recs, 5, tbuf.Bytes())
	if metadataExe != "" {
		bi, err := gobuildinfo.ReadFile(metadataExe)
		if err != nil {
			panic("read metadata buildinfo: " + err.Error())
		}
		arch := runtime.GOARCH
		if i := strings.LastIndex(target, "/"); i >= 0 {
			arch = target[i+1:]
		}
		var abuf bytes.Buffer
		myosImgPutString(&abuf, bi.GoVersion+"/"+arch)
		myosImgPutRecord(&recs, 8, abuf.Bytes())
	}
	var pclnData []byte
	goFuncOffset := 0
	sectionCount := uint32(2)
	if metadataExe != "" {
		var rodata []byte
		if strings.HasSuffix(strings.ToLower(metadataExe), ".exe") {
			pclnData, goFuncOffset, rodata = myosImgReadPEMetadata(metadataExe)
		} else {
			f, err := elf.Open(metadataExe)
			if err != nil {
				panic(err)
			}
			syms, err := f.Symbols()
			if err != nil {
				panic(err)
			}
			pclnSym := myosImgFindELFSymbol(syms, "runtime.pclntab")
			epclnSym := myosImgFindELFSymbol(syms, "runtime.epclntab")
			goFuncSym := myosImgFindELFSymbol(syms, "go:func.*")
			if pclnSym == nil || epclnSym == nil || goFuncSym == nil {
				panic("metadata symbols not found")
			}
			pclnData = append([]byte(nil), myosImgReadELFRange(f, pclnSym.Value, epclnSym.Value)...)
			goFuncOffset = int(goFuncSym.Value - pclnSym.Value)
			rodataSym := myosImgFindELFSymbol(syms, "runtime.rodata")
			erodataSym := myosImgFindELFSymbol(syms, "runtime.erodata")
			if rodataSym != nil && erodataSym != nil && erodataSym.Value > rodataSym.Value {
				rodata = append([]byte(nil), myosImgReadELFRange(f, rodataSym.Value, erodataSym.Value)...)
			}
			f.Close()
		}
		myosImgPutRecord(&recs, 6, pclnData)
		var gbuf bytes.Buffer
		_ = binary.Write(&gbuf, binary.LittleEndian, uint64(goFuncOffset))
		myosImgPutRecord(&recs, 7, gbuf.Bytes())
		if len(rodata) == 0 {
			panic("metadata executable has no runtime.rodata section")
		}
		if len(rodata) > 0 {
			var p bytes.Buffer
			myosImgPutString(&p, "rodata")
			_ = binary.Write(&p, binary.LittleEndian, uint32(0x1)) // R
			_ = binary.Write(&p, binary.LittleEndian, uint32(len(rodata)))
			p.Write(rodata)
			myosImgPutRecord(&recs, 1, p.Bytes())
			sectionCount = 3
		}
	}
	var hdr bytes.Buffer
	hdr.WriteString("MYXP")
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(1))
	_ = binary.Write(&hdr, binary.LittleEndian, sectionCount)
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(len(syms)))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(len(imports)))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(len(rels)))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(entryIndex))
	hdr.Write(recs.Bytes())
	return myosImgResult{Data: hdr.Bytes(), Symbols: len(syms), Imports: len(imports), Relocs: len(rels), Entry: entryIndex, Text: len(text), DataLen: len(data)}, nil
}

func myosImgFindELFSymbol(syms []elf.Symbol, name string) *elf.Symbol {
	for i := range syms {
		if syms[i].Name == name {
			return &syms[i]
		}
	}
	return nil
}

func myosImgReadELFRange(f *elf.File, start, end uint64) []byte {
	for _, s := range f.Sections {
		if start >= s.Addr && end <= s.Addr+s.Size {
			d, err := s.Data()
			if err != nil {
				panic(err)
			}
			off := start - s.Addr
			return d[off : off+(end-start)]
		}
	}
	panic(fmt.Sprintf("ELF range %x..%x not in a section", start, end))
}

func myosImgFindPESymbol(syms []*pe.Symbol, name string) *pe.Symbol {
	for _, s := range syms {
		if s.Name == name {
			return s
		}
	}
	return nil
}

func myosImgReadPERange(f *pe.File, start, end uint64) []byte {
	for _, s := range f.Sections {
		secStart := uint64(s.VirtualAddress)
		secEnd := secStart + uint64(s.VirtualSize)
		if start >= secStart && end <= secEnd {
			d, err := s.Data()
			if err != nil {
				panic(err)
			}
			off := start - secStart
			n := end - start
			out := make([]byte, n)
			if off < uint64(len(d)) {
				copy(out, d[off:])
			}
			return out
		}
	}
	panic(fmt.Sprintf("PE range %x..%x not in a section", start, end))
}

func myosImgReadPEMetadata(path string) ([]byte, int, []byte) {
	f, err := pe.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	syms := f.Symbols
	rva := func(s *pe.Symbol) uint64 {
		if s == nil || s.SectionNumber <= 0 || int(s.SectionNumber) > len(f.Sections) {
			panic("bad PE metadata symbol")
		}
		return uint64(f.Sections[s.SectionNumber-1].VirtualAddress) + uint64(s.Value)
	}
	pclnSym := myosImgFindPESymbol(syms, "runtime.pclntab")
	epclnSym := myosImgFindPESymbol(syms, "runtime.epclntab")
	goFuncSym := myosImgFindPESymbol(syms, "go:func.*")
	if pclnSym == nil || epclnSym == nil || goFuncSym == nil {
		panic("PE metadata symbols not found")
	}
	pclnRVA := rva(pclnSym)
	pclnData := append([]byte(nil), myosImgReadPERange(f, pclnRVA, rva(epclnSym))...)
	goFuncOffset := int(rva(goFuncSym) - pclnRVA)
	rodataSym := myosImgFindPESymbol(syms, "runtime.rodata")
	erodataSym := myosImgFindPESymbol(syms, "runtime.erodata")
	var rodata []byte
	if rodataSym != nil && erodataSym != nil {
		r0, r1 := rva(rodataSym), rva(erodataSym)
		if r1 > r0 {
			rodata = append([]byte(nil), myosImgReadPERange(f, r0, r1)...)
		}
	}
	return pclnData, goFuncOffset, rodata
}

func myosImgExtractObject(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		return b, nil
	}
	off := 8
	for off+60 <= len(b) {
		h := b[off : off+60]
		name := string(bytes.TrimSpace(h[:16]))
		sizeField := string(bytes.TrimSpace(h[48:58]))
		var size int
		if _, err := fmt.Sscanf(sizeField, "%d", &size); err != nil {
			return nil, err
		}
		data := b[off+60 : off+60+size]
		if name == "_go_.o" || bytes.HasPrefix(data, []byte("go object ")) && name != "__.PKGDEF" {
			if i := bytes.IndexByte(data, '\n'); i >= 0 {
				data = data[i+1:]
			}
			markers := 0
			for i := 0; i+2 < len(data); i++ {
				if data[i] == '\n' && data[i+1] == '$' && data[i+2] == '$' {
					markers++
				}
				if data[i] == '\n' && data[i+1] == '!' && data[i+2] == '\n' && markers%2 == 0 {
					return data[i+3:], nil
				}
			}
			return nil, fmt.Errorf("export data terminator not found")
		}
		off += 60 + size
		if off%2 != 0 {
			off++
		}
	}
	return nil, fmt.Errorf("no Go object member found")
}

func myosImgRefName(r *goobj.Reader, sr goobj.SymRef) string {
	switch sr.PkgIdx {
	case goobj.PkgIdxSelf:
		return r.Sym(sr.SymIdx).Name(r)
	case goobj.PkgIdxNone:
		base := r.NSym() + r.NHashed64def() + r.NHasheddef()
		return r.Sym(uint32(base) + sr.SymIdx).Name(r)
	case goobj.PkgIdxBuiltin:
		name, _ := goobj.BuiltinName(int(sr.SymIdx))
		return name
	default:
		return fmt.Sprintf("pkg=%d", sr.PkgIdx)
	}
}

func myosImgResolveSymIdx(r *goobj.Reader, sr goobj.SymRef) (int, bool) {
	switch sr.PkgIdx {
	case goobj.PkgIdxSelf:
		return int(sr.SymIdx), true
	case goobj.PkgIdxHashed64:
		return r.NSym() + int(sr.SymIdx), true
	case goobj.PkgIdxHashed:
		return r.NSym() + r.NHashed64def() + int(sr.SymIdx), true
	case goobj.PkgIdxNone:
		base := r.NSym() + r.NHashed64def() + r.NHasheddef()
		return base + int(sr.SymIdx), true
	}
	return 0, false
}

func myosImgRefNameWithRefs(r *goobj.Reader, sr goobj.SymRef, refs map[goobj.SymRef]string) string {
	if name, ok := refs[sr]; ok {
		return name
	}
	return myosImgRefName(r, sr)
}

func myosImgAlignUp(x, a int) int { return (x + a - 1) &^ (a - 1) }

func myosImgPutString(w *bytes.Buffer, s string) {
	_ = binary.Write(w, binary.LittleEndian, uint32(len(s)))
	w.WriteString(s)
}
func myosImgPutRecord(w *bytes.Buffer, tag uint32, payload []byte) {
	_ = binary.Write(w, binary.LittleEndian, tag)
	_ = binary.Write(w, binary.LittleEndian, uint32(len(payload)))
	w.Write(payload)
}

