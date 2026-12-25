package mod58

type I interface{ M() int }

type T struct{ v int }

func (p T) M() int { return p.v }

func Run() int {
	var x any = T{v: 42}
	if i, ok := x.(I); ok {
		return i.M()
	}
	return 0
}
