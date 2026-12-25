package mod54

type T struct{ v int }

func (t T) M() int { return t.v }

func Run() int {
	return T{v: 42}.M()
}
