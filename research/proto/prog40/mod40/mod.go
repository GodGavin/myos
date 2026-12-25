package mod40

func Run() int {
	ch1 := make(chan int, 1)
	ch1 <- 1
	ch2 := make(chan int, 1)
	select {
	case v := <-ch1:
		return v
	case v := <-ch2:
		return v
	}
}
