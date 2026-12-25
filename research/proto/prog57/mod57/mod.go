package mod57

import "fmt"

type T struct{}

func (T) String() string { return "S" }

func Run() int {
	var s fmt.Stringer = T{}
	return len(fmt.Sprintf("%s", s))
}
