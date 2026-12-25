package mod41

var ch chan int

func send() { ch <- 42 }

func Run() int {
	ch = make(chan int, 1)
	go send()
	return <-ch
}
