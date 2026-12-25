package mod65

import "fmt"

type T struct{ V int }

func Run() int {
	a := len(fmt.Sprintf("%T", &T{}))
	b := len(fmt.Sprintf("%v", []int{1, 2, 3}))
	return a + b
}
