package mod49

import "myos/mod46"

var global any

func Run() int {
	return global.(mod46.I).M()
}
