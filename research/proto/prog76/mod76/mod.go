package mod76

import "reflect"

func Run() int {
	v := reflect.ValueOf(42)
	return int(v.Int()) + len(v.String())
}
