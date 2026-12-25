package mod18

var ch chan int

func Run() int {
	ch = make(chan int, 1)
	go func() { ch <- 42 }()
	return <-ch
}
