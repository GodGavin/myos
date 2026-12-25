package mod17

func Run() int {
	ch := make(chan int, 1)
	go func(c chan int) { c <- 42 }(ch)
	return <-ch
}
