package mod48

type Type interface {
	Kind() int
}

func hostType() Type { return nil }

func Run() int {
	return hostType().Kind()
}
