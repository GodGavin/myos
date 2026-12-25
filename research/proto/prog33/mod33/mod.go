package mod33

func recoverer(r *int) {
	if recover() != nil {
		*r = 42
	}
}

func Run() (r int) {
	defer recoverer(&r)
	panic("boom")
}
