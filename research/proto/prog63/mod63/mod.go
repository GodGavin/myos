package mod63

import "reflect"

type T struct{ V int }

func Run() int {
	t := reflect.TypeOf(T{})
	return len(t.PkgPath()) + len(t.Name())
}
