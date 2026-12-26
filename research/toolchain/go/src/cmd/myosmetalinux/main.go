// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package main

import (
	"bytes"
	"cmd/myoscore"
	"cmd/myosmeta/mod46"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"internal/abi"
	"internal/poll"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

func callAdd(fn uintptr, a, b int) int

var hostSigs map[string]string

func hostManifestPath() string {
	if p := os.Getenv("MYOS_MANIFEST"); p != "" {
		return p
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe + ".myosmanifest"
	}
	return "/init.myosmanifest"
}


func hostAnchor() {}

//go:linkname hostMorestack runtime.morestack_noctxt
func hostMorestack()

//go:linkname hostMakeslice runtime.makeslice
func hostMakeslice(et unsafe.Pointer, length, capacity int) unsafe.Pointer

// hostPanicwrap provides the runtime.panicwrap entry used by module method
// wrappers (value method invoked through a nil pointer). The standard runtime
// symbol is linkname-restricted, so the host loader owns this implementation.
//
//go:noinline
func hostPanicwrap() {
	panic("runtime error: value method called using nil pointer")
}

// hostMemequal0 provides runtime.memequal0 for zero-sized type equality.
//
//go:noinline
func hostMemequal0(a, b unsafe.Pointer) bool { return true }

// hostMemequal provides runtime.memequal for module type equality (arrays,
// structs and other aggregate types).
//
//go:noinline
func hostMemequal(a, b unsafe.Pointer, size uintptr) bool {
	return bytes.Equal(unsafe.Slice((*byte)(a), size), unsafe.Slice((*byte)(b), size))
}

// hostZerobase provides runtime.zerobase for zero-sized objects.
var hostZerobase [8]byte

// hostZeroVal provides runtime.zeroVal for interface zero values.
var hostZeroVal [1024]byte

// hostForceTypeAssert keeps runtime.typeAssert and runtime.panicdottypeI in
// the host binary (module type assertions link against them).
//
//go:noinline
func hostForceTypeAssert() int {
	var x any = hostI
	if i, ok := x.(mod46.I); ok {
		return i.M()
	}
	return 0
}

// hostForceInterfaceSwitch keeps runtime.interfaceSwitch and
// runtime.emptyInterfaceSwitchCache in the host binary.
//
//go:noinline
func hostForceInterfaceSwitch(x any) int {
	switch x.(type) {
	case fmt.Stringer:
		return 1
	case int:
		return 2
	default:
		return 0
	}
}

func tryCallAdd(fn uintptr) (r int, err any) {
	defer func() { err = recover() }()
	r = callAdd(fn, 0, 0)
	return
}

//go:linkname runtimeGetItab runtime.getitab
func runtimeGetItab(inter *abi.InterfaceType, typ *abi.Type, canfail bool) *abi.ITab

type typeAssertionErrorMirror struct {
	iface, concrete, asserted unsafe.Pointer
	missingMethod           string
}

func tryGetItab(inter *abi.InterfaceType, typ *abi.Type) (it *abi.ITab, msg string) {
	defer func() {
		if r := recover(); r != nil {
			v := reflect.ValueOf(r)
			if v.Kind() == reflect.Pointer {
				m := (*typeAssertionErrorMirror)(unsafe.Pointer(v.Pointer()))
				msg = "missingMethod=" + m.missingMethod
			} else {
				msg = fmt.Sprint(r)
			}
		}
	}()
	return runtimeGetItab(inter, typ, false), ""
}

var hostGCBits02 = [8]byte{0x02}
var hostGCBits04 = [8]byte{0x04}
var hostGCBits0f06 = [8]byte{0x0f, 0x06}
var hostI mod46.I = mod46.MakeI()
func forceInterface() int {
	return hostI.M()
}

func forceTypeAssert() int {
	var x any = 42
	return x.(int)
}

func forceGC() {
	runtime.GC()
}

var hostGCBits0f = [8]byte{0x0f}
var hostClosureType = reflect.StructOf([]reflect.StructField{
	{Name: "F", Type: reflect.TypeOf(uintptr(0))},
	{Name: "X0", Type: reflect.TypeOf(make(chan int))},
})

func hostTypePtr(t reflect.Type) uintptr { return myoscore.HostTypePtr(t) }

func hostEqualFunc(t reflect.Type) uintptr {
	at := (*abi.Type)(unsafe.Pointer(hostTypePtr(t)))
	return *(*uintptr)(unsafe.Pointer(&at.Equal))
}
var hostMemequal0Func = hostMemequal0

func hostMemequal0Funcval() uintptr {
	return *(*uintptr)(unsafe.Pointer(&hostMemequal0Func))
}

type hostExport = myoscore.HostExport


func hostExports(syms map[string]uintptr, hostBase uintptr, manifest *myoscore.Manifest) map[string]hostExport {
	manual := map[string]hostExport{
		"runtime.memequal0·f":      {ABI: 0, Addr: hostMemequal0Funcval()},
		"runtime.memequal64·f":     {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf(0))},
		"runtime.interequal·f":     {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf((*any)(nil)).Elem())},
	}
	return myoscore.BuildHostExports(syms, hostBase, manifest, manual)
}

func findELFSymbol(syms []elf.Symbol, name string) *elf.Symbol {
	for i := range syms {
		if syms[i].Name == name {
			return &syms[i]
		}
	}
	return nil
}

