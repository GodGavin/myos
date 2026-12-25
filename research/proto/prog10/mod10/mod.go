package mod10

import _ "unsafe"

//go:linkname hostSet myos/host.Set
func hostSet(v int)

var X = 1

func init() {
	X = 7
	hostSet(X)
}

func Get() int { return X }
