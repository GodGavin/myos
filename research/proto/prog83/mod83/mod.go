package mod83

func helper(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func Run() int {
	s := 0
	for i := 0; i < 10000000; i++ {
		s += helper(i, i+1)
	}
	if s == 50000005000000 {
		return 42
	}
	return 0
}
