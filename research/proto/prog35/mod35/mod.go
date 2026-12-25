package mod35

var r int

func inc() { r += 1 }

func Run() int {
	for i := 0; i < 3; i++ {
		defer inc()
	}
	return r
}
