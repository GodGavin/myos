package mod39

func Run() int {
	ch := make(chan int, 1)
	ch <- 7
	select {
	case v := <-ch:
		return v
	default:
		return -1
	}
}