func hostSymbols() (map[string]uintptr, uintptr) {
	f, err := elf.Open("/proc/self/exe")
	if err != nil {
		f, err = elf.Open("/init")
	}
	if err != nil {
		panic(err)
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		panic(err)
	}
	anchorSym := findELFSymbol(syms, "main.hostAnchor")
	if anchorSym == nil {
		panic("main.hostAnchor symbol not found")
	}
	anchorAddr := reflect.ValueOf(hostAnchor).Pointer()
	base := anchorAddr - uintptr(anchorSym.Value)
	m := make(map[string]uintptr, len(syms))
	for _, s := range syms {
		if s.Name == "" {
			continue
		}
		if _, ok := m[s.Name]; !ok {
			m[s.Name] = base + uintptr(s.Value)
		}
	}
	return m, base
}

func readELFRange(f *elf.File, start, end uint64) []byte {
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

func loadPcln(path string) ([]byte, int) {
	f, err := elf.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		panic(err)
	}
	pclnSym := findELFSymbol(syms, "runtime.pclntab")
	epclnSym := findELFSymbol(syms, "runtime.epclntab")
	goFuncSym := findELFSymbol(syms, "go:func.*")
	if pclnSym == nil || epclnSym == nil || goFuncSym == nil {
		panic("pclntab symbols not found")
	}
	pclnData := append([]byte(nil), readELFRange(f, pclnSym.Value, epclnSym.Value)...)
	goFuncOffset := int(goFuncSym.Value - pclnSym.Value)
	if goFuncOffset < 0 || goFuncOffset >= len(pclnData) {
		panic("go:func.* outside pclntab")
	}
	return pclnData, goFuncOffset
}

func findFunc(pcln []byte, name string) (funcoff, entryoff, size uint32) {
	return myoscore.FindFunc(pcln, name)
}

func findFuncMaybe(pcln []byte, name string) (funcoff, entryoff, size uint32, ok bool) {
	return myoscore.FindFuncMaybe(pcln, name)
}

type pcHeader = myoscore.PCHeader
type functab = myoscore.Functab
type textsect = myoscore.Textsect
type bitvector = myoscore.BitVector
type modulehash = myoscore.Modulehash
type typeOff = myoscore.TypeOff
type ptabEntry = myoscore.PtabEntry
type initTask = myoscore.InitTask
type itab = myoscore.Itab
type _type = myoscore.Type
type moduledata = myoscore.ModuleData


var (
	gcDummy       byte
	moduleGCMasks [][]byte
	loadedModules []*loadedModule
	unloadTestRef uintptr
	unloadTestClosure func()
	unloadTestSlice []unsafe.Pointer
	imagePath     = "/mod8-meta.myx"
)

func alignUp(x, a int) int { return (x + a - 1) &^ (a - 1) }

func mmapNear(size int, anchor uintptr) ([]byte, error) {
	const mapFixedNoReplace = 0x100000
	for _, delta := range []int64{0x40000000, -0x40000000, 0x20000000, -0x20000000, 0x10000000, -0x10000000} {
		c := int64(anchor) + delta
		if c < 0x10000 || c > 0x7fff00000000 {
			continue
		}
		base := (uintptr(c) + 0xffff) &^ 0xffff
		r, _, errno := syscall.Syscall6(syscall.SYS_MMAP, base, uintptr(size),
			syscall.PROT_READ|syscall.PROT_WRITE|syscall.PROT_EXEC,
			syscall.MAP_PRIVATE|syscall.MAP_ANONYMOUS|mapFixedNoReplace, ^uintptr(0), 0)
		if errno == 0 && r != 0 && r != ^uintptr(0) {
			return unsafe.Slice((*byte)(unsafe.Pointer(r)), size), nil
		}
	}
	return syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE|syscall.PROT_EXEC, syscall.MAP_PRIVATE|syscall.MAP_ANONYMOUS)
}

type imgSection struct{ data []byte }
type imgSymbol struct {
	name             string
	section          uint32
	offset, size     uint64
	kind, abi        uint32
}
type imgImport struct {
	name string
	abi  uint32
	sig  string
}
type imgReloc struct {
	section            uint32
	offset             uint64
	typ                uint32
	symIndex, importIdx uint32
	addend             int64
}
type myImage struct {
	sections    []imgSection
	syms        []imgSymbol
	imports     []imgImport
	relocs      []imgReloc
	sigAware    bool
	target      string
	abi         string
	pclntab     []byte
	gofuncOffset int
	entry       int
	// Go 1.27 contiguous types region metadata (image record 11).
	typeDescLen uint64
	itabOffset  uint64
	itabSize    uint64
}

func buildDataGCMask(img myImage, dataLen int) bitvector {
	syms := make([]myoscore.GCSymbol, len(img.syms))
	for i, s := range img.syms {
		syms[i] = myoscore.GCSymbol{Section: s.section, Offset: s.offset, Size: s.size, Kind: s.kind}
	}
	n, bd, mask := myoscore.BuildDataGCMask(syms, dataLen)
	if mask != nil {
		moduleGCMasks = append(moduleGCMasks, mask)
	}
	return bitvector{N: n, ByteData: bd}
}

func readString(b []byte, off *int) string {
	return myoscore.ReadString(b, off)
}

type imageBuilder struct{ img *myImage }

