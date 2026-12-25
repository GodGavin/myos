package mod3

import _ "unsafe"

//go:linkname hostAdd myos/host.Add
func hostAdd(a, b int) int

func CallHost() int { return hostAdd(20, 22) }
