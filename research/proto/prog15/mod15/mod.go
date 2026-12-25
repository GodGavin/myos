package mod15

import _ "unsafe"

type T struct{}

//go:linkname hostPrint myos/host.Print
func hostPrint(x any)

func UseType() {
	var x any = T{}
	hostPrint(x)
}
