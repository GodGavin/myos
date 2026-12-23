package mod77

import (
	"runtime"
	"time"
)

func Run() int {
	runtime.GOMAXPROCS(1)
	done := make(chan int, 1)
	go func() {
		x := 0
		for i := 0; i < 1<<29; i++ {
			x += i
			x ^= i * 3
		}
		done <- x
	}()
	start := time.Now()
	time.Sleep(10 * time.Millisecond)
	elapsed := time.Since(start)
	<-done
	if elapsed < 100*time.Millisecond {
		return 1
	}
	return 0
}
