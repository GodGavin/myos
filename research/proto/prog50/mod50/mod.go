package mod50

import "reflect"

var global reflect.Type

func Run() int {
	return int(global.Kind())
}
