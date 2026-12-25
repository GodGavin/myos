package mod60

type I interface{ M() int }

type T struct{}

func (T) String() string { return "hi" }

func Run() int {
	var x any = T{}
	_ = x.(I)
	return 1
}
