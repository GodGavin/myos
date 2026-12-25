package mod43

type T struct {
	X int
}

func hostUseType(any) int { return 0 }

func Run() int {
	return hostUseType(T{X: 42})
}
