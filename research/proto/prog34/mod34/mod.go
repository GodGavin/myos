package mod34

func inc(r *int) { *r += 1 }

func Run() (r int) {
	for i := 0; i < 3; i++ {
		defer inc(&r)
	}
	return r
}
