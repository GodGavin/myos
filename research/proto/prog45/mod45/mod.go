package mod45

type T struct {
	X int
}

var global any = T{X: 42}

func Run() int {
	return global.(T).X
}
