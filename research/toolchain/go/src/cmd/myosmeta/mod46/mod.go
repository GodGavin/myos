package mod46

type I interface {
	M() int
}

type impl struct{}

func (impl) M() int { return 42 }

func MakeI() I { return impl{} }