func (b *imageBuilder) AddSection(data []byte) {
	b.img.sections = append(b.img.sections, imgSection{data: data})
}
func (b *imageBuilder) AddSymbol(name string, section uint32, offset, size uint64, kind, abi uint32) {
	b.img.syms = append(b.img.syms, imgSymbol{name: name, section: section, offset: offset, size: size, kind: kind, abi: abi})
}
func (b *imageBuilder) AddImport(name string, abi uint32) {
	b.img.imports = append(b.img.imports, imgImport{name: name, abi: abi})
}
func (b *imageBuilder) AddImportSig(name, sig string) {
	b.img.sigAware = true
	for i := range b.img.imports {
		if b.img.imports[i].name == name {
			b.img.imports[i].sig = sig
			return
		}
	}
}
func (b *imageBuilder) AddReloc(section uint32, offset uint64, typ uint32, symIndex, importIdx uint32, addend int64) {
	b.img.relocs = append(b.img.relocs, imgReloc{section: section, offset: offset, typ: typ, symIndex: symIndex, importIdx: importIdx, addend: addend})
}
func (b *imageBuilder) SetTarget(target string) { b.img.target = target }
func (b *imageBuilder) SetABI(abi string) { b.img.abi = abi }
func (b *imageBuilder) SetPclntab(data []byte)  { b.img.pclntab = data }
func (b *imageBuilder) SetGofuncOffset(off int) { b.img.gofuncOffset = off }
func (b *imageBuilder) SetEntry(entry int)      { b.img.entry = entry }
func (b *imageBuilder) SetTypesInfo(typeDescLen, itabOffset, itabSize uint64) {
	b.img.typeDescLen = typeDescLen
	b.img.itabOffset = itabOffset
	b.img.itabSize = itabSize
}

func loadImage(path string) myImage {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	var img myImage
	if err := myoscore.ParseImage(b, runtime.GOOS+"/"+runtime.GOARCH, &imageBuilder{img: &img}); err != nil {
		panic(err)
	}
	if img.abi != "" && img.abi != runtime.Version()+"/"+runtime.GOARCH {
		panic("ABI mismatch: image " + img.abi + " host " + runtime.Version() + "/" + runtime.GOARCH)
	}
	return img
}

func forceClosure() int {
	ch := make(chan int, 1)
	go func() { ch <- 42 }()
	return <-ch
}

var forceCh chan int

func forceSend() { forceCh <- 42 }

func forceGoroutine() int {
	forceCh = make(chan int, 1)
	go forceSend()
	return <-forceCh
}

//go:noinline
func forceSelect() int {
	ch1 := make(chan int, 1)
	ch1 <- 1
	ch2 := make(chan int, 1)
	select {
	case v := <-ch1:
		return v
	case v := <-ch2:
		return v
	}
}

//go:noinline
func forceSelectNbrecv() int {
	ch := make(chan int, 1)
	select {
	case <-ch:
		return 1
	default:
		return 0
	}
}

func forceChannel() int {
	ch := make(chan int, 1)
	ch <- 42
	v := <-ch
	close(ch)
	for range ch {
	}
	return v
}

func forceMap() int {
	m := make(map[int]int, 4)
	m[1] = 42
	m[2] = 7
	delete(m, 1)
	sum := 0
	for k, v := range m {
		sum += k + v
	}
	return sum
}

func forceDeferSlow() (r int) {
	for i := 0; i < 2; i++ {
		defer func() { r++ }()
	}
	return r
}

func forceRecover() (r int) {
	defer func() {
		if recover() != nil {
			r = 1
		}
	}()
	panic("force")
}

type harnessEnv struct {
	entryName string
	entryAddr uintptr
	syms      map[string]uintptr
	offsets   map[string]uint64
	gcData    *uint8
}

func (e *harnessEnv) EntryName() string { return e.entryName }
func (e *harnessEnv) EntryAddr() uintptr { return e.entryAddr }
func (e *harnessEnv) Call(fn uintptr, a, b int) int { return callAdd(fn, a, b) }
func (e *harnessEnv) SymAddr(name string) (uintptr, bool) { v, ok := e.syms[name]; return v, ok }
func (e *harnessEnv) SymInt(name string) (int, bool) {
	v, ok := e.syms[name]
	if !ok {
		return 0, false
	}
	return *(*int)(unsafe.Pointer(v)), true
}
func (e *harnessEnv) SymOffset(name string) (uint64, bool) { v, ok := e.offsets[name]; return v, ok }
func (e *harnessEnv) GCDataByte(bit uintptr) (uint8, bool) {
	if e.gcData == nil {
		return 0, false
	}
	return *(*uint8)(unsafe.Add(unsafe.Pointer(e.gcData), bit/8)), true
}
func (e *harnessEnv) UringStats() (bool, uint64, uint64) { return poll.MyOSUringStats() }

type loadedModule struct {
	md           *moduledata
	entryName    string
	entryAddr    uintptr
	syms         map[string]uintptr
	offsets      map[string]uint64
	target       string
	path         string
	pclnData     []byte
	ftabData     []functab
	findFuncData []byte
	mem          []byte
	base         uintptr
	mapSize      uintptr
	mapHandle    uintptr
	scanSkips    []uintptr
}

// ctlHost adapts the loader to the module-management command interpreter.
type ctlHost struct{ exports map[string]hostExport }

var ctlHeld []unsafe.Pointer

func (h ctlHost) Load(path string) (string, uintptr, any, error) {
	lm := loadModule(path, h.exports)
	loadedModules = append(loadedModules, lm)
	return lm.entryName, lm.entryAddr, lm, nil
}
func (ctlHost) Call(addr uintptr, a, b int) int { return callAdd(addr, a, b) }
func (ctlHost) Sym(token any, name string) (uintptr, bool) {
	lm, ok := token.(*loadedModule)
	if !ok {
		return 0, false
	}
	v, ok := lm.syms[name]
	return v, ok
}
func (ctlHost) Unload(token any) error {
	lm, ok := token.(*loadedModule)
	if !ok {
		return fmt.Errorf("bad module token")
	}
	return unloadModule(lm)
}
func (ctlHost) Hold(addr uintptr) { ctlHeld = append(ctlHeld, unsafe.Pointer(addr)) }
func (ctlHost) Drop(addr uintptr) {
	for i, v := range ctlHeld {
		if uintptr(v) == addr {
			copy(ctlHeld[i:], ctlHeld[i+1:])
			ctlHeld[len(ctlHeld)-1] = nil
			ctlHeld = ctlHeld[:len(ctlHeld)-1]
			return
		}
	}
}
func (ctlHost) Out(format string, args ...any) { fmt.Printf(format, args...) }

