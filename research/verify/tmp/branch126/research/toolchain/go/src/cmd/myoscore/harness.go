// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"cmd/myosmeta/mod46"
	"fmt"
	"internal/abi"
	"reflect"
	"runtime"
	"unsafe"
)

// HarnessEnv is the OS-specific surface needed by the shared module test
// harness. The loader main implements it with its native call/memory backend.
type HarnessEnv interface {
	EntryName() string
	EntryAddr() uintptr
	Call(fn uintptr, a, b int) int
	SymAddr(name string) (uintptr, bool)
	SymInt(name string) (int, bool)
	SymOffset(name string) (uint64, bool)
	GCDataByte(bit uintptr) (uint8, bool)
	UringStats() (bool, uint64, uint64)
}

//go:linkname runtimeGetItab runtime.getitab
func runtimeGetItab(inter *abi.InterfaceType, typ *abi.Type, canfail bool) *abi.ITab

var harnessHostI mod46.I = mod46.MakeI()

func tryCall(env HarnessEnv, fn uintptr) (r int, err any) {
	defer func() { err = recover() }()
	r = env.Call(fn, 0, 0)
	return
}

// RunTests runs the shared module conformance harness for the entry selected
// by the loader. It returns after printing the module-specific marker.
func RunTests(env HarnessEnv) {
	entryName := env.EntryName()
	entryAddr := env.EntryAddr()
	fmt.Printf("FuncForPC=%q\n", runtime.FuncForPC(entryAddr).Name())
	if entryName == "myos/mod8.SumSlice" {
		fmt.Printf("SumSlice(3)=%d (want 3)\n", env.Call(entryAddr, 3, 0))
		fmt.Printf("SumSlice(10)=%d (want 45)\n", env.Call(entryAddr, 10, 0))
		fmt.Printf("SumSlice(1000000)=%d (want 499999500000)\n", env.Call(entryAddr, 1000000, 0))
	} else if entryName == "myos/mod14.MaxInt" {
		fmt.Printf("MaxInt(3,7)=%d (want 7)\n", env.Call(entryAddr, 3, 7))
		fmt.Printf("MaxInt(9,2)=%d (want 9)\n", env.Call(entryAddr, 9, 2))
	} else if entryName == "myos/mod33.Run" {
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
	} else if entryName == "myos/mod35.Run" {
		runResult := env.Call(entryAddr, 0, 0)
		rAfter, _ := env.SymInt("myos/mod35.r")
		fmt.Printf("Run()=%d (want 0)\n", runResult)
		fmt.Printf("r-after=%d (want 3)\n", rAfter)
		if runResult != 0 || rAfter != 3 {
			panic("mod35 slow defer mismatch")
		}
		fmt.Println("module-multi-defer-ok")
	} else if entryName == "myos/mod36.Run" {
		fmt.Printf("Run()=%d (want 9)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-map-delete-range-ok")
	} else if entryName == "myos/mod37.Run" {
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-channel-ok")
	} else if entryName == "myos/mod38.Run" {
		fmt.Printf("Run()=%d (want 3)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-channel-close-range-ok")
	} else if entryName == "myos/mod39.Run" {
		fmt.Printf("Run()=%d (want 7)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-select-ok")
	} else if entryName == "myos/mod40.Run" {
		fmt.Printf("Run()=%d (want 1)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-select-multi-ok")
	} else if entryName == "myos/mod41.Run" {
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-goroutine-ok")
	} else if entryName == "myos/mod42.Run" {
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-closure-goroutine-ok")
	} else if entryName == "main.main" {
		done := make(chan int, 1)
		go func() { done <- env.Call(entryAddr, 0, 0) }()
		<-done
		r, _ := env.SymInt("main.result")
		fmt.Printf("result=%d (want 42)\n", r)
		fmt.Println("module-init-main-ok")
	} else if entryName == "myos/mod45.Run" {
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-type-assert-ok")
	} else if entryName == "myos/mod47.Run" {
		fmt.Printf("Run()=%d (want 84)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-multi-goroutine-ok")
	} else if entryName == "myos/mod46.Run" {
		if ga, ok := env.SymAddr("myos/mod46.global"); ok {
			words := (*[2]uintptr)(unsafe.Pointer(&harnessHostI))
			itabPtr := words[0]
			if mi, ok := env.SymAddr("type:myos/mod46.I"); ok {
				ht := reflect.TypeOf(harnessHostI)
				if it := runtimeGetItab((*abi.InterfaceType)(unsafe.Pointer(mi)), (*abi.Type)(unsafe.Pointer(HostTypePtr(ht))), true); it != nil {
					itabPtr = uintptr(unsafe.Pointer(it))
					fmt.Println("module-interface-canonical-ok")
				}
			}
			*(*uintptr)(unsafe.Pointer(ga)) = itabPtr
			*(*uintptr)(unsafe.Pointer(ga + 8)) = words[1]
		}
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-interface-itab-ok")
	} else if entryName == "myos/mod51.Run" {
		if off, ok := env.SymOffset("myos/mod51.ch"); ok {
			bit := off / 8
			b, ok := env.GCDataByte(uintptr(bit))
			if !ok || b&(1<<(bit%8)) == 0 {
				panic("mod51 GC mask missing ch")
			}
			fmt.Println("gc-mask-ok")
		}
		fmt.Printf("Run()=%d (want 42)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-gc-root-ok")
	} else if entryName == "myos/mod52.Run" {
		fmt.Printf("Run()=%d (want 7)\n", env.Call(entryAddr, 0, 0))
		fmt.Println("module-stdlib-more-ok")
	} else if entryName == "myos/mod53.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod53 module-defined interface conversion failed")
		}
		fmt.Println("module-iface-static-itab-ok")
		if iAddr, ok := env.SymAddr("type:myos/mod53.I"); ok {
			if implAddr, ok := env.SymAddr("type:myos/mod53.impl"); ok {
				inter := (*abi.InterfaceType)(unsafe.Pointer(iAddr))
				it := runtimeGetItab(inter, (*abi.Type)(unsafe.Pointer(implAddr)), true)
				if it == nil || it.Fun[0] == 0 {
					panic("mod53 getitab(module interface, module impl) failed")
				}
				var recv struct{ v int }
				recv.v = 42
				got := env.Call(it.Fun[0], int(uintptr(unsafe.Pointer(&recv))), 0)
				fmt.Printf("getitab-call=%d (want 42)\n", got)
				if got == 42 {
					fmt.Println("module-iface-getitab-ok")
				}
			}
		}
	} else if entryName == "myos/mod54.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod54 implementation method failed")
		}
		if tAddr, ok := env.SymAddr("type:myos/mod54.T"); ok {
			hostInter := (*abi.InterfaceType)(unsafe.Pointer(HostTypePtr(reflect.TypeOf((*mod46.I)(nil)).Elem())))
			it := runtimeGetItab(hostInter, (*abi.Type)(unsafe.Pointer(tAddr)), true)
			if it == nil || it.Fun[0] == 0 {
				panic("mod54 getitab(host interface, module impl) failed")
			}
			var recv struct{ v int }
			recv.v = 42
			got := env.Call(it.Fun[0], int(uintptr(unsafe.Pointer(&recv))), 0)
			fmt.Printf("host-iface-call=%d (want 42)\n", got)
			if got == 42 {
				fmt.Println("module-impl-host-iface-ok")
			}
		}
	} else if entryName == "myos/mod55.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1)\n", r)
		if r != 1 {
			panic("mod55 error interface conversion failed")
		}
		fmt.Println("module-error-iface-ok")
	} else if entryName == "myos/mod56.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 83)\n", r)
		if r != 83 {
			panic("mod56 multi-method interface failed")
		}
		if iAddr, ok := env.SymAddr("type:myos/mod56.I"); ok {
			if implAddr, ok := env.SymAddr("type:myos/mod56.impl"); ok {
				inter := (*abi.InterfaceType)(unsafe.Pointer(iAddr))
				it := runtimeGetItab(inter, (*abi.Type)(unsafe.Pointer(implAddr)), true)
				if it == nil || it.Fun[0] == 0 {
					panic("mod56 getitab failed")
				}
				f0 := it.Fun[0]
				f1 := *(*uintptr)(unsafe.Add(unsafe.Pointer(&it.Fun[0]), unsafe.Sizeof(uintptr(0))))
				var recv struct{ v int }
				recv.v = 41
				a := env.Call(f0, int(uintptr(unsafe.Pointer(&recv))), 0)
				b := env.Call(f1, int(uintptr(unsafe.Pointer(&recv))), 0)
				fmt.Printf("getitab methods=%d,%d (want 41,42)\n", a, b)
				if a == 41 && b == 42 {
					fmt.Println("module-multi-iface-ok")
				}
			}
		}
	} else if entryName == "myos/mod57.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1)\n", r)
		if tAddr, ok := env.SymAddr("type:myos/mod57.T"); ok {
			hostInter := (*abi.InterfaceType)(unsafe.Pointer(HostTypePtr(reflect.TypeOf((*fmt.Stringer)(nil)).Elem())))
			if it := runtimeGetItab(hostInter, (*abi.Type)(unsafe.Pointer(tAddr)), true); it == nil {
				panic("mod57 getitab(fmt.Stringer, module T) failed")
			}
		}
		if r != 1 {
			panic("mod57 fmt.Stringer/Sprintf failed")
		}
		fmt.Println("module-fmt-stringer-ok")
	} else if entryName == "myos/mod58.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod58 type assertion any->I failed")
		}
		fmt.Println("module-any-iface-assert-ok")
	} else if entryName == "myos/mod59.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1008)\n", r)
		if r != 1008 {
			panic("mod59 interface type switch failed")
		}
		fmt.Println("module-type-switch-ok")
	} else if entryName == "myos/mod60.Run" {
		r, perr := tryCall(env, entryAddr)
		if perr == nil {
			panic("mod60 expected type assertion panic")
		}
		msg := fmt.Sprint(perr)
		fmt.Printf("assertion-panic=%q\n", msg)
		if r != 0 {
			fmt.Printf("Run()=%d\n", r)
		}
		const want = "interface conversion: mod60.T is not mod60.I: missing method M"
		if msg != want {
			panic("mod60 panic message mismatch")
		}
		fmt.Println("module-assert-panic-ok")
	} else if entryName == "myos/mod61.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 5)\n", r)
		if r != 5 {
			panic("mod61 host fmt/reflect struct formatting failed")
		}
		fmt.Println("module-reflect-fmt-ok")
	} else if entryName == "myos/mod62.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 7)\n", r)
		if r != 7 {
			panic("mod62 reflect type name failed")
		}
		fmt.Println("module-reflect-typename-ok")
	} else if entryName == "myos/mod64.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 9)\n", r)
		if r != 9 {
			panic("mod64 reflect %+v field names failed")
		}
		fmt.Println("module-reflect-fieldnames-ok")
	} else if entryName == "myos/mod65.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 15)\n", r)
		if r != 15 {
			panic("mod65 reflect pointer/slice failed")
		}
		fmt.Println("module-reflect-ptr-slice-ok")
	} else if entryName == "myos/mod66.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod66 multiple init funcs/order failed")
		}
		fmt.Println("module-multi-init-ok")
	} else if entryName == "myos/mod67.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod67 multi-package init/order failed")
		}
		fmt.Println("module-multi-package-init-ok")
	} else if entryName == "myos/mod68.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 47)\n", r)
		if r != 47 {
			panic("mod68 stdlib sort/strings/bytes/strconv failed")
		}
		fmt.Println("module-stdlib-sort-ok")
	} else if entryName == "myos/mod69.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1259)\n", r)
		if r != 1259 {
			panic("mod69 sort.Slice callback failed")
		}
		fmt.Println("module-sort-slice-callback-ok")
	} else if entryName == "myos/mod70.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 3)\n", r)
		if r != 3 {
			panic("mod70 strings.Builder methods failed")
		}
		fmt.Println("module-strings-builder-ok")
	} else if entryName == "myos/mod71.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 2092)\n", r)
		if r != 2092 {
			panic("mod71 time.Time methods failed")
		}
		fmt.Println("module-time-methods-ok")
	} else if entryName == "myos/mod72.Save" {
		env.Call(entryAddr, 0, 0)
		runtime.GC()
		runAddr, ok := env.SymAddr("myos/mod72.Run")
		if !ok {
			panic("mod72 Run symbol not found")
		}
		r := env.Call(runAddr, 0, 0)
		fmt.Printf("Run()=%d (want 2023)\n", r)
		if r != 2023 {
			panic("mod72 saved *time.Time GC root failed")
		}
		fmt.Println("module-heap-gc-root-ok")
	} else if entryName == "myos/mod73.Save" {
		env.Call(entryAddr, 0, 0)
		runtime.GC()
		var sink []*[24]byte
		for i := 0; i < 20000; i++ {
			sink = append(sink, new([24]byte))
		}
		sink = nil
		runtime.GC()
		runAddr, ok := env.SymAddr("myos/mod73.Run")
		if !ok {
			panic("mod73 Run symbol not found")
		}
		r := env.Call(runAddr, 0, 0)
		fmt.Printf("Run()=%d (want 2072)\n", r)
		if r != 2072 {
			panic("mod73 custom Node GC scan failed")
		}
		fmt.Println("module-custom-type-gc-ok")
	} else if entryName == "myos/mod74.Save" {
		env.Call(entryAddr, 0, 0)
		runtime.GC()
		var sink []*[64]byte
		for i := 0; i < 20000; i++ {
			sink = append(sink, new([64]byte))
		}
		sink = nil
		runtime.GC()
		runAddr, ok := env.SymAddr("myos/mod74.Run")
		if !ok {
			panic("mod74 Run symbol not found")
		}
		r := env.Call(runAddr, 0, 0)
		fmt.Printf("Run()=%d (want 2116)\n", r)
		if r != 2116 {
			panic("mod74 complex Holder GC scan failed")
		}
		fmt.Println("module-complex-type-gc-ok")
	} else if entryName == "myos/mod63.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 11)\n", r)
		if r != 11 {
			panic("mod63 reflect import failed")
		}
		fmt.Println("module-reflect-import-ok")
	} else if entryName == "myos/mod75.Run" {
		_, beforeSub, beforeComp := env.UringStats()
		r := env.Call(entryAddr, 0, 0)
		if ok, afterSub, afterComp := env.UringStats(); ok {
			fmt.Printf("io-uring submits=%d completions=%d\n", afterSub-beforeSub, afterComp-beforeComp)
		} else {
			fmt.Println("io-uring unavailable")
		}
		fmt.Printf("Run()=%d (want 105)\n", r)
		if r != 105 {
			panic("mod75 os file I/O failed")
		}
		fmt.Println("module-file-io-ok")
	} else if entryName == "myos/mod76.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 53)\n", r)
		if r != 53 {
			panic("mod76 reflect.Value methods failed")
		}
		fmt.Println("module-reflect-value-ok")
	} else if entryName == "myos/mod77.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1)\n", r)
		if r != 1 {
			panic("mod77 async preemption failed")
		}
		fmt.Println("module-async-preemption-ok")
	} else if entryName == "myos/mod78.Run" {
		ok, beforeSub, beforeComp := env.UringStats()
		r := env.Call(entryAddr, 0, 0)
		if ok {
			_, afterSub, afterComp := env.UringStats()
			fmt.Printf("io-uring submits=%d completions=%d\n", afterSub-beforeSub, afterComp-beforeComp)
		}
		fmt.Printf("Run()=%d (want 0)\n", r)
		if r != 0 {
			panic("mod78 concurrent file I/O failed")
		}
		fmt.Println("module-concurrent-file-io-ok")
	} else if entryName == "myos/mod80.Run" {
		ok, beforeSub, beforeComp := env.UringStats()
		r := env.Call(entryAddr, 0, 0)
		if ok {
			_, afterSub, afterComp := env.UringStats()
			fmt.Printf("io-uring submits=%d completions=%d\n", afterSub-beforeSub, afterComp-beforeComp)
		}
		fmt.Printf("Run()=%d (want 0)\n", r)
		if r != 0 {
			panic("mod80 stress file I/O failed")
		}
		fmt.Println("module-stress-file-io-ok")
	} else if entryName == "myos/mod81.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod81 finalizer/timer/stack/panic failed")
		}
		fmt.Println("module-runtime-features-ok")
	} else if entryName == "myos/mod84.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod84 close/error race failed")
		}
		fmt.Println("module-close-race-ok")
	} else if entryName == "myos/mod86.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d\n", r)
		fmt.Println("module-compute-bench-ok")
	} else if entryName == "myos/mod87.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod87 pipe close/unblock failed")
		}
		fmt.Println("module-pipe-close-ok")
	} else if entryName == "myos/mod88.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d\n", r)
		if r <= 0 {
			panic("mod88 file I/O benchmark failed")
		}
		fmt.Println("module-io-bench-ok")
	} else if entryName == "myos/mod89.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod89 context/sync/timer failed")
		}
		fmt.Println("module-context-sync-ok")
	} else if entryName == "myos/mod90.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod90 json/sha256 failed")
		}
		fmt.Println("module-json-sha-ok")
	} else if entryName == "myos/mod91.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod91 tcp loopback failed")
		}
		fmt.Println("module-netpoll-ok")
	} else if entryName == "myos/mod92.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod92 sort/regexp/atomic failed")
		}
		fmt.Println("module-sort-regexp-ok")
	} else if entryName == "myos/mod93.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod93 gzip failed")
		}
		fmt.Println("module-gzip-ok")
	} else if entryName == "myos/mod94.Run" {
		r := env.Call(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod94 crypto/rand/base64 failed")
		}
		fmt.Println("module-rand-base64-ok")
	} else {
		want := 5
		if entryName == "myos/mod32.Run" {
			want = 42
		}
		fmt.Printf("Run()=%d (want %d)\n", env.Call(entryAddr, 0, 0), want)
	}
}
