package mod51

import "runtime"

var ch chan int

//go:noinline
func setup() {
	ch = make(chan int, 1)
	ch <- 42
}

func Run() int {
	setup()
	runtime.GC()
	return <-ch
}
