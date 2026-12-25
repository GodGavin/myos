package mod56

type I interface {
	M() int
	n() int
}

type impl struct{ v int }

func (p impl) M() int { return p.v }
func (p impl) n() int { return p.v + 1 }

var global I

func Run() int {
	global = impl{v: 41}
	return global.M() + global.n()
}
