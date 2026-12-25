package mod64

import "fmt"

type T struct {
	V int
	s string
}

func Run() int {
	t := T{V: 7, s: "x"}
	return len(fmt.Sprintf("%+v", t))
}
