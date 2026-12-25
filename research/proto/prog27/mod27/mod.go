package mod27

func set2(p *int) { *p = 2 }

func Run() (r int) {
	r = 1
	defer set2(&r)
	return r
}