func main() {
	// Module file I/O calls the host standard library; enable the
	// asynchronous regular-file backend (io_uring / IOCP) for this process.
	poll.MyOSAsyncFiles = true
	if os.Getenv("MYOS_URING_CANCEL_TEST") != "" {
		ok, err := poll.MyOSUringCancelSelfTest()
		if err != nil {
			panic(err)
		}
		if !ok {
			panic("io_uring unavailable for cancel self-test")
		}
		fmt.Println("myos-uring-cancel-ok")
	}
	if os.Getenv("MYOS_URING_READ_CANCEL_TEST") != "" {
		ok, err := poll.MyOSUringReadCancelSelfTest()
		if err != nil {
			panic(err)
		}
		if !ok {
			panic("io_uring unavailable for read cancel self-test")
		}
		fmt.Println("myos-uring-read-cancel-ok")
	}
	if os.Getenv("MYOS_URING_FILE_CANCEL_TEST") != "" {
		ok, err := poll.MyOSUringFileCancelSelfTest()
		if err != nil {
			panic(err)
		}
		if !ok {
			fmt.Println("myos-uring-file-cancel-skip")
		} else {
			fmt.Println("myos-uring-file-cancel-ok")
		}
	}

	if p := os.Getenv("MYOS_IMAGE"); p != "" {
		imagePath = p
	}
	forceInterface()
	hostForceTypeAssert()
	hostForceInterfaceSwitch(hostI)
	forceTypeAssert()
	forceGC()
	forceClosure()
	forceGoroutine()
	forceSelect()
	forceSelectNbrecv()
	forceChannel()
	forceMap()
	forceDeferSlow()
	forceRecover()
	debug.SetGCPercent(1)
	syms, hostBase := hostSymbols()
	manifest, err := myoscore.LoadManifestChecked(hostManifestPath())
	if err != nil {
		panic(err)
	}
	if err := manifest.ValidateHostBuildID(); err != nil {
		panic(err)
	}
	exports := hostExports(syms, hostBase, manifest)
	hostSigs = myoscore.ManifestSigs(manifest)
	if bad := os.Getenv("MYOS_BAD_SIG"); bad != "" {
		if hostSigs == nil {
			hostSigs = map[string]string{}
		}
		hostSigs[bad] = "type:func(myos-invalid-signature)"
	}
	if strings.ToUpper("x") != "X" {
		panic("strings.ToUpper sanity check")
	}
	runtime.MyOSUnloadDebug = os.Getenv("MYOS_UNLOAD_DEBUG") != ""
	if len(os.Args) > 1 && os.Args[1] == "ctl" {
		script := ""
		if len(os.Args) > 2 {
			script = os.Args[2]
		}
		if err := myoscore.RunCtl(ctlHost{exports: exports}, script); err != nil {
			panic(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "live" {
		// Long-running service demo: myosmeta live [interval-ms] [cycles] [pathA] [pathB]
		// cycles=0 (default) runs until Ctrl+C.
		if err := myoscore.RunCtlString(ctlHost{exports: exports}, "live "+strings.Join(os.Args[2:], " ")); err != nil {
			panic(err)
		}
		return
	}
	makeslice := syms["runtime.makeslice"]
	morestack := reflect.ValueOf(hostMorestack).Pointer()
	syms["runtime.morestack_noctxt"] = morestack
	if morestack == 0 {
		panic("host symbols not found")
	}
	paths := []string{imagePath}
	if p := os.Getenv("MYOS_IMAGES"); p != "" {
		paths = strings.Split(p, ",")
	}
	dynamic := os.Getenv("MYOS_DYNAMIC_LOAD") != ""
	limit := len(paths)
	if dynamic {
		limit = 1
	}
	var loaded []*loadedModule
	for i, p := range paths {
		if i >= limit {
			break
		}
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		lm := loadModule(p, exports)
		loaded = append(loaded, lm)
		loadedModules = append(loadedModules, lm)
	}
	if len(loaded) == 0 {
		panic("no image")
	}
	if dynamic && len(loaded) == 1 {
		fmt.Printf("dynamic-gen1=%d\n", callAdd(loaded[0].entryAddr, 0, 0))
	}
	fmt.Printf("linux-host-base=%x makeslice=%x morestack=%x export-makeslice=%x export-morestack=%x target=%q\n", hostBase, makeslice, morestack, exports["runtime.makeslice"].Addr, exports["runtime.morestack_noctxt"].Addr, loaded[0].target)
	if len(loaded) > 1 || (dynamic && len(paths) > 1) {
		if dynamic {
			for _, p := range paths[1:] {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				lm := loadModule(p, exports)
				loaded = append(loaded, lm)
				loadedModules = append(loadedModules, lm)
			}
		}
		fmt.Printf("hot-modules=%d\n", len(loaded))
		if len(loaded) >= 2 {
			for gi := 0; gi < 2; gi++ {
				lm := loaded[gi]
				pkg := lm.entryName[:strings.LastIndex(lm.entryName, ".")+1]
				if t, ok := lm.syms[pkg+"Type"]; ok && t != 0 {
					fmt.Printf("hot-gen%d-type=%d\n", gi+1, callAdd(t, 0, 0))
				}
				if it, ok := lm.syms[pkg+"Itab"]; ok && it != 0 {
					fmt.Printf("hot-gen%d-itab=%d\n", gi+1, callAdd(it, 0, 0))
				}
			}
		}
		mgr := myoscore.NewGenerationManager()
		var gens []*myoscore.Generation
		modsByGen := map[uint64]*loadedModule{}
		for _, lm := range loaded {
			g := mgr.Add(lm.entryName)
			gens = append(gens, g)
			modsByGen[g.ID] = lm
		}
		if err := mgr.Activate(gens[0].ID); err != nil {
			panic(err)
		}
		callCurrent := func() int {
			g, err := mgr.Acquire()
			if err != nil {
				panic(err)
			}
			r := callAdd(modsByGen[g.ID].entryAddr, 0, 0)
			mgr.Release(g)
			return r
		}
		oldGen, err := mgr.Acquire()
		if err != nil {
			panic(err)
		}
		fmt.Printf("hot-gen1=%d\n", callAdd(loaded[0].entryAddr, 0, 0))
		if err := mgr.Switch(gens[1].ID); err != nil {
			panic(err)
		}
		fmt.Printf("hot-gen2=%d\n", callCurrent())
		if err := mgr.Retire(gens[0].ID); err != myoscore.ErrGenBusy {
			panic("expected busy when retiring a generation with an in-flight caller")
		}
		fmt.Println("hot-busy-ok")
		if err := mgr.Rollback(); err != nil {
			panic(err)
		}
		fmt.Printf("hot-rollback=%d\n", callCurrent())
		if err := mgr.Switch(gens[1].ID); err != nil {
			panic(err)
		}
		mgr.Release(oldGen)
		if err := mgr.Drain(gens[0].ID); err != nil {
			panic(err)
		}
		if err := mgr.Retire(gens[0].ID); err != nil {
			panic(err)
		}
		fmt.Println("hot-retire-ok")
		fmt.Printf("hot-gen2-after-retire=%d\n", callCurrent())
		fmt.Println("module-hot-update-ok")
		if os.Getenv("MYOS_ROUTE_TEST") != "" && len(loaded) >= 2 {
			rm := myoscore.NewGenerationManager()
			rg1 := rm.Add(loaded[0].entryName)
			rg2 := rm.Add(loaded[1].entryName)
			routeMods := map[uint64]*loadedModule{rg1.ID: loaded[0], rg2.ID: loaded[1]}
			if err := rm.SetRoute("a", rg1.ID); err != nil {
				panic(err)
			}
			if err := rm.SetRoute("b", rg2.ID); err != nil {
				panic(err)
			}
			callRoute := func(route string) int {
				g, err := rm.AcquireRoute(route)
				if err != nil {
					panic(err)
				}
				r := callAdd(routeMods[g.ID].entryAddr, 0, 0)
				rm.Release(g)
				return r
			}
			if callRoute("a") != 1 || callRoute("b") != 2 {
				panic("route initial target mismatch")
			}
			if err := rm.SwitchRoute("a", rg2.ID); err != nil {
				panic(err)
			}
			if callRoute("a") != 2 || callRoute("b") != 2 {
				panic("route switch target mismatch")
			}
			if err := rm.RollbackRoute("a"); err != nil {
				panic(err)
			}
			if callRoute("a") != 1 {
				panic("route rollback target mismatch")
			}
			if err := rm.SwitchRoute("b", rg1.ID); err != nil {
				panic(err)
			}
			if callRoute("a") != 1 || callRoute("b") != 1 {
				panic("route b switch target mismatch")
			}
			if err := rm.Drain(rg2.ID); err != nil {
				panic(err)
			}
			if err := rm.Retire(rg2.ID); err != nil {
				panic(err)
			}
			fmt.Println("module-route-table-ok")
		}
		if os.Getenv("MYOS_UNLOAD_TEST") != "" {
			lm1 := loaded[0]
			delete(modsByGen, gens[0].ID)
			loaded[0] = nil
			if err := unloadModule(lm1); err != nil {
				panic(err)
			}
			fmt.Println("module-physical-unload-ok")
			if callCurrent() != 2 {
				panic("post-unload generation call failed")
			}
			fmt.Println("hot-gen2-after-unload=2")
		}
		if os.Getenv("MYOS_TEST") != "" {
			return
		}
		syscall.Sync()
		if err := syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF); err != nil {
			fmt.Printf("linux-reboot-error: %v\n", err)
		}
		for {
			runtime.Gosched()
		}
	}
	lm := loaded[0]
	myoscore.RunTests(&harnessEnv{
		entryName: lm.entryName,
		entryAddr: lm.entryAddr,
		syms:      lm.syms,
		offsets:   lm.offsets,
		gcData:    lm.md.Gcdatamask.ByteData,
	})
	if os.Getenv("MYOS_BENCH") != "" {
		myoscore.RunBench(lm.entryName, lm.entryAddr, callAdd)
	}
	fmt.Println("meta-image-linux-ok")
	if os.Getenv("MYOS_UNLOAD_TYPED_TEST") != "" {
		if err := unloadModule(lm); err != nil {
			panic(err)
		}
		fmt.Println("module-typed-unload-ok")
		return
	}
	if os.Getenv("MYOS_UNLOAD_REFUSE_TEST") != "" {
		entry := lm.entryAddr
		unloadTestSlice = []unsafe.Pointer{unsafe.Pointer(entry)}
		err := unloadModule(lm)
		unloadTestSlice = nil
		if err == nil || !strings.Contains(err.Error(), "references") {
			panic("unload with hidden heap reference must be refused")
		}
		if callAdd(entry, 0, 0) != 1 {
			panic("mod79a unusable after refused unload")
		}
		fmt.Println("module-unload-refused-ok")
		return
	}
	if os.Getenv("MYOS_TEST") != "" {
		return
	}
	syscall.Sync()
	if err := syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF); err != nil {
		fmt.Printf("linux-reboot-error: %v\n", err)
	}
	for {
		runtime.Gosched()
	}
}

func loadModule(path string, exports map[string]hostExport) *loadedModule {
	img := loadImage(path)
	if b, err := os.ReadFile(path); err == nil {
		fmt.Printf("image-sha256=%x\n", sha256.Sum256(b))
	}
	md := &moduledata{}
	var pclnData []byte
	var ftabData []functab
	var findFuncData []byte
	if len(img.sections) < 2 || len(img.syms) == 0 {
		panic("image sections/symbols missing")
	}
	text := img.sections[0].data
	data := img.sections[1].data
	var rodata []byte
	if len(img.sections) >= 3 {
		rodata = img.sections[2].data
	}
	textSize := alignUp(len(text), 16)
	dataSize := alignUp(len(data), 16)
	total := textSize + dataSize + len(rodata) + 4096
	mem, err := mmapNear(total, hostTypePtr(reflect.TypeOf(func() int { return 0 })))
	if err != nil {
		panic(err)
	}
	base := uintptr(unsafe.Pointer(&mem[0]))
	dataBase := base + uintptr(textSize)
	rodataBase := uintptr(0)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(base)), len(text)), text)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(dataBase)), len(data)), data)
	if len(rodata) > 0 {
		rodataBase = dataBase + uintptr(dataSize)
		copy(unsafe.Slice((*byte)(unsafe.Pointer(rodataBase)), len(rodata)), rodata)
	}
	symAddr := make([]uintptr, len(img.syms))
	for i, s := range img.syms {
		switch s.section {
		case 0:
			symAddr[i] = base + uintptr(s.offset)
		case 1:
			symAddr[i] = dataBase + uintptr(s.offset)
		}
	}
	entryAddr := symAddr[img.entry]
	entryName := img.syms[img.entry].name
	entrySize := img.syms[img.entry].size
	pclnData = append([]byte(nil), img.pclntab...)
	funcnameOff := int(binary.LittleEndian.Uint64(pclnData[32:]))
	cuOff := int(binary.LittleEndian.Uint64(pclnData[40:]))
	filetabOff := int(binary.LittleEndian.Uint64(pclnData[48:]))
	pctabOff := int(binary.LittleEndian.Uint64(pclnData[56:]))
	pclnOff := int(binary.LittleEndian.Uint64(pclnData[64:]))
	_, _, entrySizePcln := findFunc(pclnData, entryName)
	fmt.Printf("entry name=%q size=%d text=%d data=%d gofuncOff=%x\n", entryName, entrySizePcln, len(text), len(data), img.gofuncOffset)
	if uint64(entrySizePcln) < entrySize {
		panic("function size too small")
	}
	type fnInfo struct {
		name    string
		offset  uint32
		funcoff uint32
		size    uint32
	}
	var funcs []fnInfo
	maxEnd := uint32(0)
	for _, s := range img.syms {
		if s.section != 0 {
			continue
		}
		fc, _, sz, ok := findFuncMaybe(pclnData, s.name)
		if !ok {
			continue
		}
		if sz < uint32(s.size) {
			panic("function size too small: " + s.name)
		}
		off := uint32(s.offset)
		binary.LittleEndian.PutUint32(pclnData[pclnOff+int(fc):], off)
		funcs = append(funcs, fnInfo{name: s.name, offset: off, funcoff: fc, size: sz})
		if off+sz > maxEnd {
			maxEnd = off + sz
		}
	}
	if len(funcs) == 0 {
		panic("no functions in image")
	}
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].offset < funcs[j].offset })
	ftabData = make([]functab, 0, len(funcs)+1)
	for _, f := range funcs {
		ftabData = append(ftabData, functab{Entryoff: f.offset, Funcoff: f.funcoff})
	}
	ftabData = append(ftabData, functab{Entryoff: maxEnd, Funcoff: 0})
	binary.LittleEndian.PutUint64(pclnData[8:], uint64(len(funcs)))
	findFuncData = make([]byte, 20)
	nextTypeSlot := base + uintptr(textSize) + uintptr(len(data))
	nextTypeSlot = base + uintptr(alignUp(int(nextTypeSlot-base), 8))
	nextTramp := base + uintptr(textSize) + uintptr(len(data)) + 256
	nextTramp = base + uintptr(alignUp(int(nextTramp-base), 16))
	// R_ADDROFF is section-relative in the Go linker (target offset within the
	// types section), and the runtime resolves NameOff/TypeOff as md.Types+off.
	// Compute the module types base before relocations so type descriptors encode
	// offsets the runtime can resolve.
	typeMin := uint64(^uint64(0))
	typeMax := uint64(0)
	for _, s := range img.syms {
		if s.section == 1 && s.kind == 3 && s.size > 0 {
			if uint64(s.offset) < typeMin {
				typeMin = uint64(s.offset)
			}
			if uint64(s.offset+s.size) > typeMax {
				typeMax = uint64(s.offset + s.size)
			}
		}
	}
	typesBase := dataBase
	if typeMax > typeMin {
		typesBase = dataBase + uintptr(typeMin)
	}
	typesLimit := typesBase + uintptr(typeMax-typeMin)
	var typelinks []int32
	for _, s := range img.syms {
		if s.section == 1 && s.kind == 3 && s.size > 0 && strings.HasPrefix(s.name, "type:") && !strings.HasPrefix(s.name, "type:.") {
			typelinks = append(typelinks, int32(uint64(s.offset)-typeMin))
		}
	}
	state := &myoscore.RelocState{
		Base: base, DataBase: dataBase,
		TextSize: uintptr(textSize), DataSize: uintptr(len(data)),
		SymAddr: symAddr,
		Exports: exports,
		HostSigs: hostSigs, SigAware: img.sigAware,
		TypesBase: typesBase, TypesLimit: typesLimit,
		NextTypeSlot: nextTypeSlot, NextTramp: nextTramp,
	}
	state.Syms = make([]myoscore.RelocSymbol, len(img.syms))
	for i, s := range img.syms {
		state.Syms[i] = myoscore.RelocSymbol{Name: s.name, Section: s.section, Offset: s.offset, Size: s.size, Kind: s.kind, ABI: s.abi}
	}
	state.Imports = make([]myoscore.RelocImport, len(img.imports))
	for i, imp := range img.imports {
		state.Imports[i] = myoscore.RelocImport{Name: imp.name, ABI: imp.abi, Sig: imp.sig}
	}
	state.Relocs = make([]myoscore.Reloc, len(img.relocs))
	for i, r := range img.relocs {
		state.Relocs[i] = myoscore.Reloc{Section: r.section, Offset: r.offset, Typ: r.typ, SymIndex: r.symIndex, ImportIdx: r.importIdx, Addend: r.addend}
	}
	myoscore.Relocate(state)
	canonicalOffs := state.CanonicalOffs
	modName := entryName[:strings.LastIndex(entryName, ".")]
	pluginPath := "myos/module/linux" + strings.TrimPrefix(modName, "myos/")
	var moduleItabLinks []*itab
	for i, s := range img.syms {
		if s.section == 1 && strings.HasPrefix(s.name, "go:itab.") {
			moduleItabLinks = append(moduleItabLinks, (*itab)(unsafe.Pointer(symAddr[i])))
		}
	}
	myoscore.BuildModuleData(md, myoscore.ModuleDataInput{
		PclnData: pclnData, FtabData: ftabData, FindFuncData: findFuncData,
		FuncnameOff: funcnameOff, CuOff: cuOff, FiletabOff: filetabOff, PctabOff: pctabOff, PclnOff: pclnOff,
		GofuncOffset: img.gofuncOffset,
		Rodata:       rodataBase,
		Base: base, DataBase: dataBase, TextSize: uintptr(textSize), DataSize: uintptr(len(data)),
		Minpc: base + uintptr(funcs[0].offset), Maxpc: base + uintptr(maxEnd),
		TypesBase: typesBase, TypesEnd: typesLimit, Typelinks: typelinks,
		TypeDescLen: uintptr(img.typeDescLen), ItabOffset: uintptr(img.itabOffset), ItabSize: uintptr(img.itabSize),
		CanonicalOffs: canonicalOffs, GcDataMask: buildDataGCMask(img, len(data)),
		ItabLinks: moduleItabLinks, PluginPath: pluginPath, ModuleName: modName,
	})
	myoscore.PatchCanonicalTypeRefs(state, unsafe.Pointer(md), typeMin)
	myoscore.PatchCanonicalItabRefs(state, unsafe.Pointer(md))
	// Run every module package init task in dependency order before the entry point.
	{
		initSyms := make([]myoscore.InitSymbol, len(img.syms))
		for i, s := range img.syms {
			initSyms[i] = myoscore.InitSymbol{Name: s.name, Section: s.section, Offset: s.offset, Size: s.size}
		}
		initRelocs := make([]myoscore.InitReloc, len(img.relocs))
		for i, r := range img.relocs {
			initRelocs[i] = myoscore.InitReloc{Section: r.section, Offset: r.offset, Typ: r.typ, SymIndex: r.symIndex}
		}
		total := 0
		for _, ti := range myoscore.InitTaskOrder(initSyms, initRelocs) {
			p := unsafe.Pointer(symAddr[ti])
			nfns := *(*uint32)(unsafe.Add(p, 4))
			if nfns == 0 {
				continue
			}
			runtime.MyOSRunInitTask(p)
			total += int(nfns)
		}
		if total > 0 {
			fmt.Printf("module-init-task=%d\n", total)
		}
	}
	symByName := make(map[string]uintptr, len(img.syms))
	symOffsets := make(map[string]uint64, len(img.syms))
	for i, s := range img.syms {
		if _, ok := symByName[s.name]; !ok {
			symByName[s.name] = symAddr[i]
			symOffsets[s.name] = s.offset
		}
	}
	var scanSkips []uintptr
	addBacking := func(ptr unsafe.Pointer, n int, elem uintptr) {
		if n > 0 && ptr != nil {
			lo := uintptr(ptr)
			scanSkips = append(scanSkips, lo, lo+uintptr(n)*elem)
		}
	}
	if len(img.syms) > 0 {
		addBacking(unsafe.Pointer(&img.syms[0]), cap(img.syms), unsafe.Sizeof(img.syms[0]))
	}
	if len(img.relocs) > 0 {
		addBacking(unsafe.Pointer(&img.relocs[0]), cap(img.relocs), unsafe.Sizeof(img.relocs[0]))
	}
	if len(img.imports) > 0 {
		addBacking(unsafe.Pointer(&img.imports[0]), cap(img.imports), unsafe.Sizeof(img.imports[0]))
	}
	if len(img.sections) > 0 {
		addBacking(unsafe.Pointer(&img.sections[0]), cap(img.sections), unsafe.Sizeof(img.sections[0]))
	}
	if len(symAddr) > 0 {
		addBacking(unsafe.Pointer(&symAddr[0]), cap(symAddr), unsafe.Sizeof(symAddr[0]))
	}
	if state != nil {
		addBacking(unsafe.Pointer(state), 1, unsafe.Sizeof(*state))
	}
	if len(moduleItabLinks) > 0 {
		addBacking(unsafe.Pointer(&moduleItabLinks[0]), cap(moduleItabLinks), unsafe.Sizeof(moduleItabLinks[0]))
	}
	lm := &loadedModule{
		md:           md,
		entryName:    entryName,
		entryAddr:    entryAddr,
		syms:         symByName,
		offsets:      symOffsets,
		target:       img.target,
		path:         path,
		pclnData:     pclnData,
		ftabData:     ftabData,
		findFuncData: findFuncData,
		mem:          mem,
		base:         base,
		mapSize:      uintptr(total),
	}
	// Scrub module addresses from loader buffers that become garbage once
	// loadModule returns. Their heap slots are reused for later allocations,
	// and a stale module address in a reused object's padding would make the
	// conservative unload heap scan refuse a clean module.
	for i := range symAddr {
		symAddr[i] = 0
	}
	for i := range moduleItabLinks {
		moduleItabLinks[i] = nil
	}
	if state != nil {
		state.Base = 0
		state.DataBase = 0
		state.TypesBase = 0
		state.TypesLimit = 0
		state.NextTypeSlot = 0
		state.NextTramp = 0
		state.SymAddr = nil
		clear(state.Tramps)
		clear(state.TypeSlots)
		clear(state.CanonicalOffs)
	}
	return lm
}

