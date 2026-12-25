package mod26

func Run() int {
	ch1 := make(chan int, 1)
	ch2 := make(chan int, 1)
	ch1 <- 42
	select {
	case v := <-ch1:
		return v
	case v := <-ch2:
		return v
	default:
		return -1
	}
}
