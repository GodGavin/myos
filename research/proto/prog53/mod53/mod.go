package mod53

type I interface{ M() int }

type impl struct{ v int }

func (p impl) M() int { return p.v }

var global I

func Run() int {
	global = impl{v: 42}
	return global.M()
}
