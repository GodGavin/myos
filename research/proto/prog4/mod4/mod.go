package mod4

import _ "unsafe"

//go:linkname hostStop myos/host.Stop
var hostStop uint32

func Spin() {
	for hostStop == 0 {
	}
}
