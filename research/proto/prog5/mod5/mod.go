package mod5

import _ "unsafe"

//go:linkname hostPrint myos/host.Print
func hostPrint(x any)

func UseInterface() {
	var x any = 42
	hostPrint(x)
}
