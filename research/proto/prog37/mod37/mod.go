package mod37

func Run() int {
	ch := make(chan int, 1)
	ch <- 42
	return <-ch
}
