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
	const size = 4 << 20
	f, err := os.CreateTemp(".", "myos88-*")
	if err != nil {
		return -1
	}
	name := f.Name()
	defer os.Remove(name)
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = byte(i*3 + 1)
	}
	if _, err := f.Write(buf); err != nil {
		f.Close()
		return -2
	}
	if err := f.Close(); err != nil {
		return -3
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return -4
	}
	if len(b) != size {
		return -5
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

func benchPair(name string, ops int, nativeFn, moduleFn func() int) {
	if nv, mv := nativeFn(), moduleFn(); nv != mv {
		panic(fmt.Sprintf("benchmark result mismatch for %s: native=%d module=%d", name, nv, mv))
	}
	nn := benchOne("native", name, ops, nativeFn)
	mn := benchOne("module", name, ops, moduleFn)
	fmt.Printf("bench-ratio name=%s module/native=%.3f\n", name, float64(mn)/float64(nn))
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
		benchPair("mod86.Run", 10, benchNativeCompute, func() int { return call(entryAddr, 0, 0) })
	case "myos/mod88.Run":
		benchPair("mod88.Run", 5, benchNativeMod88, func() int { return call(entryAddr, 0, 0) })
	}
}
