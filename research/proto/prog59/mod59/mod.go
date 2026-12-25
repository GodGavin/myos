package mod59

type I interface{ M() int }

type A struct{ v int }

func (p A) M() int { return p.v }

type B struct{ v int }

func classify(x any) int {
	switch v := x.(type) {
	case int:
		return v
	case I:
		return v.M()
	default:
		return 1000
	}
}

func Run() int {
	return classify(A{v: 1}) + classify(B{v: 2}) + classify(7)
}
