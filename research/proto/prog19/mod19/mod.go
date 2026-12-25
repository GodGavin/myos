package mod19

import _ "unsafe"

//go:linkname hostDone myos/host.Done
func hostDone()

func Run() {
	go func() { hostDone() }()
}
