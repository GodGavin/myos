package mod62

import "fmt"

type T struct{ V int }

func Run() int {
	return len(fmt.Sprintf("%T", T{}))
}
