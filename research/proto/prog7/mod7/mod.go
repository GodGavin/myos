package mod7

import _ "unsafe"

type T struct{ V int }

func (t T) String() string {
	if t.V == 7 {
		return "mod7.T7"
	}
	return "mod7.Tx"
}

//go:linkname hostShow myos/host.Show
func hostShow(x interface{ String() string })

func UseInterface() {
	var x interface{ String() string } = T{V: 7}
	hostShow(x)
}
