// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

// Runtime layout mirrors used to construct a module's moduledata. Field order
// and types must match the runtime package for the target Go version.

type PCHeader struct {
	Magic          uint32
	Pad1, Pad2     uint8
	MinLC          uint8
	PtrSize        uint8
	Nfunc          int
	Nfiles         uint
	TextStart      uintptr
	FuncnameOffset uintptr
	CuOffset       uintptr
	FiletabOffset  uintptr
	PctabOffset    uintptr
	PclnOffset     uintptr
}

type Functab struct {
	Entryoff uint32
	Funcoff  uint32
}

type Textsect struct{ Vaddr, End, Baseaddr uintptr }

type BitVector struct {
	N        int32
	ByteData *uint8
}

type Modulehash struct {
	Modulename   string
	Linktimehash string
	Runtimehash  *string
}

type TypeOff int32

type PtabEntry struct {
	Name int32
	Typ  int32
}

type InitTask struct{}
type Itab struct{}
type Type struct{}

type ModuleData struct {
	PCHeader     *PCHeader
	Funcnametab  []byte
	Cutab        []uint32
	Filetab      []byte
	Pctab        []byte
	Pclntable    []byte
	Ftab         []Functab
	Findfunctab  uintptr
	Minpc, Maxpc uintptr

	Text, Etext           uintptr
	Noptrdata, Enoptrdata uintptr
	Data, Edata           uintptr
	Bss, Ebss             uintptr
	Noptrbss, Enoptrbss   uintptr
	Covctrs, Ecovctrs     uintptr
	End, Gcdata, Gcbss    uintptr
	Types, Etypes         uintptr
	Rodata                uintptr
	Gofunc                uintptr
	Epclntab              uintptr

	Textsectmap []Textsect
	Typelinks   []int32
	Itablinks   []*Itab

	Ptab []PtabEntry

	Pluginpath string
	Pkghashes  []Modulehash

	Inittasks []*InitTask

	Modulename   string
	Modulehashes []Modulehash

	Hasmain uint8
	Bad     bool

	Gcdatamask, Gcbssmask BitVector

	Typemap map[TypeOff]*Type
	Next    *ModuleData
}
