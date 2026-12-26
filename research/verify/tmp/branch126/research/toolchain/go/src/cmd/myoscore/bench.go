// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:noinline
func benchNativeSumSlice(n int) int {
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	sum := 0
	for _, v := range s {
		sum += v
	}
	return sum
}

//go:noinline
func benchNativeMod30() int { return len(strings.ToUpper("hello")) }

//go:noinline
func benchNativeMod31() int {
	b, err := os.ReadFile("mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}

//go:noinline
func benchNativeMod32() int {
	s := strings.ToUpper("hello")
	n := strconv.Itoa(42)
	if strings.HasPrefix(s, "HELLO") && len(n) == 2 {
		return 42
	}
	return -1
}

//go:noinline
func benchNativeMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

//go:noinline
func benchNativeCompute() int {
	x := 1
	for i := 0; i < 1<<22; i++ {
		x = (x*3 + i) ^ (i >> 2)
	}
	return x
}

//go:noinline
func benchNativeMod88() int {
	b, err := os.ReadFile("research/proto/build/mod8-meta.myx")
	if err != nil {
		return -1
	}
	return len(b)
}

func benchOne(kind, name string, ops int, fn func() int) int64 {
	warmup := 100
	if ops < 10000 {
		warmup = 2
	}
	for i := 0; i < warmup; i++ {
		fn()
	}
	var samples [3]int64
	for trial := range samples {
		runtime.GC()
		start := time.Now()
		checksum := 0
		for i := 0; i < ops; i++ {
			checksum += fn()
		}
		elapsed := time.Since(start)
		samples[trial] = elapsed.Nanoseconds() / int64(ops)
		_ = checksum
	}
	// Median of three trials avoids reporting a single scheduler/timer spike.
	a, b, c := samples[0], samples[1], samples[2]
	if a > b {
		a, b = b, a
	}
	if b > c {
		b, c = c, b
	}
	if a > b {
		b = a
	}
	fmt.Printf("bench kind=%s name=%s ops=%d ns/op=%d\n", kind, name, ops, b)
	return b
}

func benchMedian3(a, b, c int64) int64 {
	if a > b {
		a, b = b, a
	}
	if b > c {
		b, c = c, b
	}
	if a > b {
		b = a
	}
	return b
}

func benchMedianInt64(v []int64) int64 {
	s := append([]int64(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}

func benchMedianFloat64(v []float64) float64 {
	s := append([]float64(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}

func benchPair(name string, ops int, nativeFn, moduleFn func() int) float64 {
	if nv, mv := nativeFn(), moduleFn(); nv != mv {
		panic(fmt.Sprintf("benchmark result mismatch for %s: native=%d module=%d", name, nv, mv))
	}
	warmup := 100
	if ops < 10000 {
		warmup = 2
	}
	for i := 0; i < warmup; i++ {
		nativeFn()
		moduleFn()
	}
	// Alternate native/module trials and take the median of the per-trial
	// throughput ratios. The I/O benchmark is sensitive to cache/scheduling
	// noise; a median of ratios is far more stable than dividing medians of
	// separately collected samples.
	const trials = 7
	var ns, ms [trials]int64
	var ratios [trials]float64
	for trial := 0; trial < trials; trial++ {
		runtime.GC()
		start := time.Now()
		checksum := 0
		for i := 0; i < ops; i++ {
			checksum += nativeFn()
		}
		ns[trial] = time.Since(start).Nanoseconds() / int64(ops)
		_ = checksum
		runtime.GC()
		start = time.Now()
		checksum = 0
		for i := 0; i < ops; i++ {
			checksum += moduleFn()
		}
		ms[trial] = time.Since(start).Nanoseconds() / int64(ops)
		_ = checksum
		if ns[trial] > 0 && ms[trial] > 0 {
			ratios[trial] = float64(ns[trial]) / float64(ms[trial])
		}
	}
	nn := benchMedianInt64(ns[:])
	mn := benchMedianInt64(ms[:])
	ratio := benchMedianFloat64(ratios[:])
	fmt.Printf("bench kind=native name=%s ops=%d ns/op=%d\n", name, ops, nn)
	fmt.Printf("bench kind=module name=%s ops=%d ns/op=%d\n", name, ops, mn)
	// G7 compares module performance against native Go: the target 0.97/0.90 is
	// a throughput ratio (module throughput / native throughput), so compute it
	// as native ns/op divided by module ns/op. A ratio >= target means the module
	// is within the allowed overhead (a module that is faster yields ratio > 1).
	fmt.Printf("bench-ratio name=%s module/native=%.3f\n", name, ratio)
	return ratio
}

// RunBench runs the shared module-vs-native reference benchmarks. The module
// code is native machine code; the reference functions execute in the host
// binary, so the ratio measures only call/ABI overhead and any placement noise.
func RunBench(entryName string, entryAddr uintptr, call func(uintptr, int, int) int) {
	switch entryName {
	case "myos/mod8.SumSlice":
		benchPair("SumSlice(1000000)", 50, func() int { return benchNativeSumSlice(1000000) }, func() int { return call(entryAddr, 1000000, 0) })
		benchPair("SumSlice(10)", 1000000, func() int { return benchNativeSumSlice(10) }, func() int { return call(entryAddr, 10, 0) })
	case "myos/mod30.Run":
		benchPair("mod30.Run", 1000000, benchNativeMod30, func() int { return call(entryAddr, 0, 0) })
	case "myos/mod31.Run":
		benchPair("mod31.Run", 200, benchNativeMod31, func() int { return call(entryAddr, 0, 0) })
	case "myos/mod32.Run":
		benchPair("mod32.Run", 1000000, benchNativeMod32, func() int { return call(entryAddr, 0, 0) })
	case "myos/mod14.MaxInt":
		benchPair("MaxInt", 10000000, func() int { return benchNativeMax(3, 7) }, func() int { return call(entryAddr, 3, 7) })
	case "myos/mod86.Run":
		ratio := benchPair("mod86.Run", 50, benchNativeCompute, func() int { return call(entryAddr, 0, 0) })
		if ratio >= 0.97 {
			fmt.Printf("g7-compute-ok ratio=%.3f target=0.970\n", ratio)
		} else {
			fmt.Printf("g7-compute-fail ratio=%.3f target=0.970\n", ratio)
		}
	case "myos/mod88.Run":
		ratio := benchPair("mod88.Run", 300, benchNativeMod88, func() int { return call(entryAddr, 0, 0) })
		if ratio >= 0.90 {
			fmt.Printf("g7-io-ok ratio=%.3f target=0.900\n", ratio)
		} else {
			fmt.Printf("g7-io-fail ratio=%.3f target=0.900\n", ratio)
		}
	}
}
