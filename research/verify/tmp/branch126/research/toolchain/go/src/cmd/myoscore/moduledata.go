// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"runtime"
	"unsafe"
)

var moduleZeroByte byte

// ModuleDataInput carries the loader-computed addresses and tables needed to
// construct and register a module's runtime moduledata.
type ModuleDataInput struct {
	PclnData     []byte
	FtabData     []Functab
	FindFuncData []byte
	FuncnameOff  int
	CuOff        int
	FiletabOff   int
	PctabOff     int
	PclnOff      int
	GofuncOffset int
	Rodata       uintptr

	Base     uintptr
	DataBase uintptr
	TextSize uintptr
	DataSize uintptr
	Minpc    uintptr
	Maxpc    uintptr

	TypesBase uintptr
	TypesEnd  uintptr
	Typelinks []int32

	CanonicalOffs map[int32]uintptr
	GcDataMask    BitVector
	ItabLinks     []*Itab
	PluginPath    string
	ModuleName    string
}

// BuildModuleData fills md, publishes it to the runtime module chain and
// registers its itab links. The caller must keep md (and the referenced
// pclntab/GC mask/type data) alive after this call.
func BuildModuleData(md *ModuleData, in ModuleDataInput) {
	md.PCHeader = (*PCHeader)(unsafe.Pointer(&in.PclnData[0]))
	md.Funcnametab = in.PclnData[in.FuncnameOff:in.CuOff]
	if len(in.PclnData[in.CuOff:in.FiletabOff]) > 0 {
		cutabBytes := in.PclnData[in.CuOff:in.FiletabOff]
		md.Cutab = unsafe.Slice((*uint32)(unsafe.Pointer(&cutabBytes[0])), len(cutabBytes)/4)
	}
	md.Filetab = in.PclnData[in.FiletabOff:in.PctabOff]
	md.Pctab = in.PclnData[in.PctabOff:in.PclnOff]
	md.Pclntable = in.PclnData[in.PclnOff:]
	md.Ftab = in.FtabData
	md.Findfunctab = uintptr(unsafe.Pointer(&in.FindFuncData[0]))
	md.Minpc = in.Minpc
	md.Maxpc = in.Maxpc
	md.Text = in.Base
	md.Etext = in.Base + in.TextSize
	md.Gofunc = uintptr(unsafe.Pointer(&in.PclnData[in.GofuncOffset]))
	md.Rodata = in.Rodata
	md.Epclntab = uintptr(unsafe.Pointer(&in.PclnData[0])) + uintptr(len(in.PclnData))
	md.Data = in.DataBase
	md.Edata = in.DataBase + in.DataSize
	if in.TypesEnd > in.TypesBase {
		md.Types = in.TypesBase
		md.Etypes = in.TypesEnd
	}
	md.Typelinks = in.Typelinks
	if len(in.CanonicalOffs) > 0 {
		if md.Typemap == nil {
			md.Typemap = make(map[TypeOff]*Type, len(in.CanonicalOffs))
		}
		for off, addr := range in.CanonicalOffs {
			md.Typemap[TypeOff(off)] = (*Type)(unsafe.Pointer(addr))
		}
	}
	md.Gcdatamask = in.GcDataMask
	md.Gcbssmask = BitVector{N: 0, ByteData: &moduleZeroByte}
	md.Itablinks = in.ItabLinks
	md.Pluginpath = in.PluginPath
	md.Modulename = in.ModuleName
	runtime.MyOSRegisterModule(unsafe.Pointer(md))
}
