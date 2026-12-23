package mod81

import (
	"runtime"
	"sync/atomic"
	"time"
)

type box struct{ v int }

var finalizerRoot *box
var finalized atomic.Int32

func recurse(n int) int {
	if n == 0 {
		return 0
	}
	return 1 + recurse(n-1)
}

func caught() (r int) {
	defer func() {
		if recover() != nil {
			r = 7
		}
	}()
	panic("mod81")
	return 1
}

func Run() int {
	if recurse(50000) != 50000 {
		return 1
	}
	if caught() != 7 {
		return 2
	}

	finalizerRoot = &box{v: 42}
	runtime.SetFinalizer(finalizerRoot, func(x *box) {
		if x != nil && x.v == 42 {
			finalized.Store(1)
		}
	})
	finalizerRoot = nil
	deadline := time.Now().Add(2 * time.Second)
	for finalized.Load() == 0 && time.Now().Before(deadline) {
		runtime.GC()
		runtime.Gosched()
		time.Sleep(2 * time.Millisecond)
	}
	if finalized.Load() != 1 {
		return 3
	}

	ch := make(chan int, 1)
	go func() {
		time.Sleep(time.Millisecond)
		ch <- 9
	}()
	select {
	case v := <-ch:
		if v != 9 {
			return 4
		}
	case <-time.After(200 * time.Millisecond):
		return 5
	}
	return 42
}
