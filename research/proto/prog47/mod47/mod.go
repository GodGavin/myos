package mod47

var ch1, ch2 chan int

func send1() { ch1 <- 42 }

func send2() { ch2 <- 42 }

func Run() int {
	ch1 = make(chan int, 1)
	ch2 = make(chan int, 1)
	go send1()
	go send2()
	return <-ch1 + <-ch2
}