func rebuildSymTables(path string, base uintptr) (map[string]uintptr, map[string]uint64) {
	img := loadImage(path)
	textSize := uintptr(alignUp(len(img.sections[0].data), 16))
	dataBase := base + uintptr(textSize)
	syms := make(map[string]uintptr, len(img.syms))
	offs := make(map[string]uint64, len(img.syms))
	for _, s := range img.syms {
		if _, ok := syms[s.name]; ok {
			continue
		}
		switch s.section {
		case 0:
			syms[s.name] = base + uintptr(s.offset)
		case 1:
			syms[s.name] = dataBase + uintptr(s.offset)
		}
		offs[s.name] = s.offset
	}
	return syms, offs
}

func unloadModule(lm *loadedModule) error {
	if lm == nil || lm.md == nil {
		return fmt.Errorf("nil module")
	}
	md := lm.md
	json.MyOSPurgeModuleCaches(md.Types, md.Etypes)
	jsonv2.MyOSPurgeModuleCaches(md.Types, md.Etypes)
	reflect.MyOSPurgeModuleCaches(md.Types, md.Etypes)
	base := lm.base
	size := lm.mapSize
	entryAddr := lm.entryAddr
	path := lm.path
	tok := runtime.MyOSPrepareModuleUnload(unsafe.Pointer(md))
	skips := append([]uintptr(nil), lm.scanSkips...)
	if lo, hi := myoscore.ModuleItabLinkRange(lm.md); hi > lo {
		skips = append(skips, lo, hi)
	}
	addSkipBytes := func(b []byte) {
		if len(b) > 0 {
			lo := uintptr(unsafe.Pointer(&b[0]))
			skips = append(skips, lo, lo+uintptr(cap(b)))
		}
	}
	addSkipBytes(lm.pclnData)
	addSkipBytes(lm.findFuncData)
	if len(lm.ftabData) > 0 {
		lo := uintptr(unsafe.Pointer(&lm.ftabData[0]))
		skips = append(skips, lo, lo+uintptr(cap(lm.ftabData))*unsafe.Sizeof(lm.ftabData[0]))
	}
	// Drop loader-held references before scanning the host heap, but keep lm
	// in loadedModules: the GC must keep the module's moduledata alive while
	// the runtime chain is unlinked (firstmoduledata.next is not a reliable GC
	// root across the unlink/relink window).
	lm.md = nil
	lm.entryAddr = 0
	lm.base = 0
	lm.mapSize = 0
	lm.syms = nil
	lm.offsets = nil
	lm.pclnData = nil
	lm.ftabData = nil
	lm.findFuncData = nil
	lm.mem = nil
	runtime.GC()
	runtime.GC()
	debug.FreeOSMemory()
	if runtime.MyOSModuleInUse(unsafe.Pointer(md), base, size, skips) {
		runtime.MyOSRestoreModuleUnload(tok)
		lm.md = md
		lm.entryAddr = entryAddr
		lm.base = base
		lm.mapSize = size
		lm.syms, lm.offsets = rebuildSymTables(path, base)
		return fmt.Errorf("module still has references (goroutine, heap, or globals)")
	}
	for i, x := range loadedModules {
		if x == lm {
			copy(loadedModules[i:], loadedModules[i+1:])
			loadedModules[len(loadedModules)-1] = nil
			loadedModules = loadedModules[:len(loadedModules)-1]
			break
		}
	}
	runtime.MyOSUnregisterModule(unsafe.Pointer(md))
	runtime.MyOSDiscardModuleUnload(tok)
	if base != 0 && size != 0 {
		_, _, errno := syscall.Syscall(syscall.SYS_MUNMAP, base, uintptr(alignUp(int(size), 4096)), 0)
		if errno != 0 {
			return errno
		}
	}
	return nil
}
